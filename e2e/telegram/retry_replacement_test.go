//go:build e2e

package telegrame2e

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/storage"
	"github.com/krau/mygotg/ext"
)

type retryFixtureStorage struct {
	storage.Storage
	block atomic.Bool
}

func (s *retryFixtureStorage) Save(ctx context.Context, reader io.Reader, path string) error {
	if s.block.Load() {
		return errors.New("simulated disk unavailable")
	}
	return s.Storage.Save(ctx, reader, path)
}

func TestTelegramRetryShowingOnlyReplacementAndPreservingSavedFiles(t *testing.T) {
	setupPrivateSkip(t)
	ctx := harness.Context
	savedName, failedName := "retry-already-saved.mp4", "retry-source-file.mp4"
	peer := harness.UserPeer(localUserID)
	first := harness.Server.AddDocumentMessage(peer, peer, savedName, []byte("must not be re-downloaded"))
	second := harness.Server.AddDocumentMessage(peer, peer, failedName, []byte("only failed file to retry"))
	if err := os.MkdirAll(harness.LocalPath, 0755); err != nil {
		t.Fatal(err)
	}
	savedPath := filepath.Join(harness.LocalPath, savedName)
	if err := os.WriteFile(savedPath, []byte("existing saved file stays untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	st, ok := storage.GetStorage("local")
	if !ok {
		t.Fatal("missing storage")
	}
	failure := &retryFixtureStorage{Storage: st}
	failure.block.Store(true)
	storage.Storages["local"] = failure
	t.Cleanup(func() { privateIdle(t); storage.Storages["local"] = st })

	original := &database.TaskRecord{
		TaskID: "retry-test-original-partial", Type: "tgfiles", Status: "running",
		StorageID: storage.ID(st), StorageName: "local",
	}
	if err := database.CreateTaskRecord(ctx, original); err != nil {
		t.Fatal(err)
	}
	if ok, err := database.FinishTaskRecord(ctx, original.TaskID, []taskstatus.Status{taskstatus.Running},
		map[string]any{"status": taskstatus.Partial}, []database.TaskItemRecord{
			{Index: 1, Status: "completed", Name: savedName, Path: savedName, SourceChatID: localUserID, SourceMsgID: first.ID},
			{Index: 2, Status: "failed", Name: failedName, Path: failedName, SourceChatID: localUserID, SourceMsgID: second.ID},
		}, []database.TaskItemMetadata{{ItemIndex: 1, Version: 1, JSON: `{}`}}); err != nil || !ok {
		t.Fatalf("seed previous task: %v %v", ok, err)
	}
	click := func(id string) {
		t.Helper()
		q := &tg.UpdateBotCallbackQuery{QueryID: 1, UserID: localUserID, Peer: peer, MsgID: first.ID}
		q.SetData([]byte("retry " + id))
		if err := harness.Dispatch(&ext.Update{CallbackQuery: q, UpdateClass: q, Entities: harness.Entities}); err != nil {
			t.Fatal(err)
		}
	}
	latest := func(want taskstatus.Status) database.TaskRecord {
		t.Helper()
		privateIdle(t)
		rows, _, err := database.ListTaskRecords(ctx, database.TaskFilter{Type: "tgfiles", Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var matching []database.TaskRecord
		for _, row := range rows {
			if row.TaskID == original.TaskID || strings.Contains(row.Params, failedName) {
				matching = append(matching, row)
			}
		}
		if len(matching) != 1 || matching[0].Source != "retry" || matching[0].Status != want.String() {
			t.Fatalf("expected one visible %s retry, got %+v", want, matching)
		}
		if strings.Contains(matching[0].Params, savedName) {
			t.Fatalf("successful file entered the retry: %s", matching[0].Params)
		}
		return matching[0]
	}

	click(original.TaskID)
	failed := latest(taskstatus.Failed)
	if metadata, err := database.ListTaskItemMetadata(ctx, original.TaskID); err != nil || len(metadata) != 1 {
		t.Fatalf("partial task metadata was not preserved: %+v %v", metadata, err)
	}
	failure.block.Store(false)
	click(failed.TaskID)
	if data, err := harness.WaitFile(failedName, 10*time.Second); err != nil || string(data) != "only failed file to retry" {
		t.Fatalf("second retry did not download failed file: %q %v", data, err)
	}
	completed := latest(taskstatus.Completed)
	if _, err := database.GetTaskRecord(ctx, failed.TaskID); !database.IsNotFound(err) {
		t.Fatalf("superseded fully failed retry was not removed: %v", err)
	}
	if items, err := database.ListTaskItems(ctx, failed.TaskID); err != nil || len(items) != 0 {
		t.Fatalf("fully failed retry left task items: %+v %v", items, err)
	}
	if metadata, err := database.ListTaskItemMetadata(ctx, failed.TaskID); err != nil || len(metadata) != 0 {
		t.Fatalf("fully failed retry left metadata: %+v %v", metadata, err)
	}
	if data, err := os.ReadFile(savedPath); err != nil || string(data) != "existing saved file stays untouched" {
		t.Fatalf("successful file was changed: %q %v", data, err)
	}
	if err := database.DeleteTaskRecord(ctx, completed.TaskID); err != nil {
		t.Fatal(err)
	}
	visible, _, err := database.ListTaskRecords(ctx, database.TaskFilter{Status: "partial", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range visible {
		if row.TaskID == original.TaskID {
			t.Fatal("clearing the completed retry resurrected the old partial task")
		}
	}
	click(original.TaskID)
	privateIdle(t)
	if rows, _, err := database.ListTaskRecords(ctx, database.TaskFilter{Status: "completed"}); err != nil {
		t.Fatal(err)
	} else {
		for _, row := range rows {
			if strings.Contains(row.Params, failedName) {
				t.Fatal("stale callback re-created an already retried task")
			}
		}
	}
}
