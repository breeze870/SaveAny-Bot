package handlers

import (
	"github.com/charmbracelet/log"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/dirutil"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/mediautil"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/msgelem"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/shortcut"
	"github.com/krau/SaveAny-Bot/common/diaglog"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/SaveAny-Bot/storage"
	"github.com/krau/mygotg/ext"
)

func handleMediaMessage(ctx *ext.Context, update *ext.Update) error {
	logger := log.FromContext(ctx)
	message := update.EffectiveMessage.Message
	userId := responsibleUserID(update)
	userDB, err := database.GetUserByChatID(ctx, userId)
	if err != nil {
		return err
	}
	groupID, isGroup := message.GetGroupedID()
	if userDB.MergeForward {
		return handleGroupMediaMessage(ctx, update, message, 0, true)
	}
	if isGroup && groupID != 0 {
		return handleGroupMediaMessage(ctx, update, message, groupID, false)
	}
	logger.Debugf("Got media: %s", message.Media.TypeName())
	tfOpts := mediautil.TfileOptions(ctx, userDB, message)
	return shortcut.PrepareFileFromMessage(ctx, update, message, func(prep *ext.Context, file tfile.TGFileMessage, msgID int) (*tg.MessagesEditMessageRequest, error) {
		shortcut.MarkFilePrepStage(prep, diaglog.Choose)
		return msgelem.BuildAddOneSelectStorageMessage(prep, storage.GetUserStorages(prep, userId), file, msgID)
	}, tfOpts...)
}

func handleSilentSaveMedia(ctx *ext.Context, update *ext.Update) error {
	logger := log.FromContext(ctx)
	stor := storage.FromContext(ctx)
	message := update.EffectiveMessage.Message
	userID := responsibleUserID(update)
	userDB, err := database.GetUserByChatID(ctx, userID)
	if err != nil {
		return err
	}
	groupID, isGroup := message.GetGroupedID()
	if userDB.MergeForward {
		return handleGroupMediaMessage(ctx, update, message, 0, true)
	}
	if isGroup && groupID != 0 {
		return handleGroupMediaMessage(ctx, update, message, groupID, false)
	}
	logger.Debugf("Got media: %s", message.Media.TypeName())
	tfOpts := mediautil.TfileOptions(ctx, userDB, message)
	return shortcut.PrepareFileFromMessage(ctx, update, message, func(prep *ext.Context, file tfile.TGFileMessage, msgID int) (*tg.MessagesEditMessageRequest, error) {
		return nil, shortcut.CreateAndAddTGFileTaskWithEdit(prep, userID, chatID(update), stor, dirutil.PathFromContext(prep), file, msgID)
	}, tfOpts...)
}
