package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/krau/SaveAny-Bot/database"
	"gorm.io/gorm"
)

type downloadRecord struct {
	TaskID      string    `json:"task_id"`
	Title       string    `json:"title"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	StorageName string    `json:"storage_name"`
	Path        string    `json:"path"`
	CreatedAt   time.Time `json:"created_at"`
}

type downloadRecordItem struct {
	Index           int    `json:"index"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	SourceChatID    string `json:"source_chat_id,omitempty"`
	SourceMessageID int    `json:"source_message_id,omitempty"`
}

func downloadRecordsAuthorized(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if sessionFromContext(r.Context()) == nil {
		WriteError(w, http.StatusForbidden, "web_session_required", "administrator web session required")
		return false
	}
	return true
}

func downloadRecordsPage(w http.ResponseWriter, r *http.Request) (limit, offset int, ok bool) {
	q := r.URL.Query()
	limit = 50
	for _, param := range []struct {
		name     string
		value    *int
		min, max int
	}{{"limit", &limit, 1, 100}, {"offset", &offset, 0, 1<<31 - 1}} {
		if raw := q.Get(param.name); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < param.min || value > param.max {
				WriteError(w, http.StatusBadRequest, "invalid_request", "invalid "+param.name)
				return 0, 0, false
			}
			*param.value = value
		}
	}
	return limit, offset, true
}

func downloadRecordFromTask(record database.TaskRecord) downloadRecord {
	return downloadRecord{
		TaskID: record.TaskID, Title: record.Title, Type: record.Type, Status: record.Status,
		StorageName: record.StorageName, Path: record.Path, CreatedAt: record.CreatedAt,
	}
}

func (s *server) listDownloadTaskRecords(w http.ResponseWriter, r *http.Request) {
	if !downloadRecordsAuthorized(w, r) {
		return
	}
	limit, offset, ok := downloadRecordsPage(w, r)
	if !ok {
		return
	}
	rows, total, err := database.ListTaskRecords(r.Context(), database.TaskFilter{Limit: limit, Offset: offset})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "could not read task records")
		return
	}
	tasks := make([]downloadRecord, 0, len(rows))
	for _, row := range rows {
		tasks = append(tasks, downloadRecordFromTask(row))
	}
	WriteJSON(w, http.StatusOK, struct {
		Tasks []downloadRecord `json:"tasks"`
		Total int64            `json:"total"`
	}{tasks, total})
}

func (s *server) getDownloadTaskRecord(w http.ResponseWriter, r *http.Request) {
	if !downloadRecordsAuthorized(w, r) {
		return
	}
	ctx := r.Context()
	record, err := database.GetTaskRecord(ctx, r.PathValue("id"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		WriteError(w, http.StatusNotFound, "task_not_found", "task not found")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "could not read task record")
		return
	}
	replaced, err := database.IsTaskReplaced(ctx, record.TaskID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "could not read task record")
		return
	}
	if replaced {
		WriteError(w, http.StatusNotFound, "task_not_found", "task not found")
		return
	}
	rows, err := database.ListTaskItems(ctx, record.TaskID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "could not read task items")
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		downloadRecord
		Items []downloadRecordItem `json:"items"`
	}{downloadRecordFromTask(*record), readDownloadRecordItems(record, rows)})
}

func readDownloadRecordItems(record *database.TaskRecord, rows []database.TaskItemRecord) []downloadRecordItem {
	out := make([]downloadRecordItem, 0, len(rows))
	item := func(index int, name, status string, chatID int64, messageID int) downloadRecordItem {
		row := downloadRecordItem{Index: index, Name: name, Status: status}
		if chatID != 0 && messageID > 0 {
			row.SourceChatID = strconv.FormatInt(chatID, 10)
			row.SourceMessageID = messageID
		}
		return row
	}
	for _, row := range rows {
		out = append(out, item(row.Index, row.Name, row.Status, row.SourceChatID, row.SourceMsgID))
	}
	if len(out) != 0 {
		return out
	}
	// A queued or running Telegram task may not have written file results yet.
	// Its saved task spec still holds the original message refs. Do not fetch
	// Telegram or infer a per-file transfer state just to display the record.
	if spec, ok := telegramFileSpec(record); ok {
		for i, saved := range spec.Items {
			out = append(out, item(i+1, saved.Name, "unknown", saved.ChatID, saved.MessageID))
		}
	}
	return out
}

func (s *server) listDownloadHistory(w http.ResponseWriter, r *http.Request) {
	if !downloadRecordsAuthorized(w, r) {
		return
	}
	limit, offset, ok := downloadRecordsPage(w, r)
	if !ok {
		return
	}
	rows, total, err := database.ListMediaReceipts(r.Context(), limit, offset)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "could not read download history")
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		Receipts []database.MediaReceiptRecord `json:"receipts"`
		Total    int64                         `json:"total"`
	}{rows, total})
}
