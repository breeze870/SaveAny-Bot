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
