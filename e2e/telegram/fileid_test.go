//go:build e2e

package telegrame2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/database"
)

func TestFileIDSilentForward(t *testing.T) {
	ctx := harness.Context
	user, err := database.GetUserByChatID(ctx, localUserID)
	if err != nil {
		t.Fatal(err)
	}
	original := *user
	t.Cleanup(func() {
		if err := database.UpdateUser(ctx, &original); err != nil {
			t.Error(err)
		}
	})
	user.FilenameStrategy = "template"
	user.FilenameTemplate = "{{.fileid}}_{{.origname}}"
	user.ConflictStrategy = "skip"
	if err := database.UpdateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	if err := harness.ClearLocal(); err != nil {
		t.Fatal(err)
	}
	peer := harness.UserPeer(localUserID)
	send := func(msg *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
			t.Fatal(err)
		}
	}
	save := func(data string) (*tg.Message, string) {
		t.Helper()
		msg := harness.Server.AddDocumentMessage(peer, peer, "video.mp4", []byte(data))
		doc := msg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
		doc.MimeType = "video/mp4"
		name := fmt.Sprintf("%d_video.mp4", doc.ID)
		send(msg)
		if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != data {
			t.Fatalf("%s: got %q, %v", name, b, err)
		}
		return msg, name
	}
	count := func() int64 {
		t.Helper()
		_, n, err := database.ListTaskRecords(ctx, database.TaskFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := count()
	first, name := save("video A")
	again := harness.Server.AddTextMessage(peer, peer, "new caption")
	again.SetMedia(first.Media)
	send(again)
	if got := count(); got != n+1 {
		t.Fatalf("repeated document created an extra task: %d -> %d", n, got)
	}
	save("video B")
	if got := count(); got != n+2 {
		t.Fatalf("same name, different ID: expected two new tasks, got %d", got-n)
	}
	privateIdle(t)
	if err := os.Remove(filepath.Join(harness.LocalPath, name)); err != nil {
		t.Fatal(err)
	}
	retry := harness.Server.AddTextMessage(peer, peer, "restore file")
	retry.SetMedia(first.Media)
	send(retry)
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != "video A" {
		t.Fatalf("after removal: got %q, %v", b, err)
	}
}
