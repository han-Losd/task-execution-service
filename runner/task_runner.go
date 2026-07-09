package runner

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"todo/task"
)

type TaskSource interface {
	List() ([]task.Task, error)
}

type TaskRunner struct {
	shell      *ShellRunner
	source     TaskSource
	exportsDir string
}

func NewTaskRunner(source TaskSource, exportsDir string) *TaskRunner {
	return &TaskRunner{
		shell:      NewShellRunner(),
		source:     source,
		exportsDir: exportsDir,
	}
}

func (r *TaskRunner) RunTask(ctx context.Context, taskID int, taskType, command string) (Result, error) {
	switch taskType {
	case "", task.TaskTypeCommand:
		return r.shell.RunTask(ctx, taskID, taskType, command)
	case task.TaskTypeExportTasks:
		return r.runTasksExport(taskID)
	default:
		return Result{}, fmt.Errorf("unsupported task type %q", taskType)
	}
}

func (r *TaskRunner) runTasksExport(taskID int) (Result, error) {
	if r.source == nil {
		return Result{}, fmt.Errorf("export tasks: nil source")
	}
	if r.exportsDir == "" {
		return Result{}, fmt.Errorf("export tasks: empty exports dir")
	}

	tasks, err := r.source.List()
	if err != nil {
		return Result{}, fmt.Errorf("export tasks: list tasks: %w", err)
	}

	if err := os.MkdirAll(r.exportsDir, 0755); err != nil {
		return Result{}, fmt.Errorf("export tasks: make exports dir: %w", err)
	}

	resultPath := filepath.Join(r.exportsDir, fmt.Sprintf("task-%d.csv", taskID))
	file, err := os.Create(resultPath)
	if err != nil {
		return Result{}, fmt.Errorf("export tasks: create csv: %w", err)
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	if err := writer.Write([]string{
		"id", "title", "type", "status", "command", "attempts", "max_attempts",
		"result_path", "error_msg", "created_at", "updated_at", "finished_at",
	}); err != nil {
		return Result{}, fmt.Errorf("export tasks: write header: %w", err)
	}

	for _, current := range tasks {
		task.ApplyRetryDefaults(&current)
		finishedAt := ""
		if current.FinishedAt != nil {
			finishedAt = current.FinishedAt.UTC().Format(time.RFC3339Nano)
		}

		if err := writer.Write([]string{
			strconv.Itoa(current.ID),
			current.Title,
			current.Type,
			current.Status,
			current.Command,
			strconv.Itoa(current.Attempts),
			strconv.Itoa(current.MaxAttempts),
			current.ResultPath,
			current.ErrorMsg,
			current.CreatedAt.UTC().Format(time.RFC3339Nano),
			current.UpdatedAt.UTC().Format(time.RFC3339Nano),
			finishedAt,
		}); err != nil {
			return Result{}, fmt.Errorf("export tasks: write row: %w", err)
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return Result{}, fmt.Errorf("export tasks: flush csv: %w", err)
	}

	return Result{
		Output:     fmt.Sprintf("exported %d tasks", len(tasks)),
		ResultPath: resultPath,
	}, nil
}
