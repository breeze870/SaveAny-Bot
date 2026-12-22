package database

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCustomV11MigrationPreservesExistingState(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old := filepath.Join(dir, "previous.db")
	Init(ctx, old)
	user := &User{ChatID: 910123, SkipDownloadHistory: true, Silent: true, FilenameTemplate: "{{.fileid}}_{{.origname}}", ConflictStrategy: "skip"}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(ctx, "test-setting", "preserved"); err != nil {
		t.Fatal(err)
	}
	if err := SetMediaReceipt(ctx, "prior-media", "folder/prior.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&TaskRecord{TaskID: "old-task", Type: "tgfiles", Source: "test", Status: "failed"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&TaskItemRecord{TaskID: "old-task", Index: 1, Name: "prior.mp4", Status: "completed"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&taskReplacement{TaskID: "old-task", ReplacementTaskID: "new-task"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&TaskRecord{TaskID: "new-task", Type: "tgfiles", Source: "test", Status: "queued"}).Error; err != nil {
		t.Fatal(err)
	}
	// Reconstruct a schema-1 custom database; migrate only an independent copy.
	if err := db.Exec("ALTER TABLE users DROP COLUMN merge_forward").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM schema_migrations WHERE version = 2").Error; err != nil {
		t.Fatal(err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "upgrade.db")
	if err := os.WriteFile(copyPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	Init(ctx, copyPath)
	defer Close()
	var version int
	if err := db.Raw("SELECT MAX(version) FROM schema_migrations").Scan(&version).Error; err != nil || version != 2 {
		t.Fatalf("schema %d: %v", version, err)
	}
	u, err := GetUserByChatID(ctx, user.ChatID)
	if err != nil || !u.SkipDownloadHistory || !u.Silent || u.MergeForward || u.FilenameTemplate != user.FilenameTemplate || u.ConflictStrategy != "skip" {
		t.Fatalf("settings not preserved: %+v %v", u, err)
	}
	if p, err := GetMediaReceipt(ctx, "prior-media"); err != nil || p != "folder/prior.mp4" {
		t.Fatalf("receipt %s %v", p, err)
	}
	if s, ok, err := GetSetting(ctx, "test-setting"); err != nil || !ok || s != "preserved" {
		t.Fatalf("setting %s %t %v", s, ok, err)
	}
	if replaced, err := IsTaskReplaced(ctx, "old-task"); err != nil || !replaced {
		t.Fatalf("retry marker %t %v", replaced, err)
	}
	if r, err := GetTaskRecord(ctx, "new-task"); err != nil || r.Status != "queued" {
		t.Fatalf("queued task %v %v", r, err)
	}
	var count int64
	if err := db.Model(&TaskItemRecord{}).Where("task_id = ? AND status = ?", "old-task", "completed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("old item %d %v", count, err)
	}
	if err := db.Model(&User{}).Where("id = ?", u.ID).Update("merge_forward", true).Error; err != nil {
		t.Fatal(err)
	}
	u, err = GetUserByChatID(ctx, user.ChatID)
	if err != nil || !u.MergeForward || !u.SkipDownloadHistory {
		t.Fatalf("switches not independent: %+v %v", u, err)
	}
	after, err := os.ReadFile(old)
	if err != nil || string(after) != string(original) {
		t.Fatal("original database changed")
	}
}
