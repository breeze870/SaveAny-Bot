package api

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/mygotg/ext"
)

type previewRPC struct {
	t      *testing.T
	peer   int64
	pixels []byte
	calls  int
}

func (f *previewRPC) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	switch request := input.(type) {
	case *tg.MessagesGetMessagesRequest:
		*outMessages(output) = tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{
			ID: 7, PeerID: &tg.PeerUser{UserID: f.peer}, Media: &tg.MessageMediaDocument{Document: &tg.Document{
				ID: 101, MimeType: "video/mp4",
				Thumbs: []tg.PhotoSizeClass{
					&tg.PhotoSize{Type: "x", W: 800, H: 600, Size: thumbnailMaxSize + 1},
					&tg.PhotoSize{Type: "m", W: 20, H: 12, Size: len(f.pixels)},
				},
			}},
		}}}
		return nil
	case *tg.UploadGetFileRequest:
		f.calls++
		location, ok := request.Location.(*tg.InputDocumentFileLocation)
		if !ok || location.ID != 101 || location.ThumbSize != "m" || request.Offset != 0 || request.Limit != thumbnailMaxSize {
			f.t.Fatalf("expected bounded native thumbnail request, got %+v", request)
		}
		output.(*tg.UploadFileBox).File = &tg.UploadFile{Bytes: f.pixels}
		return nil
	default:
		return fmt.Errorf("unexpected preview RPC %T", input)
	}
}

func outMessages(output bin.Decoder) *tg.MessagesMessages {
	box := output.(*tg.MessagesMessagesBox)
	value := &tg.MessagesMessages{}
	box.Messages = value
	return value
}

func smallJPEG(t *testing.T, width int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, 12)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTaskThumbnailReadsOnlyStoredTelegramVideoPreview(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	database.Init(ctx, filepath.Join(t.TempDir(), "preview.db"))
	defer database.Close()
	task := &database.TaskRecord{
		TaskID: "preview-fixture", Type: "tgfiles", Status: "completed",
		Params: `{"items":[{"name":"sample.mp4","chat_id":42,"message_id":7},{"name":"not-a-video.txt","chat_id":57,"message_id":8}]}`,
	}
	if err := database.CreateTaskRecord(ctx, task); err != nil {
		t.Fatal(err)
	}
	session := &database.WebSession{ID: "preview-test-session", CSRF: "test", ExpiresAt: time.Now().Add(time.Hour)}
	if err := database.CreateWebSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	remote := &previewRPC{t: t, peer: 42, pixels: smallJPEG(t, 20)}
	telegram := &ext.Context{Context: ctx, Raw: tg.NewClient(remote)}
	s := &server{deps: Deps{Ctx: ctx, WebToken: "test-admin-token"}}
	s.thumbnails = newTaskThumbnailService(func(ctx context.Context, source thumbnailSource) thumbnailImage {
		return fetchTaskThumbnailWithClients(ctx, source, []*ext.Context{telegram})
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/tasks/{id}/files/{index}/thumbnail", s.getTaskThumbnail)
	handler := s.authMiddleware(mux)
	request := func(id, index, auth, site string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+id+"/files/"+index+"/thumbnail?chat_id=99&message_id=100", nil)
		switch auth {
		case "cookie":
			r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.ID})
		case "bearer":
			r.Header.Set("Authorization", "Bearer test-admin-token")
		}
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		id, index, auth, site string
		want                  int
	}{
		{"preview-fixture", "1", "", "", http.StatusUnauthorized},
		{"preview-fixture", "1", "bearer", "", http.StatusForbidden},
		{"preview-fixture", "1", "cookie", "cross-site", http.StatusNotFound},
		{"preview-fixture", "2", "cookie", "", http.StatusNotFound},
		{"preview-fixture", "3", "cookie", "", http.StatusNotFound},
		{"preview-fixture", "-1", "cookie", "", http.StatusNotFound},
		{"missing", "1", "cookie", "", http.StatusNotFound},
	} {
		if got := request(tc.id, tc.index, tc.auth, tc.site).Code; got != tc.want {
			t.Fatalf("%+v returned %d", tc, got)
		}
	}
	if remote.calls != 0 {
		t.Fatal("unauthorized or nonexistent rows fetched Telegram files")
	}
	w := request("preview-fixture", "1", "cookie", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "private, no-store" ||
		w.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(w.Body.Bytes(), remote.pixels) {
		t.Fatalf("preview: %d %v", w.Code, w.Header())
	}
	if again := request("preview-fixture", "1", "cookie", "same-origin"); again.Code != http.StatusOK || remote.calls != 1 {
		t.Fatalf("memory cache not used: %d, %d Telegram file requests", again.Code, remote.calls)
	}
	remote.peer = 117
	preview := fetchTaskThumbnailWithClients(ctx, thumbnailSource{42, 7}, []*ext.Context{telegram})
	if len(preview.body) != 0 || remote.calls != 1 {
		t.Fatal("a result from a different Telegram chat was inspected")
	}
	if img := validateThumbnail(smallJPEG(t, thumbnailMaxEdge+1)); len(img.body) != 0 {
		t.Fatal("oversized image was accepted")
	}
	if img := validateThumbnail([]byte("<svg/>")); len(img.body) != 0 {
		t.Fatal("non-JPEG/PNG content was accepted")
	}
}
