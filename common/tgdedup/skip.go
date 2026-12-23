// Package tgdedup adds opt-in Telegram duplicate checks before download.
package tgdedup

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gabriel-vasile/mimetype"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/database"
	storenum "github.com/krau/SaveAny-Bot/pkg/enums/storage"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/SaveAny-Bot/storage"
)

type reservation struct{ taskID, storageKey string }

var active = struct {
	sync.Mutex
	entries   map[string]*reservation
	nextSweep time.Time
}{entries: make(map[string]*reservation)}

func dirKey(target string) string {
	return path.Dir("/" + strings.TrimLeft(target, "/"))
}

func receiptKey(st storage.Storage, target string, f tfile.TGFile) string {
	id := tfile.Identity(f.Location())
	if id.Kind == "" || id.ID == 0 || st.Type() == storenum.Telegram || storage.ID(st) == 0 {
		return ""
	}
	return directoryReceiptKey(storage.ID(st), st.Name(), dirKey(target), id)
}

func directoryReceiptKey(storeID uint, name, dir string, id tfile.FileIdentity) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d:%q:%q:%q:%d",
		storeID, name, dir, id.Kind, id.ID)))
}

func storageReceiptKey(st storage.Storage, f tfile.TGFile) string {
	id := tfile.Identity(f.Location())
	storeID := storage.ID(st)
	if id.Kind == "" || id.ID == 0 || st.Type() == storenum.Telegram || storeID == 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "storage:%d:%q:%q:%d",
		storeID, st.Name(), id.Kind, id.ID)))
}

func activeKey(st storage.Storage, target string, f tfile.TGFile) string {
	if key := receiptKey(st, target, f); key != "" {
		return key
	}
	// An unsaved duplicate can still be recognized for Telegram destinations
	// (where existence after sending cannot be checked) and unregistered stores.
	id := tfile.Identity(f.Location())
	if id.Kind == "" || id.ID == 0 {
		return ""
	}
	return fmt.Sprintf("volatile:%d:%q:%q:%q:%d", storage.ID(st), st.Name(), dirKey(target), id.Kind, id.ID)
}

type Lease struct {
	key   string
	entry *reservation
}

type Reason uint8

const (
	Allow Reason = iota
	InProgress
	PreviouslySaved
	FileExists
)

// ReserveActive prevents duplicate work from the check until the task ends.
func ReserveActive(st storage.Storage, target string, f tfile.TGFile, acrossDirs bool) (*Lease, bool) {
	key := activeKey(st, target, f)
	var lease *Lease
	if key != "" {
		active.Lock()
		now := time.Now()
		if now.After(active.nextSweep) {
			for k, r := range active.entries {
				if r.taskID != "" && !core.HasTask(r.taskID) {
					delete(active.entries, k)
				}
			}
			active.nextSweep = now.Add(time.Minute)
		}
		if r := active.entries[key]; r != nil && (r.taskID == "" || core.HasTask(r.taskID)) {
			active.Unlock()
			return nil, true
		}
		storageKey := storageReceiptKey(st, f)
		if acrossDirs && storageKey != "" {
			for _, r := range active.entries {
				if r.storageKey == storageKey && (r.taskID == "" || core.HasTask(r.taskID)) {
					active.Unlock()
					return nil, true
				}
			}
		}
		entry := &reservation{storageKey: storageKey}
		active.entries[key] = entry
		lease = &Lease{key, entry}
		active.Unlock()
	}
	return lease, false
}

func Reserve(ctx context.Context, st storage.Storage, target string, f tfile.TGFile) (*Lease, bool, error) {
	lease, reason, err := Check(ctx, st, target, f, false, false)
	return lease, reason != Allow, err
}

func Check(ctx context.Context, st storage.Storage, target string, f tfile.TGFile, history, acrossDirs bool) (_ *Lease, reason Reason, err error) {
	lease, active := ReserveActive(st, target, f, history && acrossDirs)
	if active {
		return nil, InProgress, nil
	}
	defer func() {
		if reason != Allow || err != nil {
			lease.Abort()
		}
	}()
	if history {
		if saved, err := SavedPath(ctx, st, target, f); err != nil {
			return nil, Allow, err
		} else if saved != "" {
			return nil, PreviouslySaved, nil
		}
		if acrossDirs {
			storeID, name, id := storage.ID(st), st.Name(), tfile.Identity(f.Location())
			found, err := database.HasStorageReceipt(ctx, storageReceiptKey(st, f), func(dir string) string {
				return directoryReceiptKey(storeID, name, dir, id)
			})
			if err != nil {
				return nil, Allow, err
			}
			if found {
				return nil, PreviouslySaved, nil
			}
		}
	}
	if exists, err := ExistingPath(ctx, st, target, f); err != nil {
		return nil, Allow, err
	} else if exists != "" {
		return nil, FileExists, nil
	}
	return lease, Allow, nil
}

func SavedPath(ctx context.Context, st storage.Storage, target string, f tfile.TGFile) (string, error) {
	if key := receiptKey(st, target, f); key != "" {
		return database.GetMediaReceipt(ctx, key)
	}
	return "", nil
}

// ExistingPath finds the actual conflict without treating history as a conflict.
func ExistingPath(ctx context.Context, st storage.Storage, target string, f tfile.TGFile) (string, error) {
	if exists, err := st.Exists(ctx, target); err != nil {
		return "", err
	} else if exists {
		return target, nil
	}
	saved, err := SavedPath(ctx, st, target, f)
	if err != nil {
		return "", err
	}
	if saved != "" && saved != target {
		if exists, err := st.Exists(ctx, saved); err != nil {
			return "", err
		} else if exists {
			return saved, nil
		}
	}
	if st.Type() != storenum.Telegram {
		if alt := legacyExtensionPath(target, f); alt != "" {
			if exists, err := st.Exists(ctx, alt); err != nil {
				return "", err
			} else if exists {
				return alt, nil
			}
		}
	}
	return "", nil
}

func legacyExtensionPath(target string, f tfile.TGFile) string {
	msg, ok := f.(tfile.TGFileMessage)
	id := tfile.Identity(f.Location()).ID
	if !ok || msg.Message() == nil || id == 0 || path.Ext(target) != "" {
		return ""
	}
	base, prefix := path.Base(target), strconv.FormatInt(id, 10)
	if base != prefix && !strings.HasPrefix(base, prefix+"_") {
		return ""
	}
	m, ok := msg.Message().Media.(*tg.MessageMediaDocument)
	if !ok || m == nil || m.Document == nil {
		return ""
	}
	doc, ok := m.Document.AsNotEmpty()
	if !ok {
		return ""
	}
	mt := mimetype.Lookup(doc.MimeType)
	if mt == nil || mt.Extension() == "" {
		return ""
	}
	return target + mt.Extension()
}

func (l *Lease) Abort() {
	if l == nil {
		return
	}
	active.Lock()
	defer active.Unlock()
	if active.entries[l.key] == l.entry && l.entry.taskID == "" {
		delete(active.entries, l.key)
	}
}

func (l *Lease) Commit(taskID string) {
	if l == nil {
		return
	}
	active.Lock()
	defer active.Unlock()
	if active.entries[l.key] == l.entry {
		l.entry.taskID = taskID
	}
}

// Published records the confirmed path (including an inferred extension or
// storage-assigned rename). Failure to write the index isn't a storage failure.
func Published(ctx context.Context, st storage.Storage, saved string, f tfile.TGFile) {
	if saved == "" {
		return
	}
	key := receiptKey(st, saved, f)
	if key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := database.SaveMediaReceipt(ctx, key, storageReceiptKey(st, f), saved); err != nil {
		log.FromContext(ctx).Warnf("Failed to index saved Telegram media: %v", err)
	}
}
