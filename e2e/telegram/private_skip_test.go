//go:build e2e

package telegrame2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot/handlers"
	userclient "github.com/krau/SaveAny-Bot/client/user"
	"github.com/krau/SaveAny-Bot/config"
	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/rule"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/mygotg/ext"
)

func setupPrivateSkip(t *testing.T) *database.User {
	t.Helper()
	privateIdle(t)
	originalCfg := config.C()
	nonStream := originalCfg
	nonStream.Stream = false
	config.Set(nonStream)
	t.Cleanup(func() {
		privateIdle(t)
		config.Set(originalCfg)
	})
	usr, err := database.GetUserByChatID(harness.Context, localUserID)
	if err != nil {
		t.Fatal(err)
	}
	orig := *usr
	t.Cleanup(func() {
		if err := database.UpdateUser(harness.Context, &orig); err != nil {
			t.Error(err)
		}
	})
	usr.FilenameStrategy, usr.FilenameTemplate, usr.ConflictStrategy = "template", "{{.fileid}}_{{.origname}}", "skip"
	if err := database.UpdateUser(harness.Context, usr); err != nil {
		t.Fatal(err)
	}
	return usr
}

func privateCount(t *testing.T) int64 {
	t.Helper()
	_, n, err := database.ListTaskRecords(harness.Context, database.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func privateIdle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for core.ActiveTaskCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if core.ActiveTaskCount() != 0 {
		t.Fatal("queue did not become idle")
	}
}

func TestPrivateSkipPendingAndInferredExtension(t *testing.T) {
	setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	text := "This test saves plain text with a filename that has no extension.\n"
	first := harness.Server.AddDocumentMessage(peer, peer, "no_suffix", []byte(text))
	id := first.Media.(*tg.MessageMediaDocument).Document.(*tg.Document).ID
	name := fmt.Sprintf("%d_no_suffix.txt", id)
	full := filepath.Join(harness.LocalPath, name)
	send := func(msg *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
			t.Fatal(err)
		}
	}
	repeat := func() {
		t.Helper()
		msg := harness.Server.AddTextMessage(peer, peer, "same media under a new message")
		msg.SetMedia(first.Media)
		send(msg)
	}
	gate := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(gate) }) }
	harness.Server.SetDownloadGate(gate)
	t.Cleanup(func() { release(); harness.Server.SetDownloadGate(nil) })
	n := privateCount(t)
	send(first)
	repeat()
	if got := privateCount(t); got != n+1 {
		t.Fatalf("while pending: got %d tasks, want %d", got, n+1)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatalf("test did not block download: %v", err)
	}
	release()
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != text {
		t.Fatalf("inferred suffix file: %q %v", b, err)
	}
	privateIdle(t)
	repeat()
	if got := privateCount(t); got != n+1 {
		t.Fatalf("after publishing: got %d tasks, want %d", got, n+1)
	}
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	repeat()
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != text {
		t.Fatalf("retry after removal: %q %v", b, err)
	}
	privateIdle(t)
	if got := privateCount(t); got != n+2 {
		t.Fatalf("after removal: got %d tasks, want %d", got, n+2)
	}
}

func TestPrivateSkipWatch(t *testing.T)           { privateWatch(t, false, false) }
func TestPrivateHistoryWatch(t *testing.T)        { privateWatch(t, true, false) }
func TestCrossDirectoryHistoryWatch(t *testing.T) { privateWatch(t, true, true) }
func privateWatch(t *testing.T, history, across bool) {
	usr := setupPrivateSkip(t)
	usr.HistoryAcrossDirs = across
	if err := database.UpdateUser(harness.Context, usr); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSkipDownloadHistory(harness.Context, usr.ID, history); err != nil {
		t.Fatal(err)
	}
	peer := harness.UserPeer(localUserID)
	chatID := localUserID
	if err := usr.WatchChat(harness.Context, database.WatchChat{UserID: usr.ID, ChatID: chatID}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := usr.UnwatchChat(harness.Context, chatID); err != nil {
			t.Error(err)
		}
	})
	watchCtx, cancel := context.WithCancel(harness.Context)
	done := make(chan struct{})
	events := make(chan userclient.MediaMessageEvent)
	barrier := make(chan struct{}, 12)
	go func() {
		defer close(done)
		handlers.RunWatchMediaEvents(watchCtx, events, func() *ext.Context {
			barrier <- struct{}{}
			return harness.Ext
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("watcher did not stop")
		}
	})
	first := harness.Server.AddDocumentMessage(peer, peer, "watched.txt", []byte("watched"))
	doc := first.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	event := func(msg *tg.Message, destination int64) {
		t.Helper()
		f, err := tfile.FromMediaMessage(msg.Media, harness.Ext.Raw, msg)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case events <- userclient.MediaMessageEvent{Ctx: harness.Ext, ChatID: destination, MessageID: msg.ID, File: f}:
		case <-time.After(2 * time.Second):
			t.Fatal("watcher did not receive media")
		}
	}
	n := privateCount(t)
	event(first, chatID)
	name := fmt.Sprintf("%d_watched.txt", doc.ID)
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != "watched" {
		t.Fatalf("initial watch: %q %v", b, err)
	}
	privateIdle(t)
	if history {
		if err := os.Remove(filepath.Join(harness.LocalPath, name)); err != nil {
			t.Fatal(err)
		}
	}
	notices := len(harness.Server.Sent())
	again := harness.Server.AddTextMessage(peer, peer, "watched duplicate")
	again.SetMedia(first.Media)
	event(again, chatID)
	event(again, -999) // not watched; seeing this event means prior handling finished.
	for range 3 {
		select {
		case <-barrier:
		case <-time.After(2 * time.Second):
			t.Fatal("watch stalled")
		}
	}
	if got := privateCount(t); got != n+1 {
		t.Fatalf("watched duplicate: got %d tasks, want %d", got, n+1)
	}

	if history && len(harness.Server.Sent()) != notices {
		t.Fatal("watched skips should be silent")
	}
	albumRule := database.Rule{UserID: usr.ID, Type: rule.IsAlbum.String(), Content: "true", DirPath: rule.RuleDirPathNewForAlbum}
	if err := database.CreateRule(harness.Context, &albumRule); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.DeleteRule(harness.Context, albumRule.ID, usr.ID) })
	if err := database.UpdateUserApplyRule(harness.Context, usr.ChatID, true); err != nil {
		t.Fatal(err)
	}
	other := harness.Server.AddDocumentMessage(peer, peer, "other.txt", []byte("other album member"))
	otherID := other.Media.(*tg.MessageMediaDocument).Document.(*tg.Document).ID
	first.SetGroupedID(70002)
	other.SetGroupedID(70002)
	event(first, chatID)
	event(other, chatID)
	for filename := range map[string]struct{}{name: {}, fmt.Sprintf("%d_other.txt", otherID): {}} {
		albumPath := filepath.Join(fmt.Sprintf("%d_watched", doc.ID), filename)
		if across && filename == name {
			continue
		}
		if _, err := harness.WaitFile(albumPath, 10*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	privateIdle(t)
	// Re-forward the same two items as a different Telegram album.
	again.SetGroupedID(70003)
	otherAgain := harness.Server.AddTextMessage(peer, peer, "album duplicate")
	otherAgain.SetMedia(other.Media)
	otherAgain.SetGroupedID(70003)
	event(again, chatID)
	event(otherAgain, chatID)
	timeout := max(config.C().Telegram.MediaGroupTimeout, 1)
	time.Sleep(time.Duration(timeout)*time.Second + 200*time.Millisecond)
	want := n + 3
	if across {
		want--
		if _, err := os.Stat(filepath.Join(harness.LocalPath, fmt.Sprintf("%d_watched", doc.ID), name)); !os.IsNotExist(err) {
			t.Fatal("watched duplicate was saved in a new folder")
		}
	}
	if got := privateCount(t); got != want {
		t.Fatalf("watched album duplicate: got %d tasks, want %d", got, want)
	}
}

func TestPrivateSkipMixedAlbum(t *testing.T) {
	setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	docMsg := harness.Server.AddDocumentMessage(peer, peer, "album.txt", []byte("album document"))
	rawPhoto := "\x89PNG\r\n\x1a\nfixture"
	photoMsg := harness.Server.AddDocumentMessage(peer, peer, "thumbnail", []byte(rawPhoto))
	doc := docMsg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	photoID := photoMsg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document).ID
	photoMsg.SetMedia(&tg.MessageMediaPhoto{Photo: &tg.Photo{
		ID: photoID, AccessHash: 1, FileReference: []byte{1}, DCID: 2,
		Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 1, H: 1, Size: len(rawPhoto)}},
	}})
	// Both items are initially delivered to the Bot as a single album.
	docMsg.SetGroupedID(70001)
	photoMsg.SetGroupedID(70001)
	send := func(msg *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
			t.Fatal(err)
		}
	}
	n := privateCount(t)
	send(docMsg)
	send(photoMsg)
	for name, content := range map[string]string{
		fmt.Sprintf("%d_album.txt", doc.ID):        "album document",
		fmt.Sprintf("%d_%d.png", photoID, photoID): rawPhoto,
	} {
		if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != content {
			t.Fatalf("album %s: %q %v", name, b, err)
		}
	}
	privateIdle(t)
	again := harness.Server.AddTextMessage(peer, peer, "photo forwarded separately")
	again.SetMedia(photoMsg.Media)
	send(again)
	if got := privateCount(t); got != n+1 {
		t.Fatalf("mixed album/standalone duplicate: got %d tasks, want %d", got, n+1)
	}
}

func TestPrivateSkipRecognizesPreviousPackageSuffix(t *testing.T) {
	setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	msg := harness.Server.AddDocumentMessage(peer, peer, "legacy", []byte("legacy contents"))
	id := msg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document).ID
	full := filepath.Join(harness.LocalPath, fmt.Sprintf("%d_legacy.txt", id))
	if err := os.WriteFile(full, []byte("previous build already downloaded this"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(full) })
	n := privateCount(t)
	if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
		t.Fatal(err)
	}
	if got := privateCount(t); got != n {
		t.Fatalf("old file: got %d tasks, want %d", got, n)
	}
}

func TestPrivateSkipCancelledTaskCanRetry(t *testing.T) {
	setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	msg := harness.Server.AddDocumentMessage(peer, peer, "retry-after-cancel.txt", []byte("retry me"))
	id := msg.Media.(*tg.MessageMediaDocument).Document.(*tg.Document).ID
	gate := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(gate) }) }
	harness.Server.SetDownloadGate(gate)
	t.Cleanup(func() { release(); harness.Server.SetDownloadGate(nil) })
	n := privateCount(t)
	if err := harness.Dispatch(harness.MessageUpdate(msg)); err != nil {
		t.Fatal(err)
	}
	rows, got, err := database.ListTaskRecords(harness.Context, database.TaskFilter{Limit: 1})
	if err != nil || got != n+1 || len(rows) != 1 {
		t.Fatalf("expected one new task: %d %v", got, err)
	}
	if err := core.CancelTask(harness.Context, rows[0].TaskID); err != nil {
		t.Fatal(err)
	}
	release()
	privateIdle(t)
	repeat := harness.Server.AddTextMessage(peer, peer, "send the cancelled media again")
	repeat.SetMedia(msg.Media)
	if err := harness.Dispatch(harness.MessageUpdate(repeat)); err != nil {
		t.Fatal(err)
	}
	if got := privateCount(t); got != n+2 {
		t.Fatalf("retry after cancel: got %d tasks, want %d", got, n+2)
	}
	name := fmt.Sprintf("%d_retry-after-cancel.txt", id)
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != "retry me" {
		t.Fatalf("retry file: %q %v", b, err)
	}
}
