package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/krau/SaveAny-Bot/config"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/SaveAny-Bot/pkg/queue"
	"github.com/krau/SaveAny-Bot/pkg/taskevent"
	"github.com/krau/SaveAny-Bot/pkg/taskspec"
)

var (
	queueOnce     sync.Once
	queueInstance *queue.TaskQueue[Executable]
	workerWG      sync.WaitGroup

	taskSinkFactoryMu  sync.RWMutex
	taskSinkFactory    func(Executable) taskevent.Sink
	artifactCleanersMu sync.RWMutex
	artifactCleaners   = make(map[tasktype.TaskType]ArtifactCleaner)
)

// initQueue lazily creates the shared task queue.
func initQueue() *queue.TaskQueue[Executable] {
	queueOnce.Do(func() {
		queueInstance = queue.NewTaskQueue[Executable]()
	})
	return queueInstance
}

const (
	TaskSourceBot   = "bot"
	TaskSourceAPI   = "api"
	TaskSourceRetry = "retry"
)

type Executable interface {
	Type() tasktype.TaskType
	Title() string
	TaskID() string
	Execute(ctx context.Context) error
}

// DestinationInfo lets task records include the storage target for every
// creation path, including tasks started from Telegram handlers.
type DestinationInfo interface {
	StorageName() string
	StoragePath() string
}

// ParamSource exposes the creation parameters that a queued task needs to be
// rebuilt after a restart.
type ParamSource interface {
	TaskParams() (json.RawMessage, error)
}

// ArtifactCleaner cleans up persisted or in-memory artifacts left by a
// terminated task. task may be nil when cleaning from a persisted record.
type ArtifactCleaner func(ctx context.Context, record *database.TaskRecord, task Executable)

func worker(ctx context.Context, qe *queue.TaskQueue[Executable], semaphore chan struct{}) {
	defer workerWG.Done()
	logger := log.FromContext(ctx)
	for {
		semaphore <- struct{}{}
		qtask, err := qe.Get()
		if err != nil {
			<-semaphore
			if !errors.Is(err, queue.ErrQueueClosed) {
				logger.Error("Failed to get task from queue:", err)
			}
			return
		}
		runTask(ctx, qtask)
		qe.Done(qtask.ID)
		<-semaphore
	}
}

func Run(ctx context.Context) {
	log.FromContext(ctx).Info("Start processing tasks...")
	semaphore := make(chan struct{}, config.C().Workers)
	q := initQueue()
	workers := config.C().Workers
	workerWG.Add(workers)
	for range workers {
		go worker(ctx, q, semaphore)
	}
}

// Close stops the queue and unblocks workers in Get.
func Close() {
	if q := initQueue(); q != nil {
		q.Close()
	}
}

// WaitWorkers waits up to timeout for all worker goroutines to exit.
func WaitWorkers(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		workerWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func AddTask(ctx context.Context, task Executable) error {
	return AddTaskWithSource(ctx, task, TaskSourceBot)
}

// SetTaskSinkFactory installs the optional observer used for tasks started
// outside the API. The API task path registers its own sink with webhook data.
func SetTaskSinkFactory(factory func(Executable) taskevent.Sink) {
	taskSinkFactoryMu.Lock()
	taskSinkFactory = factory
	taskSinkFactoryMu.Unlock()
}

// RegisterArtifactCleaner registers a cleanup callback for terminated tasks of
// taskType. Passing nil clears any previously registered cleaner.
func RegisterArtifactCleaner(taskType tasktype.TaskType, cleaner ArtifactCleaner) {
	artifactCleanersMu.Lock()
	if cleaner == nil {
		delete(artifactCleaners, taskType)
	} else {
		artifactCleaners[taskType] = cleaner
	}
	artifactCleanersMu.Unlock()
}

func artifactCleanerFor(taskType tasktype.TaskType) ArtifactCleaner {
	artifactCleanersMu.RLock()
	cleaner := artifactCleaners[taskType]
	artifactCleanersMu.RUnlock()
	return cleaner
}

func taskSinkFor(task Executable, source string) taskevent.Sink {
	if source == TaskSourceAPI {
		return nil
	}
	taskSinkFactoryMu.RLock()
	factory := taskSinkFactory
	taskSinkFactoryMu.RUnlock()
	if factory == nil {
		return nil
	}
	return factory(task)
}

// AddTaskWithSource records the task before enqueueing it so every execution
// has a matching database row.
func AddTaskWithSource(ctx context.Context, task Executable, source string) error {
	return addTaskWithSource(ctx, task, source, "", "")
}

// AddRetryTask admits a new task and supersedes the original only after the
// queue has accepted admission and both durable changes can commit together.
func AddRetryTask(ctx context.Context, task Executable, oldID, oldStatus string) error {
	return addTaskWithSource(ctx, task, TaskSourceRetry, oldID, oldStatus)
}

func addTaskWithSource(ctx context.Context, task Executable, source, oldID, oldStatus string) error {
	logger := log.FromContext(ctx)
	record := &database.TaskRecord{
		TaskID:        task.TaskID(),
		Type:          task.Type().String(),
		Title:         task.Title(),
		Status:        taskstatus.Queued.String(),
		Source:        source,
		ParamsVersion: taskspec.Version,
	}
	if destination, ok := task.(DestinationInfo); ok {
		record.StorageName = destination.StorageName()
		record.StorageID = config.C().GetStorageIDByName(record.StorageName)
		record.Path = destination.StoragePath()
	}
	if source, ok := task.(ParamSource); ok {
		params, err := source.TaskParams()
		if err != nil {
			if oldID != "" {
				return fmt.Errorf("serialize retry task %s: %w", task.TaskID(), err)
			}
			logger.Warnf("Failed to serialize params for task %s: %v", task.TaskID(), err)
		} else {
			record.Params = string(params)
		}
	}
	if oldID != "" && record.Params == "" {
		return fmt.Errorf("retry task %s has no durable parameters", task.TaskID())
	}
	sink := taskSinkFor(task, source)
	if sink != nil {
		ctx = taskevent.WithSink(ctx, sink)
	}
	if oldID != "" {
		err := initQueue().AddPersisted(queue.NewTask(ctx, task.TaskID(), task.Title(), task), func() error {
			persistCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return database.CreateTaskReplacement(persistCtx, oldID, oldStatus, record)
		})
		if err != nil && sink != nil {
			sink.Emit(taskevent.Event{TaskID: task.TaskID(), Phase: taskevent.PhaseDone, Err: err})
		}
		return err
	}
	if err := database.CreateTaskRecord(ctx, record); err != nil {
		return fmt.Errorf("create task record for %s: %w", task.TaskID(), err)
	}
	if err := initQueue().Add(queue.NewTask(ctx, task.TaskID(), task.Title(), task)); err != nil {
		if sink != nil {
			sink.Emit(taskevent.Event{TaskID: task.TaskID(), Phase: taskevent.PhaseDone, Err: err})
		}
		if dbErr := database.DeleteTaskRecord(ctx, task.TaskID()); dbErr != nil {
			logger.Errorf("Failed to remove task record for %s: %v", task.TaskID(), dbErr)
		}
		return err
	}
	return nil
}

func EnrichTaskRecord(ctx context.Context, taskID, storageName, storagePath string) error {
	return database.UpdateTaskRecord(ctx, taskID, map[string]any{
		"storage_name": storageName,
		"storage_id":   config.C().GetStorageIDByName(storageName),
		"path":         storagePath,
	})
}

// IsTaskRunning reports whether the task is still being executed, including
// the window between cancellation and the worker persisting its results.
func IsTaskRunning(id string) bool {
	return initQueue().IsRunning(id)
}

// HasTask reports whether the task is known to the queue, queued or running.
func HasTask(id string) bool {
	return initQueue().Has(id)
}

// LookupActiveTask returns the queued or running executable for read-only inspection.
func LookupActiveTask(id string) (Executable, bool) {
	task, ok := initQueue().GetTask(id)
	if !ok {
		return nil, false
	}
	return task.Data, true
}

// EnqueueExisting adds a rebuilt task without creating another record. The
// progress sink factory is attached so the web console still tracks it.
func EnqueueExisting(ctx context.Context, task Executable) error {
	if sink := taskSinkFor(task, TaskSourceBot); sink != nil {
		ctx = taskevent.WithSink(ctx, sink)
	}
	return initQueue().Add(queue.NewTask(ctx, task.TaskID(), task.Title(), task))
}

func GetLength(ctx context.Context) int {
	if queueInstance == nil {
		return 0
	}
	return queueInstance.ActiveLength()
}

// ActiveTaskCount includes queued and running tasks regardless of cancellation.
func ActiveTaskCount() int {
	if queueInstance == nil {
		return 0
	}
	return queueInstance.ActiveCount()
}

func GetRunningTasks(ctx context.Context) []queue.TaskInfo {
	return queueInstance.RunningTasks()
}

func GetQueuedTasks(ctx context.Context) []queue.TaskInfo {
	return queueInstance.QueuedTasks()
}
