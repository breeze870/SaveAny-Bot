package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestHistoryUpgradeKeepsExistingReceiptAndDefaultsOff(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	Init(ctx, path)
	if err := db.Create(&User{ChatID: 123456}).Error; err != nil {
		t.Fatal(err)
	}
	if err := SetMediaReceipt(ctx, "previous", "saved/file.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE users DROP COLUMN skip_download_history").Error; err != nil {
		t.Fatal(err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	Init(ctx, path)
	t.Cleanup(func() {
		if err := Close(); err != nil {
			t.Error(err)
		}
	})
	user, err := GetUserByChatID(ctx, 123456)
	if err != nil || user.SkipDownloadHistory {
		t.Fatalf("existing user was changed: %v", err)
	}
	saved, err := GetMediaReceipt(ctx, "previous")
	if err != nil || saved != "saved/file.mp4" {
		t.Fatalf("existing receipt: %q %v", saved, err)
	}
	if err := SetSkipDownloadHistory(ctx, user.ID, true); err != nil {
		t.Fatal(err)
	}
	user, err = GetUserByChatID(ctx, 123456)
	if err != nil || !user.SkipDownloadHistory {
		t.Fatalf("updated switch: %v", err)
	}
}

func TestCustomOneDownloadSettingsMigration(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "custom1.db")
	Init(ctx, file)
	defer Close()
	if err := db.Create(&User{ChatID: 101, MergeForward: true, SkipDownloadHistory: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&User{ChatID: 102}).Error; err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"ALTER TABLE users DROP COLUMN merge_create_dir",
		"ALTER TABLE users DROP COLUMN history_across_dirs",
		"DROP INDEX idx_media_receipts_storage_key",
		"ALTER TABLE media_receipts DROP COLUMN storage_key",
		"INSERT INTO media_receipts(key,path) VALUES('old','old/file')",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	restart := func() {
		t.Helper()
		if err := Close(); err != nil {
			t.Fatal(err)
		}
		Init(ctx, file)
	}
	restart()
	u, err := GetUserByChatID(ctx, 101)
	if err != nil || !u.MergeForward || !u.MergeCreateDir || u.HistoryAcrossDirs || !u.SkipDownloadHistory {
		t.Fatalf("merge user: %+v %v", u, err)
	}
	other, err := GetUserByChatID(ctx, 102)
	if err != nil || other.MergeCreateDir || other.HistoryAcrossDirs {
		t.Fatalf("other user: %+v %v", other, err)
	}
	if found, err := HasStorageReceipt(ctx, "new", func(dir string) string {
		if dir == "/old" {
			return "old"
		}
		return ""
	}); err != nil || !found {
		t.Fatalf("legacy migration: %v %v", found, err)
	}
	u.MergeCreateDir, u.HistoryAcrossDirs = false, true
	if err := UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	restart()
	u, err = GetUserByChatID(ctx, 101)
	if err != nil || !u.MergeForward || u.MergeCreateDir || !u.HistoryAcrossDirs {
		t.Fatalf("lost preferences: %+v %v", u, err)
	}
	if saved, err := GetMediaReceipt(ctx, "old"); err != nil || saved != "old/file" {
		t.Fatalf("old path lost: %s %v", saved, err)
	}
}
