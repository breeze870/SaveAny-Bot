package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/krau/SaveAny-Bot/common/diaglog"
	"github.com/krau/SaveAny-Bot/database"
)

func TestSystemLogsRequireWebSession(t *testing.T) {
	s := &server{}
	path := "/api/v1/system/logs"
	denied := httptest.NewRecorder()
	s.systemLogs(denied, httptest.NewRequest(http.MethodGet, path, nil))
	if denied.Code != http.StatusForbidden || denied.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(denied.Code, denied.Header())
	}
	trace := diaglog.Begin()
	trace.Record(diaglog.Probe, diaglog.TimedOut, diaglog.Timeout)
	given := httptest.NewRequest(http.MethodGet, path, nil)
	given = given.WithContext(context.WithValue(given.Context(), sessionCtxKey{}, &database.WebSession{}))
	ok := httptest.NewRecorder()
	s.systemLogs(ok, given)
	if ok.Code != http.StatusOK || !strings.Contains(ok.Body.String(), `"stage":"storage_check","event":"timeout","reason":"timeout"`) {
		t.Fatal(ok.Code, ok.Body.String())
	}
}
