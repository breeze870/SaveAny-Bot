package api

import (
	"net/http"

	"github.com/krau/SaveAny-Bot/common/diaglog"
)

func (s *server) systemLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if sessionFromContext(r.Context()) == nil {
		WriteError(w, http.StatusForbidden, "web_session_required", "administrator web session required")
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		Entries  []diaglog.Entry `json:"entries"`
		Capacity int             `json:"capacity"`
	}{diaglog.Recent(), diaglog.Capacity})
}
