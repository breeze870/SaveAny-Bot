package api

import (
	"net/http"

	"github.com/krau/SaveAny-Bot/database"
)

func (s *server) clearCompletedDownloads(w http.ResponseWriter, r *http.Request) {
	if sessionFromContext(r.Context()) == nil {
		WriteError(w, http.StatusForbidden, "web_session_required", "administrator web session required")
		return
	}
	ids, deleted, err := database.ClearCompletedDownloads(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "task_clear_failed", "could not clear completed download records")
		return
	}
	for _, id := range ids {
		DeleteTask(id)
	}
	WriteJSON(w, http.StatusOK, struct {
		Deleted int64 `json:"deleted"`
	}{deleted})
}
