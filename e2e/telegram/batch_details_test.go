//go:build e2e

package telegrame2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/api"
	"github.com/krau/SaveAny-Bot/core"
)

func TestForwardedAlbumShowsSeparateFilesInTaskAPI(t *testing.T) {
	setupPrivateSkip(t)
	handler := api.NewHandler(api.Deps{Ctx: harness.Context, WebToken: "synthetic-telegram-e2e"})
	t.Cleanup(func() { core.SetTaskSinkFactory(nil) })
	request := func(path string, out any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer synthetic-telegram-e2e")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, res.Code, res.Body.String())
		}
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	gate := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(gate) }) }
	harness.Server.SetDownloadGate(gate)
	t.Cleanup(func() { release(); harness.Server.SetDownloadGate(nil) })
	n := privateCount(t)
	peer := harness.UserPeer(localUserID)
	names := make(map[string]int64)
	for i, text := range []string{"synthetic-video-one", "synthetic-video-number-two"} {
		name := fmt.Sprintf("batch-details-test-%d.mp4", i+1)
		msg := harness.Server.AddDocumentMessage(peer, peer, name, []byte(text))
		doc := msg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
		doc.MimeType = "video/mp4"
		doc.Attributes = append(doc.Attributes, &tg.DocumentAttributeVideo{Duration: 1, W: 16, H: 16})
		msg.SetGroupedID(72520)
		names[fmt.Sprintf("%d_%s", doc.ID, name)] = int64(len(text))
		if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
			t.Fatal(err)
		}
	}
	var taskID string
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		var list api.TasksListResponse
		request("/api/v1/tasks?status=running&limit=10", &list)
		if len(list.Tasks) == 1 && list.Tasks[0].FileCount == 2 {
			if len(list.Tasks[0].Items) != 0 {
				t.Fatal("summary unexpectedly contains a file list")
			}
			taskID = list.Tasks[0].TaskID
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if taskID == "" {
		t.Fatal("forwarded album never appeared as one running two-file task")
	}
	detailPath := "/api/v1/tasks/" + taskID
	readDetail := func() api.TaskInfoResponse {
		t.Helper()
		var detail api.TaskInfoResponse
		request(detailPath, &detail)
		if len(detail.Items) != 2 {
			t.Fatalf("want two distinct items, got %+v", detail)
		}
		for i, item := range detail.Items {
			size, ok := names[item.Name]
			if !ok || item.Size != size || item.Index != i+1 {
				t.Fatalf("unexpected file detail: %+v, expected names/sizes %v", item, names)
			}
		}
		return detail
	}
	deadline = time.Now().Add(4 * time.Second)
	downloading := false
	for time.Now().Before(deadline) {
		detail := readDetail()
		for _, item := range detail.Items {
			if item.Status == "downloading" {
				downloading = true
			} else if item.Status != "queued" {
				t.Fatalf("download is gated, unexpected phase %q", item.Status)
			}
		}
		if downloading {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !downloading {
		t.Fatal("file details never showed downloading state")
	}
	release()
	for name := range names {
		if data, err := harness.WaitFile(name, 10*time.Second); err != nil || !strings.HasPrefix(string(data), "synthetic-video-") {
			t.Fatalf("download %s: %q %v", name, data, err)
		}
	}
	privateIdle(t)
	if got := privateCount(t); got != n+1 {
		t.Fatalf("one batch expected, got %d new tasks", got-n)
	}
	detail := readDetail()
	if detail.Status != api.TaskStatusCompleted || detail.Items[0].Status != "completed" || detail.Items[1].Status != "completed" {
		t.Fatalf("completed per-file results missing: %+v", detail)
	}
}
