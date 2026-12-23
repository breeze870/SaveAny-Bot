package shortcut

import (
	"fmt"
	"strings"
	"sync"

	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/msgelem"
	"github.com/krau/SaveAny-Bot/common/cache"
	"github.com/krau/SaveAny-Bot/common/tgdedup"
	"github.com/krau/SaveAny-Bot/common/utils/tgutil"
	"github.com/krau/SaveAny-Bot/config"
	"github.com/krau/SaveAny-Bot/core"
	tftask "github.com/krau/SaveAny-Bot/core/tasks/tfile"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/SaveAny-Bot/storage"
	"github.com/krau/mygotg/dispatcher"
	"github.com/krau/mygotg/ext"
	"github.com/rs/xid"
)

const HistoryCallback = "historydl"

func HistoryText(zh, en string) string {
	if strings.HasPrefix(strings.ToLower(config.C().Lang), "zh") {
		return zh
	}
	return en
}

type historyRetry struct {
	mu                sync.Mutex
	userID, chatID    int64
	storeID           uint
	storeName, target string
	file              tfile.TGFileMessage
	acrossDirs        bool
	offered, consumed bool
	conflict          string
}

func historyButton(label, token, action string) tg.KeyboardInlineButtonRow {
	return tg.KeyboardInlineButtonRow{Buttons: []tg.KeyboardInlineButton{
		markup.Callback(label, []byte(HistoryCallback+" "+token+" "+action)),
	}}
}

func historyNotice(userID, chatID int64, st storage.Storage, target string, f tfile.TGFileMessage, acrossDirs bool) (string, *tg.ReplyInlineMarkup) {
	text := HistoryText("曾下载过，已跳过：", "Previously downloaded; skipped: ") + f.Name()
	id := xid.New().String()
	plan := &historyRetry{userID: userID, chatID: chatID, storeID: storage.ID(st), storeName: st.Name(), target: target, file: f, acrossDirs: acrossDirs}
	if err := cache.Set(id, plan); err != nil {
		return text + "\n" + HistoryText("暂时无法创建重下入口，请重新转发。", "Retry unavailable. Please forward again."), nil
	}
	return text, &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{historyButton(HistoryText("仅本次重下", "Download again once"), id, "offer")}}
}

// HandleHistoryRetry uses only the original, already routed item, not the
// original batch or current rules. The token is bound to user and bot chat.
func HandleHistoryRetry(ctx *ext.Context, update *ext.Update, chatID int64) error {
	q := update.CallbackQuery
	answer := func(s string) error {
		ctx.AnswerCallback(msgelem.AlertCallbackAnswer(q.GetQueryID(), s))
		return dispatcher.EndGroups
	}
	pieces := strings.Fields(string(q.Data))
	if len(pieces) != 3 {
		return answer(HistoryText("操作已失效，请重新转发。", "This action expired. Forward the item again."))
	}
	token, act := pieces[1], pieces[2]
	retry, ok := cache.Get[*historyRetry](token)
	if !ok || retry.userID != q.GetUserID() || retry.chatID != chatID {
		return answer(HistoryText("操作已失效，请重新转发。", "This action expired. Forward the item again."))
	}
	retry.mu.Lock()
	defer retry.mu.Unlock()
	if retry.consumed {
		return answer(HistoryText("本次操作已处理。", "This action was already handled."))
	}
	ctxEdit := func(text string, rows ...tg.KeyboardInlineButtonRow) {
		ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{ID: q.GetMsgID(), Message: text, ReplyMarkup: &tg.ReplyInlineMarkup{Rows: rows}})
	}
	if act == "cancel" && retry.offered {
		retry.consumed = true
		ctxEdit(HistoryText("已取消重下。", "Redownload canceled."))
		return dispatcher.EndGroups
	}
	if act != "offer" && (!retry.offered || (act != "confirm" && act != "rename" && act != "overwrite")) {
		return answer(HistoryText("请先确认重下。", "Confirm the redownload first."))
	}
	st, err := storage.GetStorageByUserIDAndID(ctx, retry.userID, retry.storeID)
	if err != nil || st.Name() != retry.storeName {
		return answer(HistoryText("原存储已变更或不可用，请重新转发。", "Original storage is unavailable. Forward the item again."))
	}
	lease, active := tgdedup.ReserveActive(st, retry.target, retry.file, retry.acrossDirs)
	if active {
		return answer(HistoryText("该媒体已在队列中。", "This media is already queued."))
	}
	defer lease.Abort()
	conflict, err := tgdedup.ExistingPath(ctx, st, retry.target, retry.file)
	if err != nil {
		return answer(HistoryText("无法检查目标文件，请稍后重试。", "Cannot check the destination. Try again later."))
	}
	if act == "offer" || (act == "confirm" && conflict != "") || (act == "overwrite" && (retry.conflict == "" || retry.conflict != conflict)) {
		retry.offered = true
		retry.conflict = conflict
		rows := []tg.KeyboardInlineButtonRow{}
		label := HistoryText("确认仅本次重下：", "Confirm one-time redownload: ") + retry.file.Name()
		if conflict != "" {
			label += "\n" + HistoryText("目标已有同名文件：", "A destination file already exists: ") + conflict
			rows = append(rows, historyButton(HistoryText("重命名", "Rename"), token, "rename"), historyButton(HistoryText("覆盖", "Overwrite"), token, "overwrite"))
		} else {
			rows = append(rows, historyButton(HistoryText("确认重下", "Download again"), token, "confirm"))
		}
		rows = append(rows, historyButton(HistoryText("取消", "Cancel"), token, "cancel"))
		ctxEdit(label, rows...)
		return dispatcher.EndGroups
	}
	dst := retry.target
	inject := tgutil.ExtWithContext(ctx.Context, ctx)
	if conflict != "" {
		dst = conflict
	}
	if act == "overwrite" {
		inject = storage.WithOverwrite(inject)
	}
	id := xid.New().String()
	task, err := tftask.NewTGFileTask(id, inject, retry.file, st, dst, tftask.NewProgressTrack(q.GetMsgID(), chatID))
	if err == nil {
		err = core.AddTask(inject, task)
	}
	if err != nil {
		return answer(HistoryText("无法加入下载队列，请稍后再试。", "Could not queue the download. Try again later."))
	}
	lease.Commit(id)
	retry.consumed = true
	ctxEdit(fmt.Sprintf("%s%s", HistoryText("已加入下载队列：", "Download queued: "), retry.file.Name()))
	return dispatcher.EndGroups
}
