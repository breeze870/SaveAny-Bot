package database

import (
	"context"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"gorm.io/gorm"
)

// ClearCompletedDownloads removes completed download records and their details.
// The snapshot excludes uploads, transfers and any unfinished/failed batch.
// Receipts are independent: this function never accesses them or the filesystem.
func ClearCompletedDownloads(ctx context.Context) ([]string, int64, error) {
	const chunkSize = 300
	downloadTypes := []tasktype.TaskType{
		tasktype.TaskTypeTgfiles, tasktype.TaskTypeTphpics, tasktype.TaskTypeParseditem,
		tasktype.TaskTypeDirectlinks, tasktype.TaskTypeAria2, tasktype.TaskTypeYtdlp,
	}
	var ids []string
	var deleted int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&TaskRecord{}).
			Where("status = ? AND type IN ?", taskstatus.Completed.String(), downloadTypes).
			Pluck("task_id", &ids).Error; err != nil {
			return err
		}
		for first := 0; first < len(ids); first += chunkSize {
			group := ids[first:min(first+chunkSize, len(ids))]
			if err := tx.Unscoped().Where("task_id IN ?", group).Delete(&TaskItemMetadata{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("task_id IN ?", group).Delete(&TaskItemRecord{}).Error; err != nil {
				return err
			}
			result := tx.Unscoped().Where("task_id IN ? AND status = ?", group, taskstatus.Completed.String()).Delete(&TaskRecord{})
			if result.Error != nil {
				return result.Error
			}
			deleted += result.RowsAffected
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return ids, deleted, nil
}
