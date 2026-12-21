package core

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/SaveAny-Bot/pkg/queue"
)

type retryAdmissionFixture string

func (f retryAdmissionFixture) Type() tasktype.TaskType       { return tasktype.TaskTypeTgfiles }
func (f retryAdmissionFixture) Title() string                 { return string(f) }
func (f retryAdmissionFixture) TaskID() string                { return string(f) }
func (f retryAdmissionFixture) Execute(context.Context) error { return nil }
func (f retryAdmissionFixture) TaskParams() (json.RawMessage, error) {
	return json.RawMessage(`{"items":[{"name":"retry.mp4","chat_id":42,"message_id":77}]}`), nil
}

func TestRejectedRetryAdmissionKeepsOldTask(t *testing.T) {
	ctx := t.Context()
	database.Init(ctx, filepath.Join(t.TempDir(), "admission.db"))
	t.Cleanup(func() { _ = database.Close() })
	prev := initQueue()
	queueInstance = queue.NewTaskQueue[Executable]()
	t.Cleanup(func() { queueInstance = prev })
	queueInstance.Close()

	if err := database.CreateTaskRecord(ctx, &database.TaskRecord{TaskID: "original", Type: "tgfiles", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if err := AddRetryTask(ctx, retryAdmissionFixture("replacement"), "original", "failed"); err == nil {
		t.Fatal("closed queue admitted a retry")
	}
	if _, err := database.GetTaskRecord(ctx, "replacement"); !database.IsNotFound(err) {
		t.Fatalf("rejected retry left a durable new task: %v", err)
	}
	rows, total, err := database.ListTaskRecords(ctx, database.TaskFilter{})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].TaskID != "original" {
		t.Fatalf("original should stay visible: %+v, count=%d, err=%v", rows, total, err)
	}
}
