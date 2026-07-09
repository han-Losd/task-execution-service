package runner

import "context"

type Result struct {
	Output     string
	ResultPath string
}

type Runner interface {
	RunTask(ctx context.Context, taskID int, taskType, command string) (Result, error)
}
