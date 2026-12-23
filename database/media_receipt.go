package database

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Private-build receipt. Keeping this optional table outside upstream's schema
// version allows the stock image to open the same database after rollback.
type mediaReceipt struct {
	StorageKey string `gorm:"index"`
	Key        string `gorm:"primaryKey"`
	Path       string `gorm:"not null"`
}

func GetMediaReceipt(ctx context.Context, key string) (string, error) {
	var receipt mediaReceipt
	err := db.WithContext(ctx).Take(&receipt, "key = ?", key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return receipt.Path, err
}

func SetMediaReceipt(ctx context.Context, key, path string) error {
	defer resetLegacyReceipts()
	return SaveMediaReceipt(ctx, key, "", path)
}

// SaveMediaReceipt keeps the original per-directory primary key. The second
// index is lookup-only, so the history view still has one row per saved path.
func SaveMediaReceipt(ctx context.Context, key, storageKey, path string) error {
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"path", "storage_key"}),
	}).Create(&mediaReceipt{Key: key, StorageKey: storageKey, Path: path}).Error
}

// Older builds recorded only a directory-scoped key and path. Cache their
// distinct directories and keys on first use, never infer identity from a
// filename. New saves are indexed directly and do not grow this snapshot.
var legacyReceipts struct {
	sync.Mutex
	dirs map[string]struct{}
	keys map[string]struct{}
}

func resetLegacyReceipts() {
	legacyReceipts.Lock()
	defer legacyReceipts.Unlock()
	legacyReceipts.dirs, legacyReceipts.keys = nil, nil
}

func legacyIndex(ctx context.Context) (map[string]struct{}, map[string]struct{}, error) {
	legacyReceipts.Lock()
	defer legacyReceipts.Unlock()
	if legacyReceipts.keys == nil {
		rows, err := db.WithContext(ctx).Model(&mediaReceipt{}).Select("key", "path").
			Where("storage_key IS NULL OR storage_key = ''").Rows()
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		dirs, keys := make(map[string]struct{}), make(map[string]struct{})
		for rows.Next() {
			var key, saved string
			if err := rows.Scan(&key, &saved); err != nil {
				return nil, nil, err
			}
			if saved != "" {
				dirs[path.Dir("/"+strings.TrimLeft(saved, "/"))] = struct{}{}
				keys[key] = struct{}{}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		legacyReceipts.dirs, legacyReceipts.keys = dirs, keys
	}
	return legacyReceipts.dirs, legacyReceipts.keys, nil
}

func HasStorageReceipt(ctx context.Context, storageKey string, keyForDir func(string) string) (bool, error) {
	if storageKey == "" {
		return false, nil
	}
	var found bool
	if err := db.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM media_receipts WHERE storage_key = ?)", storageKey).Scan(&found).Error; err != nil || found {
		return found, err
	}
	dirs, keys, err := legacyIndex(ctx)
	if err != nil {
		return false, err
	}
	for dir := range dirs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		key := keyForDir(dir)
		if _, ok := keys[key]; ok {
			// Promote only a verified old receipt. Preserve its key and path.
			err := db.WithContext(ctx).Model(&mediaReceipt{}).Where("key = ?", key).Update("storage_key", storageKey).Error
			return true, err
		}
	}
	return false, nil
}

// MediaReceiptRecord is the read-only history view. Legacy receipts have no
// timestamps or source fields; keep those out of the API rather than inferring them.
type MediaReceiptRecord struct {
	Key  string `json:"key"`
	Path string `json:"path"`
}

func ListMediaReceipts(ctx context.Context, limit, offset int) ([]MediaReceiptRecord, int64, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	var total int64
	rows := make([]MediaReceiptRecord, 0, limit)
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&mediaReceipt{}).Count(&total).Error; err != nil {
			return err
		}
		return tx.Model(&mediaReceipt{}).Order("key ASC").Limit(limit).Offset(offset).Find(&rows).Error
	})
	return rows, total, err
}
