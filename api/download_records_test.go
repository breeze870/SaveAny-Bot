package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

func TestReadOnlyDownloadRecords(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	database.Init(ctx, filepath.Join(t.TempDir(), "read-only.db"))
	defer func() { cancel(); _ = database.Close() }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID: "waiting", Type: "tgfiles", Status: "queued", Title: "Queued video", Source: "bot",
		Params: `{"items":[{"name":"movie.mp4","chat_id":-912345678901234567,"message_id":42}],"unrelated":"do-not-expose"}`,
	}))
	must(database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID: "finished", Type: "tgfiles", Status: "running", Title: "Finished video", Source: "bot",
	}))
	if ok, err := database.FinishTaskRecord(ctx, "finished", []taskstatus.Status{taskstatus.Running},
		map[string]any{"status": taskstatus.Completed},
		[]database.TaskItemRecord{{Index: 1, Name: "saved.mp4", Status: "completed", SourceChatID: 123, SourceMsgID: 88}}, nil); !ok || err != nil {
		t.Fatalf("seed file result: %v %v", ok, err)
	}
	must(database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID: "hidden", Type: "tgfiles", Status: "partial", Source: "bot",
	}))
	must(database.CreateTaskReplacement(ctx, "hidden", "partial", &database.TaskRecord{
		TaskID: "replacement", Type: "tgfiles", Status: "queued", Source: "retry",
	}))
	must(database.SetMediaReceipt(ctx, "a-key", "first/movie.mp4"))
	must(database.SetMediaReceipt(ctx, "b-key", "second/movie.mp4"))
	must(database.CreateWebSession(ctx, &database.WebSession{ID: "records-session", CSRF: "records-csrf", ExpiresAt: time.Now().Add(time.Hour)}))

	handler := NewHandler(Deps{Ctx: ctx, WebToken: "records-bearer"})
	request := func(method, path, auth string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		switch auth {
		case "cookie":
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "records-session"})
			req.Header.Set(csrfHeader, "records-csrf")
		case "bearer":
			req.Header.Set("Authorization", "Bearer records-bearer")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s (%s) = %d, want %d: %s", method, path, auth, w.Code, want, w.Body)
		}
		if want == http.StatusOK && w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("records response can be cached")
		}
		return w.Body.String()
	}
	base := "/api/v1/download-records"
	for _, endpoint := range []string{"/tasks", "/tasks/waiting", "/history"} {
		request("GET", base+endpoint, "", http.StatusUnauthorized)
		request("GET", base+endpoint, "bearer", http.StatusForbidden)
		request("POST", base+endpoint, "cookie", http.StatusNotFound)
	}
	request("GET", base+"/tasks/hidden", "cookie", http.StatusNotFound)
	request("GET", base+"/history?limit=101", "cookie", http.StatusBadRequest)
	request("GET", base+"/tasks?offset=-1", "cookie", http.StatusBadRequest)
	var tasks struct {
		Tasks []downloadRecord
		Total int
	}
	must(json.Unmarshal([]byte(request("GET", base+"/tasks?limit=2&offset=0", "cookie", http.StatusOK)), &tasks))
	if tasks.Total != 3 || len(tasks.Tasks) != 2 {
		t.Fatalf("task pagination=%+v", tasks)
	}
	var history struct {
		Receipts []database.MediaReceiptRecord
		Total    int
	}
	must(json.Unmarshal([]byte(request("GET", base+"/history?limit=1&offset=1", "cookie", http.StatusOK)), &history))
	if history.Total != 2 || len(history.Receipts) != 1 || history.Receipts[0].Path != "second/movie.mp4" {
		t.Fatalf("receipt pagination=%+v", history)
	}
	for _, test := range []struct{ id, chat, name string }{
		{"waiting", "-912345678901234567", "movie.mp4"},
		{"finished", "123", "saved.mp4"},
	} {
		body := request("GET", base+"/tasks/"+test.id, "cookie", http.StatusOK)
		var detail struct {
			TaskID string `json:"task_id"`
			Items  []downloadRecordItem
		}
		must(json.Unmarshal([]byte(body), &detail))
		if detail.TaskID != test.id || len(detail.Items) != 1 || detail.Items[0].Name != test.name ||
			detail.Items[0].SourceChatID != test.chat || strings.Contains(body, "do-not-expose") {
			t.Fatalf("unexpected task detail: %s", body)
		}
	}
	saved, err := database.GetMediaReceipt(ctx, "b-key")
	must(err)
	if saved != "second/movie.mp4" {
		t.Fatal("history changed while reading")
	}
}
