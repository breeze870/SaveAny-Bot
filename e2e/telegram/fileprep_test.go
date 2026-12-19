//go:build e2e

package telegrame2e

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/shortcut"
	"github.com/krau/SaveAny-Bot/common/diaglog"
	"github.com/krau/SaveAny-Bot/storage"
	"github.com/krau/mygotg/ext"
)

type slowCheckStorage struct {
	storage.Storage
	started chan struct{}
	ended   chan error
	block   bool
}

func (s *slowCheckStorage) Exists(ctx context.Context, path string) (bool, error) {
	if s.block && strings.HasSuffix(path, "_slow-prep.txt") {
		s.started <- struct{}{}
		<-ctx.Done()
		s.ended <- ctx.Err()
		return false, ctx.Err()
	}
	if strings.HasSuffix(path, "_broken-prep.txt") {
		return false, errors.New("forced storage failure")
	}
	return s.Storage.Exists(ctx, path)
}

func filePrepPayload(markup tg.ReplyMarkupClass) []byte {
	m, ok := markup.(*tg.ReplyInlineMarkup)
	if !ok {
		return nil
	}
	for _, row := range m.Rows {
		for _, b := range row.Buttons {
			if cb, ok := b.Type.(*tg.InlineButtonTypeCallback); ok && strings.HasPrefix(string(cb.Data), shortcut.FilePrepCallback+" ") {
				return cb.Data
			}
		}
	}
	return nil
}

func waitPrepEdit(t *testing.T, id int, limit time.Duration) Edit {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		for _, e := range harness.Server.Edits() {
			if e.ID == id {
				return e
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no final edit for file preparation %d", id)
	return Edit{}
}

func TestFilePreparationCancelAndTimeout(t *testing.T) {
	setupPrivateSkip(t)
	st, ok := storage.GetStorage("local")
	if !ok {
		t.Fatal("missing local test storage")
	}
	slow := &slowCheckStorage{Storage: st, started: make(chan struct{}, 2), ended: make(chan error, 2), block: true}
	storage.Storages["local"] = slow
	t.Cleanup(func() { storage.Storages["local"] = st })
	peer := harness.UserPeer(localUserID)
	m := harness.Server.AddDocumentMessage(peer, peer, "slow-prep.txt", []byte("test content"))
	dispatch := func(m *tg.Message) SentMessage {
		t.Helper()
		if err := harness.Dispatcher.Dispatch(harness.Ext, harness.MessageUpdate(m)); err != nil {
			t.Fatal(err)
		}
		sent := harness.Server.Sent()
		reply := sent[len(sent)-1]
		if filePrepPayload(reply.Markup) == nil {
			t.Fatalf("cancel button missing: %+v", reply)
		}
		return reply
	}
	click := func(msg int, user, chat int64, data []byte) {
		t.Helper()
		q := &tg.UpdateBotCallbackQuery{QueryID: int64(msg), UserID: user, Peer: harness.UserPeer(chat), MsgID: msg}
		q.SetData(data)
		if err := harness.Dispatcher.Dispatch(harness.Ext, &ext.Update{CallbackQuery: q, UpdateClass: q, Entities: harness.Entities}); err != nil {
			t.Fatal(err)
		}
	}
	waitStart := func() {
		t.Helper()
		select {
		case <-slow.started:
		case <-time.After(3 * time.Second):
			t.Fatal("storage check did not start")
		}
	}
	waitEnd := func(want error, limit time.Duration) {
		t.Helper()
		select {
		case err := <-slow.ended:
			if !errors.Is(err, want) {
				t.Fatalf("storage context: %v; want %v", err, want)
			}
		case <-time.After(limit):
			t.Fatal("storage check never stopped")
		}
	}
	n := privateCount(t)
	reply := dispatch(m)
	waitStart()
	data := filePrepPayload(reply.Markup)
	click(reply.ID, tgUserID, localUserID, data)
	click(reply.ID, localUserID, tgUserID, data)
	click(reply.ID+1, localUserID, localUserID, data)
	select {
	case <-slow.ended:
		t.Fatal("foreign callback cancelled the request")
	default:
	}
	click(reply.ID, localUserID, localUserID, data)
	waitEnd(context.Canceled, 2*time.Second)
	e := waitPrepEdit(t, reply.ID, 2*time.Second)
	if !strings.Contains(e.Text, "已取消") || filePrepPayload(e.Markup) != nil {
		t.Fatalf("bad cancelled status: %+v", e)
	}
	click(reply.ID, localUserID, localUserID, data)
	if privateCount(t) != n {
		t.Fatal("cancelled preparation created a task")
	}

	assertEvent := func(stage diaglog.Stage, event diaglog.Event, reason diaglog.Reason) {
		t.Helper()
		for _, row := range diaglog.Recent() {
			if row.Stage == stage && row.Event == event && row.Reason == reason {
				return
			}
		}
		t.Fatalf("diagnostic not recorded: %s %s %s", stage, event, reason)
	}
	assertEvent(diaglog.Probe, diaglog.Canceled, "")

	// Resend the same original to certify that cancellation released its dedup lease.
	// Wait for the storage check's error to unwind the previous worker, then
	// block the second attempt and observe the real production deadline.
	waitUntil := time.Now().Add(3 * time.Second)
	var timeoutReply SentMessage
	for {
		timeoutReply = dispatch(m)
		select {
		case <-slow.started:
		case <-time.After(25 * time.Millisecond):
			if time.Now().After(waitUntil) {
				t.Fatal("cancel did not release dedup lease")
			}
			_ = waitPrepEdit(t, timeoutReply.ID, time.Second)
			continue
		}
		break
	}
	// The stalled request must not prevent an unrelated download.
	other := harness.Server.AddDocumentMessage(peer, peer, "unrelated-prep.txt", []byte("other content"))
	doc := other.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	otherReply := dispatch(other)
	if _, err := harness.WaitFile(fmtPrepName(doc.ID, "unrelated-prep.txt"), 10*time.Second); err != nil {
		t.Fatal(err)
	}
	_ = waitPrepEdit(t, otherReply.ID, 2*time.Second)
	waitEnd(context.DeadlineExceeded, 65*time.Second)
	e = waitPrepEdit(t, timeoutReply.ID, 3*time.Second)
	if !strings.Contains(e.Text, "超时") || filePrepPayload(e.Markup) != nil {
		t.Fatalf("bad timeout status: %+v", e)
	}
	assertEvent(diaglog.Probe, diaglog.TimedOut, diaglog.Timeout)
	if privateCount(t) != n+1 {
		t.Fatal("timed-out preparation entered task history")
	}

	broken := harness.Server.AddDocumentMessage(peer, peer, "broken-prep.txt", []byte("will not be queued"))
	harness.Server.FailNextPrepEdit()
	e = waitPrepEdit(t, dispatch(broken).ID, 3*time.Second)
	if !strings.Contains(e.Text, "forced storage failure") || filePrepPayload(e.Markup) != nil {
		t.Fatalf("bad storage failure status: %+v", e)
	}
	assertEvent(diaglog.Probe, diaglog.Failed, diaglog.Other)
}

func fmtPrepName(id int64, name string) string { return fmt.Sprintf("%d_%s", id, name) }
