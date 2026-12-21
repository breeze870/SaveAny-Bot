package api

import (
	"testing"

	"github.com/krau/SaveAny-Bot/database"
)

func TestTelegramBatchDetailFallbackKeepsOriginalOrder(t *testing.T) {
	record := &database.TaskRecord{
		Type: "tgfiles", Status: "queued",
		Params: `{"items":[{"id":"first","name":"one.mp4","chat_id":7,"message_id":1,"storage":"local","path":"one.mp4"},{"id":"second","name":"two.mp4","chat_id":7,"message_id":2,"storage":"local","path":"two.mp4"}],"done":["first"]}`,
	}
	if count := taskResponse(record).FileCount; count != 2 {
		t.Fatalf("file count = %d; want 2", count)
	}
	rows := telegramBatchItems(record, nil)
	if len(rows) != 2 || rows[0].Status != "completed" || rows[1].Status != "queued" {
		t.Fatalf("queued fallback: %+v", rows)
	}
	record.Status = "failed"
	rows = telegramBatchItems(record, []TaskItemResponse{{
		Index: 1, Name: "two.mp4", SourceChatID: 7, SourceMessageID: 2, StorageName: "local", Path: "two.mp4",
		Status: "failed", Error: "disk full", Size: 123,
	}})
	if len(rows) != 2 || rows[0].Index != 1 || rows[0].Name != "one.mp4" || rows[0].Status != "completed" ||
		rows[1].Index != 2 || rows[1].Name != "two.mp4" || rows[1].Status != "failed" || rows[1].Error != "disk full" || rows[1].Size != 123 {
		t.Fatalf("resumed result: %+v", rows)
	}
	record.Params = `{"items":[{"name":"single.mp4"}]}`
	if count := taskResponse(record).FileCount; count != 0 {
		t.Fatalf("single file should not use batch details: %d", count)
	}
}
