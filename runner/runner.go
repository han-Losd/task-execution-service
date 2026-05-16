package runner

import "context"

type Runner interface {
	RunCommand(ctx context.Context, command string) (string, error)
}
