package shortcut

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/mediautil"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/msgelem"
	"github.com/krau/SaveAny-Bot/common/diaglog"
	"github.com/krau/SaveAny-Bot/common/i18n"
	"github.com/krau/SaveAny-Bot/common/i18n/i18nk"
	"github.com/krau/SaveAny-Bot/common/mediafilter"
	"github.com/krau/SaveAny-Bot/common/utils/tgutil"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/mygotg/dispatcher"
	"github.com/krau/mygotg/ext"
	"github.com/rs/xid"
)

const FilePrepCallback = "fileprep"
const filePrepTimeout = time.Minute
const filePrepReplyTimeout = 10 * time.Second

var filePreps sync.Map
var filePrepSlots = make(chan struct{}, 32)

type filePrepKey struct{}

type filePrep struct {
	token      string
	user, chat int64
	msg        int
	base       *ext.Context
	work       context.Context
	cancel     context.CancelFunc

	mu    sync.Mutex
	done  bool
	trace diaglog.Trace
	stage diaglog.Stage
}

// take is the boundary between preparation and a visible result or queue admission.
// Once somebody wins, no other path can edit the initial status or enqueue a task.
func (p *filePrep) take(expired bool, event diaglog.Event, reason diaglog.Reason) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done || (!expired && p.work.Err() != nil) {
		return false
	}
	p.done = true
	if event != "" {
		p.trace.Record(p.stage, event, reason)
	}
	filePreps.Delete(p.token)
	return true
}

func (p *filePrep) setStage(stage diaglog.Stage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return
	}
	p.stage = stage
	p.trace.Record(stage, diaglog.Running, "")
}

// MarkFilePrepStage adds a safe diagnostic stage without exposing media or storage details.
func MarkFilePrepStage(ctx context.Context, stage diaglog.Stage) {
	if p, ok := ctx.Value(filePrepKey{}).(*filePrep); ok {
		p.setStage(stage)
	}
}

func filePrepContext(base *ext.Context, c context.Context) *ext.Context {
	return ext.NewContext(c, base.Raw, base.PeerStorage, base.Self, base.Sender, base.Entities, false)
}

func (p *filePrep) edit(req *tg.MessagesEditMessageRequest) {
	_, _ = p.replaceStatus(req, false)
}

// replaceStatus updates the preparation message, or returns the replacement
// message ID if Telegram would not edit it.
func (p *filePrep) replaceStatus(req *tg.MessagesEditMessageRequest, removeOld bool) (int, error) {
	req.ID = p.msg
	if req.ReplyMarkup == nil {
		req.SetReplyMarkup(&tg.ReplyInlineMarkup{})
	}
	c, cancel := context.WithTimeout(p.base.Context, filePrepReplyTimeout)
	defer cancel()
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		try, stop := context.WithTimeout(c, filePrepReplyTimeout/3)
		_, err = filePrepContext(p.base, try).EditMessage(p.chat, req)
		stop()
		if err == nil || tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
			return p.msg, nil
		}
		if tgerr.Is(err, "MESSAGE_ID_INVALID", "MESSAGE_EDIT_TIME_EXPIRED") || c.Err() != nil {
			break
		}
	}
	logger := log.FromContext(p.base)
	p.trace.Record(diaglog.Notify, diaglog.Warning, diaglog.EditFailed)
	logger.Warnf("Failed to edit Telegram file preparation status: %v", err)
	// If editing is unavailable, send the result (including any picker)
	// once in the same chat. The old Cancel token is already inactive.
	fallback := &tg.MessagesSendMessageRequest{Message: req.Message}
	if len(req.Entities) > 0 {
		fallback.SetEntities(req.Entities)
	}
	if m, ok := req.ReplyMarkup.(*tg.ReplyInlineMarkup); ok && len(m.Rows) > 0 {
		fallback.SetReplyMarkup(m)
	}
	msg, err := filePrepContext(p.base, c).SendMessage(p.chat, fallback)
	if err != nil {
		logger.Warnf("Failed to send Telegram file preparation result: %v", err)
		return 0, err
	}
	if removeOld && msg.ID != p.msg {
		cleanup, stop := context.WithTimeout(p.base.Context, filePrepReplyTimeout)
		defer stop()
		if err := filePrepContext(p.base, cleanup).DeleteMessages(p.chat, []int{p.msg}); err != nil && !tgerr.Is(err, "MESSAGE_ID_INVALID") {
			p.trace.Record(diaglog.Notify, diaglog.Warning, diaglog.EditFailed)
			logger.Warnf("Failed to remove superseded Telegram file preparation status: %v", err)
		}
	}
	return msg.ID, nil
}

// Progress calls this sender serially for queued, running and final updates.
// Once a fallback creates a replacement, progress follows that message.
func (p *filePrep) taskProgressSender() tgutil.ProgressSender {
	var statusID int
	return func(ctx context.Context, chatID int64, req *tg.MessagesEditMessageRequest) error {
		if req.ReplyMarkup == nil {
			req.SetReplyMarkup(&tg.ReplyInlineMarkup{})
		}
		if statusID == 0 {
			id, err := p.replaceStatus(req, true)
			if err != nil {
				return err
			}
			statusID = id
			return nil
		}
		req.ID = statusID
		return tgutil.SendProgressEdit(ctx, chatID, req)
	}
}

func (p *filePrep) show(text string) {
	p.edit(&tg.MessagesEditMessageRequest{Message: text})
}

func HandleFilePrepCancel(ctx *ext.Context, update *ext.Update) error {
	q := update.CallbackQuery
	data := strings.Fields(string(q.Data))
	answer := func(text string) {
		c, cancel := context.WithTimeout(ctx.Context, filePrepReplyTimeout)
		defer cancel()
		_, _ = filePrepContext(ctx, c).AnswerCallback(msgelem.AlertCallbackAnswer(q.GetQueryID(), text))
	}
	expired := HistoryText("这次获取已结束，若已入队请到任务列表取消。", "Preparation ended. If queued, cancel it in the task list.")
	if len(data) != 2 || data[0] != FilePrepCallback {
		answer(expired)
		return dispatcher.EndGroups
	}
	v, ok := filePreps.Load(data[1])
	if !ok {
		answer(expired)
		return dispatcher.EndGroups
	}
	p := v.(*filePrep)
	if p.user != q.GetUserID() || p.chat != tgutil.ChatID(update) || p.msg != q.GetMsgID() {
		answer(HistoryText("只有发起人可以取消这次获取。", "Only the requester can cancel this preparation."))
		return dispatcher.EndGroups
	}
	if !p.take(false, diaglog.Canceled, "") {
		answer(expired)
		return dispatcher.EndGroups
	}
	p.cancel()
	text := HistoryText("已取消获取文件信息，未创建下载任务。", "File preparation cancelled. No download was queued.")
	// Answer independently of editing the original status.
	go p.show(text)
	answer(text)
	return dispatcher.EndGroups
}

type filePrepWork func(*ext.Context, tfile.TGFileMessage, int) (*tg.MessagesEditMessageRequest, error)

// prepare off the serial dispatcher so the callback can be handled while a
// storage check or a Telegram request is still waiting.
func PrepareFileFromMessage(ctx *ext.Context, update *ext.Update, message *tg.Message, work filePrepWork, opts ...tfile.TGFileOption) error {
	media := message.Media
	if !mediautil.IsSupported(media) {
		return dispatcher.ContinueGroups
	}
	if !mediafilter.Allowed(media) {
		return dispatcher.EndGroups
	}
	select {
	case filePrepSlots <- struct{}{}:
	default:
		c, cancel := context.WithTimeout(ctx.Context, filePrepReplyTimeout)
		defer cancel()
		_, _ = filePrepContext(ctx, c).Reply(update, ext.ReplyTextString(HistoryText("正在处理的文件过多，请稍后重试。", "Too many files are being prepared. Try again shortly.")), nil)
		return dispatcher.EndGroups
	}

	p := &filePrep{token: xid.New().String(), user: tgutil.SenderID(update), chat: tgutil.ChatID(update), base: ctx, trace: diaglog.Begin()}
	p.setStage(diaglog.Notify)
	button := markup.Callback(HistoryText("取消", "Cancel"), []byte(FilePrepCallback+" "+p.token))
	replyCtx, stopReply := context.WithTimeout(ctx.Context, filePrepReplyTimeout)
	msg, err := filePrepContext(ctx, replyCtx).Reply(update, ext.ReplyTextString(i18n.T(i18nk.BotMsgCommonInfoFetchingFileInfo)), &ext.ReplyOpts{
		Markup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{button}}}},
	})
	stopReply()
	if err != nil {
		<-filePrepSlots
		p.trace.Record(diaglog.Notify, diaglog.Failed, diaglog.Classify(err))
		log.FromContext(ctx).Warnf("Failed to reply before preparing Telegram file: %v", err)
		return dispatcher.EndGroups
	}

	p.msg = msg.ID
	p.work, p.cancel = context.WithTimeout(ctx.Context, filePrepTimeout)
	filePreps.Store(p.token, p)
	context.AfterFunc(p.work, func() {
		if p.work.Err() == context.DeadlineExceeded && p.take(true, diaglog.TimedOut, diaglog.Timeout) {
			p.show(HistoryText("获取文件信息超时（60 秒），未创建下载任务。请重试。", "File preparation timed out (60 seconds). No download was queued. Try again."))
		} else if p.work.Err() != context.DeadlineExceeded {
			p.take(true, diaglog.Canceled, "")
		}
	})

	go func() {
		defer func() { <-filePrepSlots }()
		defer p.cancel()
		fail := func(err error) {
			if p.take(false, diaglog.Failed, diaglog.Classify(err)) {
				log.FromContext(ctx).Warnf("Telegram file preparation failed: %v", err)
				p.show(i18n.T(i18nk.BotMsgCommonErrorGetFileFailed, map[string]any{"Error": err.Error()}))
			}
		}
		defer func() {
			if v := recover(); v != nil {
				fail(fmt.Errorf("unexpected preparation error: %v", v))
			}
		}()
		p.setStage(diaglog.Media)
		file, err := tfile.FromMediaMessage(media, ctx.Raw, message, opts...)
		if err != nil {
			fail(err)
			return
		}
		child := filePrepContext(ctx, context.WithValue(p.work, filePrepKey{}, p))
		req, err := work(child, file, msg.ID)
		if err != nil && err != dispatcher.EndGroups {
			fail(err)
			return
		}
		if req != nil && p.take(false, diaglog.Completed, "") {
			p.edit(req)
		}
	}()
	return dispatcher.EndGroups
}
