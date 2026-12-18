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
