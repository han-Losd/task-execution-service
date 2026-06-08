package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"todo/service"
)

type PendingCoordinator struct {
	taskService *service.Service
	cfg         Config
	logger      *slog.Logger

	enqueueCh chan int
}

func NewPendingCoordinator(taskService *service.Service, cfg Config, logger *slog.Logger) *PendingCoordinator {
	return &PendingCoordinator{
		taskService: taskService,
		cfg:         cfg,
		logger:      logger,
		enqueueCh:   make(chan int, max(cfg.QueueSize*2, 16)),
	}
}

func (c *PendingCoordinator) Enqueue(taskID int) {
	c.enqueueCh <- taskID
}

func (c *PendingCoordinator) Run(ctx context.Context) {
	queue := make([]int, 0)
	queued := make(map[int]struct{})
	firstQueuedAt := make(map[int]time.Time)
	var currentID int
	var retryTimer *time.Timer
	var retryCh <-chan time.Time

	stopTimer := func() {
		if retryTimer == nil {
			return
		}
		if !retryTimer.Stop() {
			select {
			case <-retryTimer.C:
			default:
			}
		}
		retryCh = nil
	}

	for {
		if currentID == 0 && len(queue) > 0 {
			currentID = queue[0]
			queue = queue[1:]
		}

		if currentID != 0 {
			currentTaskID := currentID
			current, dispatchResult, err := c.taskService.DispatchPendingTask(currentTaskID)
			switch {
			case err == nil && dispatchResult == service.DispatchQueued:
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				continue
			case err == nil && dispatchResult == service.DispatchFailed:
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				c.logger.Warn("pending task dispatch failed permanently", "task_id", currentTaskID, "status", current.Status, "error", current.ErrorMsg)
				continue
			case err == nil && dispatchResult == service.DispatchPending:
				if _, ok := firstQueuedAt[currentTaskID]; !ok {
					firstQueuedAt[currentTaskID] = time.Now()
				}
				if time.Since(firstQueuedAt[currentTaskID]) >= c.cfg.PendingDispatchTimeout {
					if _, failErr := c.taskService.FailPendingTask(currentTaskID, "dispatch timed out waiting for executor queue"); failErr != nil {
						c.logger.Error("pending timeout handling failed", "task_id", currentTaskID, "error", failErr)
					} else {
						c.logger.Warn("pending task timed out waiting for dispatch", "task_id", currentTaskID, "timeout", c.cfg.PendingDispatchTimeout)
					}
					delete(queued, currentTaskID)
					delete(firstQueuedAt, currentTaskID)
					currentID = 0
					stopTimer()
					continue
				}
				if retryTimer == nil {
					retryTimer = time.NewTimer(c.cfg.PendingDispatchPollInterval)
				} else {
					retryTimer.Reset(c.cfg.PendingDispatchPollInterval)
				}
				retryCh = retryTimer.C
			default:
				if service.IsCode(err, service.ErrConflict) || service.IsCode(err, service.ErrNotFound) {
					c.logger.Warn("dropping stale pending dispatch request", "task_id", currentTaskID, "error", err)
					delete(queued, currentTaskID)
					delete(firstQueuedAt, currentTaskID)
					currentID = 0
					stopTimer()
					continue
				}
				if _, failErr := c.taskService.FailPendingTask(currentTaskID, fmt.Sprintf("dispatch failed: %v", err)); failErr != nil {
					c.logger.Error("pending task fatal dispatch handling failed", "task_id", currentTaskID, "dispatch_error", err, "error", failErr)
				} else {
					c.logger.Error("pending task dispatch failed permanently", "task_id", currentTaskID, "error", err)
				}
				delete(queued, currentTaskID)
				delete(firstQueuedAt, currentTaskID)
				currentID = 0
				stopTimer()
				continue
			}
		}

		select {
		case <-ctx.Done():
			stopTimer()
			return
		case taskID := <-c.enqueueCh:
			if taskID == 0 {
				continue
			}
			if _, ok := queued[taskID]; ok || taskID == currentID {
				continue
			}
			queued[taskID] = struct{}{}
			queue = append(queue, taskID)
		case <-retryCh:
			retryCh = nil
		}
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
