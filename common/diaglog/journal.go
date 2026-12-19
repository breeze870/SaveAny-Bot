// Package diaglog records bounded, structured application diagnostics.
// Unlike stdout, entries never include filenames, URLs, credentials or raw errors.
package diaglog

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/rs/xid"
)

type Stage string

const (
	Notify Stage = "telegram_status"
	Media  Stage = "file_info"
	Choose Stage = "storage_menu"
	Route  Stage = "storage_route"
	Probe  Stage = "storage_check"
	Queue  Stage = "queue"
)

type Event string

const (
	Running   Event = "running"
	Completed Event = "completed"
	Queued    Event = "queued"
	Canceled  Event = "canceled"
	TimedOut  Event = "timeout"
	Failed    Event = "failed"
	Warning   Event = "warning"
)

type Reason string

const (
	Timeout    Reason = "timeout"
	Permission Reason = "permission"
	Connection Reason = "connection"
	NotFound   Reason = "not_found"
	Other      Reason = "other"
	EditFailed Reason = "edit_failed"
)

type Entry struct {
	Time      time.Time `json:"time"`
	ID        string    `json:"id"`
	Stage     Stage     `json:"stage"`
	Event     Event     `json:"event"`
	Reason    Reason    `json:"reason,omitempty"`
	ElapsedMS int64     `json:"elapsed_ms"`
}

const Capacity = 256
const MaxAge = 24 * time.Hour

type journal struct {
	mu        sync.Mutex
	rows      [Capacity]Entry
	at, count int
}

var recent journal

type Trace struct {
	id    string
	start time.Time
}

func Begin() Trace { return Trace{xid.New().String(), time.Now()} }
func (t Trace) Record(stage Stage, event Event, reason Reason) {
	if t.id == "" {
		return
	}
	now := time.Now()
	recent.add(Entry{Time: now.UTC(), ID: t.id, Stage: stage, Event: event, Reason: reason, ElapsedMS: now.Sub(t.start).Milliseconds()})
}
func (j *journal) add(e Entry) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.rows[j.at] = e
	j.at = (j.at + 1) % Capacity
	j.count = min(j.count+1, Capacity)
}
func (j *journal) snapshot(now time.Time) []Entry {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Entry, 0, j.count)
	for i := 0; i < j.count; i++ {
		e := j.rows[(j.at+Capacity-1-i)%Capacity]
		if now.Sub(e.Time) <= MaxAge {
			out = append(out, e)
		}
	}
	return out
}
func Recent() []Entry { return recent.snapshot(time.Now()) }

// Classify deliberately never copies the underlying error text to the journal.
func Classify(err error) Reason {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return Timeout
	}
	if errors.Is(err, fs.ErrPermission) {
		return Permission
	}
	if errors.Is(err, fs.ErrNotExist) {
		return NotFound
	}
	var ne net.Error
	if errors.As(err, &ne) {
		if ne.Timeout() {
			return Timeout
		}
		return Connection
	}
	root := err
	for errors.Unwrap(root) != nil {
		root = errors.Unwrap(root)
	}
	t := strings.ToLower(strings.TrimSpace(root.Error()))
	switch {
	case strings.HasPrefix(t, "propfind: 401"), strings.HasPrefix(t, "propfind: 403"), t == "permission denied", t == "access denied":
		return Permission
	case strings.HasPrefix(t, "propfind: 404"):
		return NotFound
	}
	return Other
}
