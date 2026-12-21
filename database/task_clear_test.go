package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestClearCompletedDownloadsPreservesHistoryAndOtherTasks(t *testing.T) {
	ctx := context.Background()
	Init(ctx, filepath.Join(t.TempDir(), "clear-completed.db"))
	t.Cleanup(func() {
		if err := Close(); err != nil {
			t.Error(err)
		}
	})
	seed := []struct{ id, typ, status string }{
		{"delete-download", "directlinks", "completed"},
		{"delete-telegram", "tgfiles", "completed"},
		{"keep-running", "tgfiles", "running"},
		{"keep-queued", "tgfiles", "queued"},
		{"keep-failed", "tgfiles", "failed"},
		{"keep-partial", "tgfiles", "partial"},
		{"keep-cancelled", "tgfiles", "cancelled"},
		{"keep-upload", "upload", "completed"},
		{"keep-transfer", "transfer", "completed"},
	}
	for _, row := range seed {
		if err := CreateTaskRecord(ctx, &TaskRecord{TaskID: row.id, Type: row.typ, Status: row.status, Source: "test"}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&TaskItemRecord{TaskID: row.id, Index: 1, Status: row.status}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&TaskItemMetadata{TaskID: row.id, ItemIndex: 1, JSON: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := SetMediaReceipt(ctx, "prior", "saved/movie.mp4"); err != nil {
		t.Fatal(err)
	}
	// A forced failure after the child deletions must restore the pre-call state.
	if err := db.Exec(`CREATE TRIGGER fail_clear_test BEFORE DELETE ON task_records
		WHEN OLD.task_id = 'delete-download'
		BEGIN SELECT RAISE(ABORT, 'test rollback'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if ids, count, err := ClearCompletedDownloads(ctx); err == nil || len(ids) != 0 || count != 0 {
		t.Fatalf("failure was not rolled back: ids=%v count=%d err=%v", ids, count, err)
	}
	check := func(id string, want int64) {
		t.Helper()
		for _, table := range []any{&TaskRecord{}, &TaskItemRecord{}, &TaskItemMetadata{}} {
			var got int64
			if err := db.Model(table).Where("task_id = ?", id).Count(&got).Error; err != nil || got != want {
				t.Fatalf("%T %s count=%d want=%d err=%v", table, id, got, want, err)
			}
		}
	}
	for _, row := range seed {
		check(row.id, 1)
	}
	if err := db.Exec("DROP TRIGGER fail_clear_test").Error; err != nil {
		t.Fatal(err)
	}
	if ids, count, err := ClearCompletedDownloads(ctx); err != nil || len(ids) != 2 || count != 2 {
		t.Fatalf("clear completed: ids=%v count=%d err=%v", ids, count, err)
	}
	for i, row := range seed {
		if i < 2 {
			check(row.id, 0)
		} else {
			check(row.id, 1)
		}
	}
	if saved, err := GetMediaReceipt(ctx, "prior"); err != nil || saved != "saved/movie.mp4" {
		t.Fatalf("receipt changed: %q %v", saved, err)
	}
	if _, count, err := ClearCompletedDownloads(ctx); err != nil || count != 0 {
		t.Fatalf("second clear count=%d err=%v", count, err)
	}
}
