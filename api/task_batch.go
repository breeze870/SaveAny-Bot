package api

import (
	"encoding/json"

	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/core/tasks/batchtfile"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/SaveAny-Bot/pkg/taskspec"
)

func telegramFileSpec(record *database.TaskRecord) (taskspec.TGFile, bool) {
	var spec taskspec.TGFile
	if record.Type != tasktype.TaskTypeTgfiles.String() || record.Params == "" ||
		json.Unmarshal([]byte(record.Params), &spec) != nil || len(spec.Items) == 0 {
		return taskspec.TGFile{}, false
	}
	return spec, true
}

// telegramBatchItems is only used by the requested task detail. Completed rows
// already persisted by the worker take precedence. A recovered task that is
// not in memory yet still has its filenames/destinations in the saved spec.
func telegramBatchItems(record *database.TaskRecord, persisted []TaskItemResponse) []TaskItemResponse {
	spec, ok := telegramFileSpec(record)
	if !ok || len(spec.Items) < 2 {
		return nil
	}
	var live []batchtfile.TaskItemProgress
	current := make(map[string]batchtfile.TaskItemProgress)
	status := TaskStatus(record.Status)
	if !status.IsTerminal() {
		if exec, ok := core.LookupActiveTask(record.TaskID); ok {
			if batch, ok := exec.(*batchtfile.Task); ok {
				live = batch.Items()
				for _, item := range live {
					current[item.ID] = item
				}
			}
		}
	}
	completed := make(map[string]bool, len(spec.Done))
	for _, id := range spec.Done {
		completed[id] = true
	}
	stored := make(map[batchItemKey][]TaskItemResponse, len(persisted))
	for _, row := range persisted {
		key := taskItemKey(row)
		stored[key] = append(stored[key], row)
	}
	out := make([]TaskItemResponse, 0, len(spec.Items))
	remaining := 0
	for i, saved := range spec.Items {
		row := TaskItemResponse{
			Index: i + 1, Name: saved.Name, Path: saved.Path,
			StorageID: saved.StorageID, StorageName: saved.Storage,
			SourceChatID: saved.ChatID, SourceMessageID: saved.MessageID,
			Status: "unknown",
		}
		item, found := current[saved.ID]
		done := saved.ID != "" && completed[saved.ID]
		if !done {
			if saved.ID == "" && remaining < len(live) {
				// Older specs can omit item IDs; the rebuild preserves the order
				// of the still-unfinished elements.
				item, found = live[remaining], true
			}
			remaining++
		}
		switch {
		case found:
			row.Status = batchItemPhase(item.Phase)
			row.Name, row.Size, row.Error = item.Name, item.Size, item.Error
			row.DownloadedBytes, row.UploadedBytes = item.Downloaded, item.Uploaded
		case status == TaskStatusQueued:
			row.Status = "queued"
		}
		if done {
			row.Status = string(core.ItemStatusCompleted)
		}
		key := taskItemKey(row)
		if candidates := stored[key]; len(candidates) > 0 {
			row = candidates[0]
			row.Index = i + 1
			stored[key] = candidates[1:]
		}
		row.VideoPreview = row.SourceChatID != 0 && row.SourceMessageID > 0 && isVideoFilename(row.Name)
		out = append(out, row)
	}
	return out
}

type batchItemKey struct {
	chatID    int64
	messageID int
	storageID uint
	storage   string
	path      string
}

func taskItemKey(row TaskItemResponse) batchItemKey {
	key := batchItemKey{chatID: row.SourceChatID, messageID: row.SourceMessageID, storageID: row.StorageID, path: row.Path}
	if row.StorageID == 0 {
		key.storage = row.StorageName
	}
	return key
}

func batchItemPhase(phase batchtfile.ItemPhase) string {
	switch phase {
	case batchtfile.ItemPhaseWaiting:
		return "queued"
	case batchtfile.ItemPhaseDownloading:
		return "downloading"
	case batchtfile.ItemPhaseTransferring:
		return "transferring"
	case batchtfile.ItemPhaseDownloaded:
		return "downloaded"
	case batchtfile.ItemPhaseUploading:
		return "uploading"
	case batchtfile.ItemPhaseRetrying:
		return "retrying"
	case batchtfile.ItemPhaseConfirming:
		return "confirming"
	case batchtfile.ItemPhaseCompleted:
		return string(core.ItemStatusCompleted)
	case batchtfile.ItemPhaseFailed:
		return string(core.ItemStatusFailed)
	case batchtfile.ItemPhaseStopped:
		return string(core.ItemStatusCancelled)
	default:
		return "unknown"
	}
}
