package database

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Private-build receipt. Keeping this optional table outside upstream's schema
// version allows the stock image to open the same database after rollback.
type mediaReceipt struct {
	Key  string `gorm:"primaryKey"`
	Path string `gorm:"not null"`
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
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"path"}),
	}).Create(&mediaReceipt{Key: key, Path: path}).Error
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
