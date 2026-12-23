package tgdedup

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/config"
	cfg "github.com/krau/SaveAny-Bot/config/storage"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/tfile"
	"github.com/krau/SaveAny-Bot/storage/local"
)

func TestHistoryScopeAndLegacyReceipts(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database.Init(ctx, dbPath)
	defer database.Close()
	old := config.C()
	defer config.Set(old)
	configured := old
	configured.Storages = nil
	store := func(id uint, name string) *local.Local {
		t.Helper()
		c := &cfg.LocalStorageConfig{BaseConfig: cfg.BaseConfig{ID: id, Name: name}, BasePath: t.TempDir()}
		configured.Storages = append(configured.Storages, c)
		s := new(local.Local)
		if err := s.Init(ctx, c); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := store(1, "nas"), store(2, "other")
	config.Set(configured)
	doc := tfile.NewTGFile(&tg.InputDocumentFileLocation{ID: 799}, nil, 2, "changed.mp4")
	photo := tfile.NewTGFile(&tg.InputPhotoFileLocation{ID: 799}, nil, 2, "photo.jpg")
	check := func(st *local.Local, dir string, f tfile.TGFile, history, across bool, want Reason) {
		t.Helper()
		l, got, err := Check(ctx, st, dir+"/"+f.Name(), f, history, across)
		defer l.Abort()
		if err != nil || got != want {
			t.Fatalf("%s/%s history=%v across=%v: got %v %v, want %v", st.Name(), dir, history, across, got, err, want)
		}
	}
	l, busy := ReserveActive(a, "one/original.mp4", doc, false)
	if busy {
		t.Fatal("unexpected reservation")
	}
	defer l.Abort()
	check(a, "two", doc, true, true, InProgress)
	check(a, "two", doc, true, false, Allow)
	check(a, "two", doc, false, true, Allow)
	check(b, "one", doc, true, true, Allow)
	l.Abort()

	// Same wire format as custom.1, no fileid in the stored filename.
	legacy := fmt.Sprintf("%x", sha256.Sum256([]byte(`1:"nas":"/one":"document":799`)))
	if err := database.SetMediaReceipt(ctx, legacy, "one/original.mp4"); err != nil {
		t.Fatal(err)
	}
	check(a, "two", doc, true, false, Allow)
	check(a, "two", doc, false, true, Allow)
	check(a, "one", doc, true, false, PreviouslySaved)
	check(a, "two", photo, true, true, Allow)
	check(b, "two", doc, true, true, Allow)
	check(a, "two", doc, true, true, PreviouslySaved)
	check(a, "two", doc, true, false, Allow)
	Published(ctx, a, "three/random.jpg", photo)
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	database.Init(ctx, dbPath)
	check(a, "two", doc, true, true, PreviouslySaved)
	check(a, "two", photo, true, true, PreviouslySaved)
	check(a, "two", photo, true, false, Allow)
	check(a, "three", photo, true, false, PreviouslySaved)
	check(b, "two", photo, true, true, Allow)
	if _, count, err := database.ListMediaReceipts(ctx, 10, 0); err != nil || count != 2 {
		t.Fatalf("unexpected history rows: %d %v", count, err)
	}
}
