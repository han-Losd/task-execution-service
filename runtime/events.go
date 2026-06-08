package runtime

import (
	"log/slog"
	"sync"

	"todo/service"
)

func startExecutorEventLoop(executor *service.Executor, taskService *service.Service, logger *slog.Logger) func() {
	var eventWG sync.WaitGroup
	eventWG.Add(1)

	go func() {
		defer eventWG.Done()
		for event := range executor.Events() {
			if err := taskService.HandleEvent(event); err != nil {
				logger.Error("executor event handling failed", "event_type", event.Type, "task_id", event.TaskID, "error", err)
			}
		}
	}()

	return eventWG.Wait
}
