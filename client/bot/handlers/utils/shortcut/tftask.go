package shortcut

import (
	"fmt"
	"path"
	"strings"

	"github.com/charmbracelet/log"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/conflictutil"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/mediautil"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/msgelem"
	"github.com/krau/SaveAny-Bot/client/bot/handlers/utils/ruleutil"
	"github.com/krau/SaveAny-Bot/common/diaglog"
	"github.com/krau/SaveAny-Bot/common/i18n"
	"github.com/krau/SaveAny-Bot/common/i18n/i18nk"
	"github.com/krau/SaveAny-Bot/common/tgdedup"
	"github.com/krau/SaveAny-Bot/common/utils/tgutil"
	"github.com/krau/SaveAny-Bot/config"
	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/core/tasks/batchtfile"
	tftask "github.com/krau/SaveAny-Bot/core/tasks/tfile"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/SaveAny-Bot/pkg/tcbdata"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/SaveAny-Bot/storage"
	"github.com/krau/mygotg/dispatcher"
	"github.com/krau/mygotg/ext"
	"github.com/rs/xid"
)

func CreateAndAddTGFileTaskWithEdit(ctx *ext.Context, userID, chatID int64, stor storage.Storage, dirPath string, file tfile.TGFileMessage, trackMsgID int, conflictStrategy ...string) error {
	prep, _ := ctx.Value(filePrepKey{}).(*filePrep)
	admitted := false
	editAs := func(req *tg.MessagesEditMessageRequest, event diaglog.Event, reason diaglog.Reason) {
		if prep == nil {
			ctx.EditMessage(chatID, req)
		} else if admitted || prep.take(false, event, reason) {
			prep.edit(req)
		}
	}

	edit := func(req *tg.MessagesEditMessageRequest) { editAs(req, diaglog.Completed, "") }
	fail := func(err error, req *tg.MessagesEditMessageRequest) {
		editAs(req, diaglog.Failed, diaglog.Classify(err))
	}

	MarkFilePrepStage(ctx, diaglog.Route)
	logger := log.FromContext(ctx)
	strategy := selectedConflictStrategy(conflictStrategy)
	user, err := database.GetUserByChatID(ctx, userID)
	if err != nil {
		logger.Errorf("Failed to get user by chat ID: %s", err)
		fail(err, &tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonErrorGetUserWithErrFailed, map[string]any{
				"Error": err.Error(),
			}),
		})
		return dispatcher.EndGroups
	}
	strategy = conflictutil.ResolveStrategy(user, strategy)
	if user.ApplyRule && user.Rules != nil {
		matched, matchedStorageName, matchedDirPath := ruleutil.ApplyRule(ctx, user.Rules, ruleutil.NewInput(file))
		if !matched {
			goto startCreateTask
		}
		dirPath = matchedDirPath.Resolve(dirPath)
		if matchedStorageName.Usable() {
			stor, err = storage.GetStorageByUserIDAndName(ctx, user.ChatID, matchedStorageName.String())
			if err != nil {
				logger.Errorf("Failed to get storage by user ID and name: %s", err)
				fail(err, &tg.MessagesEditMessageRequest{
					ID: trackMsgID,
					Message: i18n.T(i18nk.BotMsgCommonErrorGetStorageFailed, map[string]any{
						"Error": err.Error(),
					}),
				})
				return dispatcher.EndGroups
			}
		}
	}
startCreateTask:
	storagePath := path.Join(dirPath, file.Name())
	var lease *tgdedup.Lease
	defer func() { lease.Abort() }()
	if strategy == tcbdata.ConflictStrategyAsk || strategy == tcbdata.ConflictStrategySkip {
		MarkFilePrepStage(ctx, diaglog.Probe)
		var exists bool
		var err error
		if strategy == tcbdata.ConflictStrategySkip {
			var reason tgdedup.Reason
			lease, reason, err = tgdedup.Check(ctx, stor, storagePath, file, user.SkipDownloadHistory, user.HistoryAcrossDirs)
			if err == nil && reason == tgdedup.PreviouslySaved {
				msg, buttons := historyNotice(userID, chatID, stor, storagePath, file, user.HistoryAcrossDirs)
				reply := &tg.MessagesEditMessageRequest{ID: trackMsgID, Message: msg}
				if buttons != nil {
					reply.ReplyMarkup = buttons
				}
				edit(reply)
				return dispatcher.EndGroups
			}
			if err == nil && reason == tgdedup.InProgress && user.SkipDownloadHistory {
				edit(&tg.MessagesEditMessageRequest{ID: trackMsgID, Message: HistoryText("该媒体已在队列中。", "This media is already queued.")})
				return dispatcher.EndGroups
			}
			exists = reason != tgdedup.Allow
		} else {
			exists, err = stor.Exists(ctx, storagePath)
		}
		if err != nil {
			return fmt.Errorf("failed to check storage path %s: %w", storagePath, err)
		}
		if exists && strategy == tcbdata.ConflictStrategyAsk {
			req, err := buildTGFileConflictPrompt(stor.Name(), dirPath, []tfile.TGFileMessage{file}, false, false, []string{conflictutil.FormatPath(stor.Name(), storagePath)}, trackMsgID)
			if err != nil {
				return err
			}
			edit(req)
			return dispatcher.EndGroups
		}
		if exists {
			edit(&tg.MessagesEditMessageRequest{
				ID: trackMsgID,
				Message: i18n.T(i18nk.BotMsgCommonInfoAllConflictFilesSkipped, map[string]any{
					"Skipped": file.Name(),
				}),
				ReplyMarkup: nil,
			})
			return dispatcher.EndGroups
		}
	}
	MarkFilePrepStage(ctx, diaglog.Queue)
	injectCtx := tgutil.ExtWithContext(ctx.Context, ctx)
	if strategy == tcbdata.ConflictStrategyOverwrite {
		injectCtx = storage.WithOverwrite(injectCtx)
	}
	taskid := xid.New().String()
	var progressOpts []tftask.ProgressOption
	if prep != nil {
		progressOpts = append(progressOpts, tftask.WithProgressSender(prep.taskProgressSender()))
	}
	progress := tftask.NewProgressTrack(trackMsgID, chatID, progressOpts...)
	task, err := tftask.NewTGFileTask(taskid, injectCtx, file, stor, storagePath, progress)
	if err != nil {
		logger.Errorf("create task failed: %s", err)
		fail(err, &tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonErrorTaskCreateFailed, map[string]any{
				"Error": err.Error(),
			}),
		})
		return dispatcher.EndGroups
	}
	if prep != nil {
		if !prep.take(false, "", "") {
			return dispatcher.EndGroups
		}
		admitted = true
		// The queued download must outlive the short preparation deadline.
		injectCtx = tgutil.ExtWithContext(prep.base.Context, prep.base)
		if strategy == tcbdata.ConflictStrategyOverwrite {
			injectCtx = storage.WithOverwrite(injectCtx)
		}
		task.Ctx = injectCtx
	}
	if err := core.AddTask(injectCtx, task); err != nil {
		if prep != nil {
			prep.trace.Record(diaglog.Queue, diaglog.Failed, diaglog.Classify(err))
		}
		logger.Errorf("add task failed: %s", err)
		edit(&tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonErrorTaskAddFailed, map[string]any{
				"Error": err.Error(),
			}),
		})
		return dispatcher.EndGroups
	}
	lease.Commit(taskid)
	if prep != nil {
		prep.trace.Record(diaglog.Queue, diaglog.Queued, "")
	}
	text, entities := msgelem.BuildTaskAddedEntities(ctx, file.Name(), core.GetLength(injectCtx))
	if prep != nil {
		progress.OnQueued(injectCtx, taskid, text, entities)
		return dispatcher.EndGroups
	}
	edit(&tg.MessagesEditMessageRequest{
		ID:       trackMsgID,
		Message:  text,
		Entities: entities,
	})

	return dispatcher.EndGroups
}

type BatchTaskOptions struct {
	ConflictStrategy string
	MergeBatch       bool
}

func CreateAndAddBatchTGFileTaskWithEdit(ctx *ext.Context, userID, chatID int64, stor storage.Storage, dirPath string, files []tfile.TGFileMessage, trackMsgID int, conflictStrategy ...string) error {
	return CreateAndAddBatchTGFileTaskWithOptions(ctx, userID, chatID, stor, dirPath, files, trackMsgID, BatchTaskOptions{
		ConflictStrategy: selectedConflictStrategy(conflictStrategy),
	})
}

func CreateAndAddBatchTGFileTaskWithOptions(ctx *ext.Context, userID, chatID int64, stor storage.Storage, dirPath string, files []tfile.TGFileMessage, trackMsgID int, opts BatchTaskOptions) error {
	logger := log.FromContext(ctx)
	strategy := opts.ConflictStrategy
	mergeBatch := opts.MergeBatch && len(files) > 1
	user, err := database.GetUserByChatID(ctx, userID)
	if err != nil {
		logger.Errorf("Failed to get user by chat ID: %s", err)
		ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonErrorGetUserWithErrFailed, map[string]any{
				"Error": err.Error(),
			}),
		})
		return dispatcher.EndGroups
	}
	strategy = conflictutil.ResolveStrategy(user, strategy)
	files = mediautil.ApplyAlbumCaptions(ctx, user, files)

	useRule := user.ApplyRule && user.Rules != nil

	applyRule := func(file tfile.TGFileMessage) (bool, string, ruleutil.MatchedDirPath) {
		if !useRule {
			return false, stor.Name(), ruleutil.MatchedDirPath(dirPath)
		}
		matched, storName, dirP := ruleutil.ApplyRule(ctx, user.Rules, ruleutil.NewInput(file, ruleutil.WithTreatAsAlbum(mergeBatch)))
		if !matched {
			return false, stor.Name(), ruleutil.MatchedDirPath(dirPath)
		}
		storname := storName.String()
		if !storName.Usable() {
			storname = stor.Name()
		}
		return true, storname, dirP
	}

	var leases []*tgdedup.Lease
	defer func() {
		for _, lease := range leases {
			lease.Abort()
		}
	}()
	type historyItem struct {
		st     storage.Storage
		target string
		file   tfile.TGFileMessage
	}
	var historyItems []historyItem
	checkConflict := func(st storage.Storage, target string, file tfile.TGFileMessage) (bool, error) {
		if strategy == tcbdata.ConflictStrategyAsk {
			return st.Exists(ctx, target)
		}
		lease, reason, err := tgdedup.Check(ctx, st, target, file, user.SkipDownloadHistory, user.HistoryAcrossDirs)
		if err == nil && reason == tgdedup.PreviouslySaved {
			historyItems = append(historyItems, historyItem{st, target, file})
		}
		if lease != nil {
			leases = append(leases, lease)
		}
		return reason != tgdedup.Allow, err
	}
	skipped := make([]string, 0)
	conflicts := make([]string, 0)
	elems := make([]batchtfile.TaskElement, 0, len(files))
	type albumFile struct {
		file    tfile.TGFileMessage
		storage storage.Storage
		dirPath string
	}
	albumFiles := make(map[int64][]albumFile, 0)
	for _, file := range files {
		ruleMatched, storName, matchedDirPath := applyRule(file)
		fileStor := stor
		if storName != stor.Name() && storName != "" {
			fileStor, err = storage.GetStorageByUserIDAndName(ctx, user.ChatID, storName)
			if err != nil {
				logger.Errorf("Failed to get storage by user ID and name: %s", err)
				ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
					ID: trackMsgID,
					Message: i18n.T(i18nk.BotMsgCommonErrorGetStorageFailed, map[string]any{
						"Error": err.Error(),
					}),
				})
				return dispatcher.EndGroups
			}
		}
		groupId, isGroup := file.Message().GetGroupedID()
		// Explicit album rules retain precedence, even when automatic
		// folder creation for otherwise unrouted forwards is disabled.
		useMergedDir := mergeBatch && (matchedDirPath.NeedNewForAlbum() ||
			(user.MergeCreateDir && (!ruleMatched || matchedDirPath == "")))
		useAlbumDir := matchedDirPath.NeedNewForAlbum() && isGroup && groupId != 0
		if !useMergedDir && !useAlbumDir {
			storPath := path.Join(matchedDirPath.Resolve(dirPath), file.Name())
			if strategy == tcbdata.ConflictStrategyAsk || strategy == tcbdata.ConflictStrategySkip {
				exists, err := checkConflict(fileStor, storPath, file)
				if err != nil {
					return fmt.Errorf("failed to check storage path %s: %w", storPath, err)
				}
				if exists && strategy == tcbdata.ConflictStrategyAsk {
					conflicts = append(conflicts, conflictutil.FormatPath(fileStor.Name(), storPath))
					continue
				}
				if exists {
					skipped = append(skipped, file.Name())
					continue
				}
			}
			elem, err := batchtfile.NewTaskElement(fileStor, storPath, file)
			if err != nil {
				logger.Errorf("Failed to create task element: %s", err)
				ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
					ID: trackMsgID,
					Message: i18n.T(i18nk.BotMsgCommonErrorTaskCreateFailed, map[string]any{
						"Error": err.Error(),
					}),
				})
				return dispatcher.EndGroups
			}
			elems = append(elems, *elem)
		} else {
			bucketKey := groupId
			if useMergedDir {
				bucketKey = 0
			}
			if _, ok := albumFiles[bucketKey]; !ok {
				albumFiles[bucketKey] = make([]albumFile, 0)
			}
			albumFiles[bucketKey] = append(albumFiles[bucketKey], albumFile{
				file:    file,
				storage: fileStor,
				dirPath: dirPath,
			})
		}
	}
	for _, afiles := range albumFiles {
		if len(afiles) == 1 {
			af := afiles[0]
			storPath := path.Join(af.dirPath, af.file.Name())
			if strategy == tcbdata.ConflictStrategyAsk || strategy == tcbdata.ConflictStrategySkip {
				exists, err := checkConflict(af.storage, storPath, af.file)
				if err != nil {
					return fmt.Errorf("failed to check storage path %s: %w", storPath, err)
				}
				if exists && strategy == tcbdata.ConflictStrategyAsk {
					conflicts = append(conflicts, conflictutil.FormatPath(af.storage.Name(), storPath))
					continue
				}
				if exists {
					skipped = append(skipped, af.file.Name())
					continue
				}
			}
			elem, err := batchtfile.NewTaskElement(af.storage, storPath, af.file)
			if err != nil {
				logger.Errorf("Failed to create task element for album file: %s", err)
				ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
					ID: trackMsgID,
					Message: i18n.T(i18nk.BotMsgCommonErrorTaskCreateFailed, map[string]any{
						"Error": err.Error(),
					}),
				})
				return dispatcher.EndGroups
			}
			elems = append(elems, *elem)
			continue
		}
		// 对于需要新建目录的文件, 将第一个文件的文件名(去除扩展名)作为目录名
		// 存储以第一个文件的存储为准
		albumDir := strings.TrimSuffix(path.Base(afiles[0].file.Name()), path.Ext(afiles[0].file.Name()))
		if albumDir == "" {
			albumDir = "album"
		}
		albumStor := afiles[0].storage
		for _, af := range afiles {
			afstorPath := path.Join(af.dirPath, albumDir, af.file.Name())
			if strategy == tcbdata.ConflictStrategyAsk || strategy == tcbdata.ConflictStrategySkip {
				exists, err := checkConflict(albumStor, afstorPath, af.file)
				if err != nil {
					return fmt.Errorf("failed to check storage path %s: %w", afstorPath, err)
				}
				if exists && strategy == tcbdata.ConflictStrategyAsk {
					conflicts = append(conflicts, conflictutil.FormatPath(albumStor.Name(), afstorPath))
					continue
				}
				if exists {
					skipped = append(skipped, af.file.Name())
					continue
				}
			}
			elem, err := batchtfile.NewTaskElement(albumStor, afstorPath, af.file)
			if err != nil {
				logger.Errorf("Failed to create task element for album file: %s", err)
				ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
					ID: trackMsgID,
					Message: i18n.T(i18nk.BotMsgCommonErrorTaskCreateFailed, map[string]any{
						"Error": err.Error(),
					}),
				})
				return dispatcher.EndGroups
			}
			elems = append(elems, *elem)
		}
	}

	if strategy == tcbdata.ConflictStrategyAsk && len(conflicts) > 0 {
		return promptTGFileConflictStrategy(ctx, chatID, stor.Name(), dirPath, files, true, mergeBatch, conflicts, trackMsgID)
	}

	for _, item := range historyItems {
		title, buttons := historyNotice(userID, chatID, item.st, item.target, item.file, user.HistoryAcrossDirs)
		reply := &tg.MessagesSendMessageRequest{Message: title}
		if buttons != nil {
			reply.ReplyMarkup = buttons
		}
		if _, err := ctx.SendMessage(chatID, reply); err != nil {
			logger.Warnf("Send history notice: %v", err)
		}
	}

	injectCtx := tgutil.ExtWithContext(ctx.Context, ctx)
	if strategy == tcbdata.ConflictStrategyOverwrite {
		injectCtx = storage.WithOverwrite(injectCtx)
	}
	if len(elems) == 0 {
		ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonInfoAllConflictFilesSkipped, map[string]any{
				"Skipped": strings.Join(skipped, "\n"),
			}),
			ReplyMarkup: nil,
		})
		return dispatcher.EndGroups
	}
	taskid := xid.New().String()
	task := batchtfile.NewBatchTGFileTask(taskid, injectCtx, elems, batchtfile.NewProgressTrackerWithSkipped(trackMsgID, chatID, skipped), true)
	if err := core.AddTask(injectCtx, task); err != nil {
		logger.Errorf("Failed to add batch task: %s", err)
		ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
			ID: trackMsgID,
			Message: i18n.T(i18nk.BotMsgCommonErrorTaskAddFailed, map[string]any{
				"Error": err.Error(),
			}),
		})
		return dispatcher.EndGroups
	}
	for _, lease := range leases {
		lease.Commit(taskid)
	}
	ctx.EditMessage(chatID, &tg.MessagesEditMessageRequest{
		ID:          trackMsgID,
		Message:     buildBatchAddedMessage(len(elems), skipped),
		ReplyMarkup: nil,
	})
	return dispatcher.EndGroups
}

func promptTGFileConflictStrategy(ctx *ext.Context, chatID int64, storageName, dirPath string, files []tfile.TGFileMessage, asBatch, mergeBatch bool, conflicts []string, trackMsgID int) error {
	req, err := buildTGFileConflictPrompt(storageName, dirPath, files, asBatch, mergeBatch, conflicts, trackMsgID)
	if err != nil {
		return err
	}
	ctx.EditMessage(chatID, req)
	return dispatcher.EndGroups
}

func buildTGFileConflictPrompt(storageName, dirPath string, files []tfile.TGFileMessage, asBatch, mergeBatch bool, conflicts []string, trackMsgID int) (*tg.MessagesEditMessageRequest, error) {
	markup, err := msgelem.BuildConflictStrategyMarkup(tcbdata.Add{
		TaskType:          tasktype.TaskTypeTgfiles,
		SelectedStorageID: config.C().GetStorageIDByName(storageName),
		SettedDir:         true,
		SelectedDirPath:   dirPath,
		Files:             files,
		AsBatch:           asBatch,
		MergeBatch:        mergeBatch,
	})
	if err != nil {
		return nil, err
	}
	return &tg.MessagesEditMessageRequest{
		ID:          trackMsgID,
		Message:     i18n.T(i18nk.BotMsgCommonPromptSelectConflictStrategy, map[string]any{"Files": conflictutil.FormatPaths(conflicts)}),
		ReplyMarkup: markup,
	}, nil
}

func selectedConflictStrategy(strategies []string) string {
	if len(strategies) == 0 {
		return ""
	}
	return strategies[0]
}

func buildBatchAddedMessage(count int, skipped []string) string {
	if len(skipped) == 0 {
		return i18n.T(i18nk.BotMsgCommonInfoBatchTasksAdded, map[string]any{
			"Count": count,
		})
	}
	return i18n.T(i18nk.BotMsgCommonInfoBatchTasksAddedWithSkipped, map[string]any{
		"Count":   count,
		"Skipped": strings.Join(skipped, "\n"),
	})
}
