package database

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/taskspec"
)

var ErrTaskAlreadyReplaced = errors.New("this task has already been retried")
var ErrRetrySourceChanged = errors.New("the original task changed before retry")

// taskReplacement persists a list-only tombstone. It deliberately has no
// foreign key/cascade to the new task: clearing a completed retry must not
// resurrect the original failure. Older binaries ignore this optional table.
type taskReplacement struct {
	TaskID            string `gorm:"primaryKey;size:64"`
	ReplacementTaskID string `gorm:"uniqueIndex;size:64;not null"`
}

func IsTaskReplaced(ctx context.Context, taskID string) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Model(&taskReplacement{}).Where("task_id = ?", taskID).Count(&count).Error
	return count != 0, err
}

// CreateTaskReplacement atomically writes the new durable task and hides the
// original from list queries. An insert conflict prevents two concurrent retry
// requests from scheduling duplicates. No original result is deleted here.
func CreateTaskReplacement(ctx context.Context, oldID, oldStatus string, record *TaskRecord) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Exec(`
INSERT INTO task_replacements (task_id, replacement_task_id)
SELECT task_id, ? FROM task_records
WHERE task_id = ? AND status = ?
ON CONFLICT(task_id) DO NOTHING`, record.TaskID, oldID, oldStatus)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var count int64
			if err := tx.Model(&taskReplacement{}).Where("task_id = ?", oldID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrTaskAlreadyReplaced
			}
			return ErrRetrySourceChanged
		}
		return tx.Create(record).Error
	})
}

// PruneReplacedFailure is called only after a retry has been admitted. It
// deletes fully failed task bookkeeping, not downloaded files, dedup receipts,
// or any record with a documented successful item. The retry link stays even
// if cleanup fails or the replacement is later cleared.
func PruneReplacedFailure(ctx context.Context, oldID, newID string) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var original TaskRecord
		err := tx.Where("task_id = ? AND status = ?", oldID, taskstatus.Failed.String()).
			Where("EXISTS (SELECT 1 FROM task_replacements WHERE task_id = ? AND replacement_task_id = ?)", oldID, newID).
			Where("NOT EXISTS (SELECT 1 FROM task_items WHERE task_id = ? AND status = ?)", oldID, taskstatus.Completed.String()).
			First(&original).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if original.Params != "" {
			var spec taskspec.TGFile
			// A resumed task can have succeeded earlier without a final
			// TaskItemRecord from that attempt. Do not prune that record.
			if json.Unmarshal([]byte(original.Params), &spec) != nil || len(spec.Done) > 0 {
				return nil
			}
		}
		return deleteTaskRecord(tx, oldID)
	})
}
