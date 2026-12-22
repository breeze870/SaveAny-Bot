package database

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

func TestTaskReplacementHistoryAndPagination(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "tasks.db")
	Init(ctx, path)
	t.Cleanup(func() { _ = Close() })
	now := time.Now().UTC()
	newRecord := func(id string, status taskstatus.Status, timeOffset int) *TaskRecord {
		return &TaskRecord{TaskID: id, Type: "tgfiles", Status: status.String(), CreatedAt: now.Add(time.Duration(timeOffset) * time.Second)}
	}
	for _, record := range []*TaskRecord{newRecord("unrelated", taskstatus.Failed, 0), newRecord("original", taskstatus.Running, 1), newRecord("occupied", taskstatus.Completed, 2)} {
		if err := CreateTaskRecord(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := FinishTaskRecord(ctx, "original", []taskstatus.Status{taskstatus.Running}, map[string]any{"status": taskstatus.Partial}, []TaskItemRecord{
		{Index: 1, Name: "already-saved.mp4", Status: "completed"}, {Index: 2, Name: "failed.mp4", Status: "failed"},
	}, nil); err != nil || !ok {
		t.Fatalf("seed original: %v, %v", ok, err)
	}

	// The child insert fails after the tombstone statement; both must roll back.
	if err := CreateTaskReplacement(ctx, "original", taskstatus.Partial.String(), newRecord("occupied", taskstatus.Queued, 3)); err == nil {
		t.Fatal("duplicate task ID unexpectedly committed")
	}
	if hidden, err := IsTaskReplaced(ctx, "original"); err != nil || hidden {
		t.Fatalf("failed retry hid original: %v, %v", hidden, err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, id := range []string{"try-one-a", "try-one-b"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			errs <- CreateTaskReplacement(ctx, "original", taskstatus.Partial.String(), newRecord(id, taskstatus.Queued, 3))
		}(id)
	}
	wg.Wait()
	close(errs)
	var success, blocked int
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrTaskAlreadyReplaced):
			blocked++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || blocked != 1 {
		t.Fatalf("concurrent retry result: success=%d, blocked=%d", success, blocked)
	}
	list := func(filter TaskFilter, wantTotal int64, wantID string) {
		t.Helper()
		if rows, count, err := ListTaskRecords(ctx, filter); err != nil || count != wantTotal || len(rows) != 1 || rows[0].TaskID != wantID {
			t.Fatalf("list %+v: rows=%+v, count=%d, err=%v", filter, rows, count, err)
		}
	}
	var first string
	if rows, count, err := ListTaskRecords(ctx, TaskFilter{Status: "queued"}); err == nil && count == 1 && len(rows) == 1 {
		first = rows[0].TaskID
	} else {
		t.Fatalf("durable retry missing: %+v, %d, %v", rows, count, err)
	}
	list(TaskFilter{Limit: 1}, 3, first)
	list(TaskFilter{Limit: 1, Offset: 1}, 3, "occupied")
	list(TaskFilter{Limit: 1, Offset: 2, Type: "tgfiles"}, 3, "unrelated")
	if rows, total, err := ListTaskRecords(ctx, TaskFilter{Status: "partial"}); err != nil || len(rows) != 0 || total != 0 {
		t.Fatalf("superseded task leaked through status filter: %+v %d %v", rows, total, err)
	}
	if err := PruneReplacedFailure(ctx, "original", first); err != nil {
		t.Fatal(err)
	}
	if items, err := ListTaskItems(ctx, "original"); err != nil || len(items) != 2 || items[0].Status != "completed" {
		t.Fatalf("partial results were not preserved: %+v %v", items, err)
	}
	if err := UpdateTaskRecord(ctx, first, map[string]any{"status": taskstatus.Failed}); err != nil {
		t.Fatal(err)
	}
	if err := CreateTaskReplacement(ctx, first, "failed", newRecord("latest", taskstatus.Queued, 4)); err != nil {
		t.Fatal(err)
	}
	if err := PruneReplacedFailure(ctx, first, "latest"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetTaskRecord(ctx, first); !IsNotFound(err) {
		t.Fatalf("fully failed record should be pruned, err=%v", err)
	}
	list(TaskFilter{Limit: 1}, 3, "latest")
	if err := DeleteTaskRecord(ctx, "latest"); err != nil {
		t.Fatal(err)
	}

	// The marker survives process restart and deleting the last replacement.
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	Init(ctx, path)
	list(TaskFilter{Limit: 1}, 2, "occupied")
	list(TaskFilter{Limit: 1, Offset: 1}, 2, "unrelated")
	if _, err := GetTaskRecord(ctx, "original"); err != nil {
		t.Fatal(err)
	}
}

func TestTaskReplacementIsAdditiveAndPreservesPreviouslyDoneReceipts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rollback-compatible.db")
	Init(ctx, path)
	old := &TaskRecord{TaskID: "failed-after-resume", Type: "tgfiles", Status: "failed", Params: `{"done":["saved-before-restart"]}`}
	if err := CreateTaskRecord(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := SetMediaReceipt(ctx, "saved-before-restart", "/keep.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&taskReplacement{}); err != nil {
		t.Fatal(err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	Init(ctx, path)
	t.Cleanup(func() { _ = Close() })
	if err := CreateTaskReplacement(ctx, old.TaskID, old.Status, &TaskRecord{TaskID: "new", Type: "tgfiles", Status: "queued"}); err != nil {
		t.Fatal(err)
	}
	if err := PruneReplacedFailure(ctx, old.TaskID, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetTaskRecord(ctx, old.TaskID); err != nil {
		t.Fatalf("resumed task's documented success was lost: %v", err)
	}
	if receipt, err := GetMediaReceipt(ctx, "saved-before-restart"); err != nil || receipt != "/keep.mp4" {
		t.Fatalf("dedup receipt changed: %q %v", receipt, err)
	}
	var schema int
	if err := db.Raw("SELECT MAX(version) FROM schema_migrations").Scan(&schema).Error; err != nil || schema != CurrentSchemaVersion {
		t.Fatalf("no additional custom schema bump expected: %d %v", schema, err)
	}
}
