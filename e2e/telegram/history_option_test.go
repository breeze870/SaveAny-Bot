//go:build e2e

package telegrame2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/mygotg/ext"
)

func lastHistoryEdit(t *testing.T, action string) (int, []byte) {
	t.Helper()
	edits := harness.Server.Edits()
	for i := len(edits) - 1; i >= 0; i-- {
		if data := historyAction(edits[i].Markup, action); data != nil {
			return edits[i].ID, data
		}
	}
	t.Fatalf("no inline action %s in %d edits", action, len(edits))
	return 0, nil
}
func historyAction(markup tg.ReplyMarkupClass, action string) []byte {
	m, ok := markup.(*tg.ReplyInlineMarkup)
	if !ok {
		return nil
	}
	for _, row := range m.Rows {
		for _, button := range row.Buttons {
			if cb, ok := button.Type.(*tg.InlineButtonTypeCallback); ok && strings.HasPrefix(string(cb.Data), "historydl ") && strings.HasSuffix(string(cb.Data), " "+action) {
				return cb.Data
			}
		}
	}
	return nil
}
func pressHistory(t *testing.T, id int, user int64, data []byte) {
	t.Helper()
	q := &tg.UpdateBotCallbackQuery{QueryID: int64(id), UserID: user, Peer: harness.UserPeer(localUserID), MsgID: id}
	q.SetData(data)
	if err := harness.Dispatch(&ext.Update{CallbackQuery: q, UpdateClass: q, Entities: harness.Entities}); err != nil {
		t.Fatal(err)
	}
}
func TestHistorySwitchExistingReceiptAndSingleUse(t *testing.T) {
	usr := setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	payload := []byte("initial history bytes")
	orig := harness.Server.AddDocumentMessage(peer, peer, "history.txt", payload)
	doc := orig.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	name := fmt.Sprintf("%d_history.txt", doc.ID)
	file := filepath.Join(harness.LocalPath, name)
	dispatch := func(m *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(m)); err != nil {
			t.Fatal(err)
		}
	}
	repeat := func() {
		m := harness.Server.AddTextMessage(peer, peer, "repeat history")
		m.SetMedia(orig.Media)
		dispatch(m)
	}
	n := privateCount(t)
	dispatch(orig)
	if _, err := harness.WaitFile(name, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	privateIdle(t)
	if err := os.Rename(file, file+".archived"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSkipDownloadHistory(harness.Context, usr.ID, true); err != nil {
		t.Fatal(err)
	}
	repeat()
	if got := privateCount(t); got != n+1 {
		t.Fatalf("skipped task entered history: %d", got)
	}
	id, offer := lastHistoryEdit(t, "offer")
	pressHistory(t, id, localUserID+99, offer)
	if privateCount(t) != n+1 {
		t.Fatal("foreign requester queued a task")
	}
	pressHistory(t, id, localUserID, offer)
	id2, confirm := lastHistoryEdit(t, "confirm")
	if id2 != id || privateCount(t) != n+1 {
		t.Fatal("opening the confirmation queued a task")
	}
	pressHistory(t, id, localUserID, confirm)
	pressHistory(t, id, localUserID, confirm)
	if b, err := harness.WaitFile(name, 10*time.Second); err != nil || string(b) != string(payload) {
		t.Fatalf("redownload: %q %v", b, err)
	}
	privateIdle(t)
	if privateCount(t) != n+2 {
		t.Fatal("one-time button created multiple tasks")
	}
	// Existing files aren't overwritten when activating the history notice.
	repeat()
	id, offer = lastHistoryEdit(t, "offer")
	pressHistory(t, id, localUserID, offer)
	id2, cancel := lastHistoryEdit(t, "cancel")
	if id2 != id {
		t.Fatal("missing conflict confirmation")
	}
	e := harness.Server.Edits()[len(harness.Server.Edits())-1]
	if historyAction(e.Markup, "rename") == nil || historyAction(e.Markup, "overwrite") == nil {
		t.Fatal("missing explicit conflict choices")
	}
	pressHistory(t, id, localUserID, cancel)
	if privateCount(t) != n+2 {
		t.Fatal("cancel queued a task")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSkipDownloadHistory(harness.Context, usr.ID, false); err != nil {
		t.Fatal(err)
	}
	repeat()
	if _, err := harness.WaitFile(name, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	privateIdle(t)
	if privateCount(t) != n+3 {
		t.Fatal("switch off did not preserve old behavior")
	}
}

func TestHistoryAlbumRedownloadOnlySelected(t *testing.T) {
	usr := setupPrivateSkip(t)
	peer := harness.UserPeer(localUserID)
	a := harness.Server.AddDocumentMessage(peer, peer, "history-a.txt", []byte("a"))
	b := harness.Server.AddDocumentMessage(peer, peer, "history-b.txt", []byte("b"))
	name := func(m *tg.Message) string {
		d := m.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
		return fmt.Sprintf("%d_%s", d.ID, d.Attributes[0].(*tg.DocumentAttributeFilename).FileName)
	}
	an, bn := name(a), name(b)
	send := func(m *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(m)); err != nil {
			t.Fatal(err)
		}
	}
	n := privateCount(t)
	a.SetGroupedID(71011)
	b.SetGroupedID(71011)
	send(a)
	send(b)
	for _, f := range []string{an, bn} {
		if _, err := harness.WaitFile(f, 10*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	privateIdle(t)
	for _, f := range []string{an, bn} {
		if err := os.Remove(filepath.Join(harness.LocalPath, f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.SetSkipDownloadHistory(harness.Context, usr.ID, true); err != nil {
		t.Fatal(err)
	}
	before := len(harness.Server.Sent())
	for _, m := range []*tg.Message{a, b} {
		repeat := harness.Server.AddTextMessage(peer, peer, "repeat album")
		repeat.SetMedia(m.Media)
		repeat.SetGroupedID(71012)
		send(repeat)
	}
	var id int
	var offer []byte
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		entries := harness.Server.Sent()[before:]
		count := 0
		for _, m := range entries {
			if data := historyAction(m.Markup, "offer"); data != nil {
				count++
				if strings.Contains(m.Text, "history-a.txt") {
					id, offer = m.ID, data
				}
			}
		}
		if count == 2 && offer != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if offer == nil || privateCount(t) != n+1 {
		t.Fatal("batch should provide item-level retry without creating a task")
	}
	pressHistory(t, id, localUserID, offer)
	cid, confirm := lastHistoryEdit(t, "confirm")
	if cid != id {
		t.Fatal("wrong retry confirmation")
	}
	pressHistory(t, id, localUserID, confirm)
	if _, err := harness.WaitFile(an, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	privateIdle(t)
	if _, err := os.Stat(filepath.Join(harness.LocalPath, bn)); !os.IsNotExist(err) || privateCount(t) != n+2 {
		t.Fatal("retried more than the selected item")
	}
}

// Forwarding independent messages in one upstream merge window must preserve
// our filename template, scoped receipts and one-file history override.
func TestCustomHistoryAcrossMergeForwardWindow(t *testing.T) {
	for _, mode := range []string{"auto", "flat", "reverse"} {
		t.Run(mode, func(t *testing.T) { mergedHistory(t, mode) })
	}
}

func mergedHistory(t *testing.T, mode string) {
	usr := setupPrivateSkip(t)
	usr.MergeForward = true
	usr.MergeCreateDir = mode != "flat"
	usr.HistoryAcrossDirs = mode == "reverse"
	usr.SkipDownloadHistory = true
	if err := database.UpdateUser(harness.Context, usr); err != nil {
		t.Fatal(err)
	}
	peer := harness.UserPeer(localUserID)
	a := harness.Server.AddDocumentMessage(peer, peer, "merge-a.txt", []byte("merge A"))
	b := harness.Server.AddDocumentMessage(peer, peer, "merge-b.txt", []byte("merge B"))
	name := func(m *tg.Message) string {
		d := m.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
		return fmt.Sprintf("%d_%s", d.ID, d.Attributes[0].(*tg.DocumentAttributeFilename).FileName)
	}
	an, bn := name(a), name(b)
	folder := strings.TrimSuffix(an, filepath.Ext(an))
	if mode == "flat" {
		folder = ""
	}
	send := func(m *tg.Message) {
		t.Helper()
		if err := harness.Dispatch(harness.MessageUpdate(m)); err != nil {
			t.Fatal(err)
		}
	}
	n := privateCount(t)
	send(a)
	send(b)
	for _, f := range []string{an, bn} {
		if _, err := harness.WaitFile(filepath.Join(folder, f), 10*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	privateIdle(t)
	if privateCount(t) != n+1 {
		t.Fatal("merged window did not become exactly one task")
	}
	for _, f := range []string{an, bn} {
		if err := os.Remove(filepath.Join(harness.LocalPath, folder, f)); err != nil {
			t.Fatal(err)
		}
	}
	before := len(harness.Server.Sent())
	replay := []*tg.Message{a, b}
	if mode == "reverse" {
		replay = []*tg.Message{b, a}
		folder = strings.TrimSuffix(bn, filepath.Ext(bn))
	}
	for _, m := range replay {
		repeat := harness.Server.AddTextMessage(peer, peer, "repeat merged media")
		repeat.SetMedia(m.Media)
		send(repeat)
	}
	var id int
	var offer []byte
	count := 0
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		count = 0
		for _, m := range harness.Server.Sent()[before:] {
			if data := historyAction(m.Markup, "offer"); data != nil {
				count++
				if strings.Contains(m.Text, "merge-a.txt") {
					id, offer = m.ID, data
				}
			}
		}
		if count == 2 && offer != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if count != 2 || offer == nil || privateCount(t) != n+1 {
		t.Fatal("merged history did not skip both files")
	}
	pressHistory(t, id, localUserID, offer)
	cid, confirm := lastHistoryEdit(t, "confirm")
	if cid != id {
		t.Fatal("wrong retry confirmation")
	}
	pressHistory(t, id, localUserID, confirm)
	if data, err := harness.WaitFile(filepath.Join(folder, an), 10*time.Second); err != nil || string(data) != "merge A" {
		t.Fatalf("one-time redownload %q %v", data, err)
	}
	privateIdle(t)
	if _, err := os.Stat(filepath.Join(harness.LocalPath, folder, bn)); !os.IsNotExist(err) || privateCount(t) != n+2 {
		t.Fatal("retried more than one selection")
	}
}
