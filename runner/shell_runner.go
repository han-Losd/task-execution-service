package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type ShellRunner struct {
}

func NewShellRunner() *ShellRunner {
	return &ShellRunner{}
}

func (r *ShellRunner) RunTask(ctx context.Context, taskID int, taskType, command string) (Result, error) {
	output, err := r.runCommand(ctx, command)
	return Result{Output: output}, err
}

func (r *ShellRunner) RunCommand(ctx context.Context, command string) (string, error) {
	return r.runCommand(ctx, command)
}

func (r *ShellRunner) runCommand(ctx context.Context, command string) (string, error) {
	args, err := parseCommand(command)
	if err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", errors.New("empty command")
	}

	if ctx == nil {
		ctx = context.Background()
	}

	cmd := exec.CommandContext(ctx, args[0], args[1:]...)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		if stderr.Len() > 0 {
			return strings.TrimSpace(stderr.String()), err
		}
		return strings.TrimSpace(stdout.String()), err
	}

	return strings.TrimSpace(stdout.String()), nil
}

func parseCommand(command string) ([]string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, nil
	}

	var (
		args     []string
		current  []rune
		inQuote  rune
		escaping bool
	)

	flush := func() {
		if len(current) == 0 {
			return
		}
		args = append(args, string(current))
		current = current[:0]
	}

	for _, ch := range command {
		switch {
		case escaping:
			current = append(current, ch)
			escaping = false
		case ch == '\\':
			escaping = true
		case inQuote != 0:
			if ch == inQuote {
				inQuote = 0
			} else {
				current = append(current, ch)
			}
		case ch == '\'' || ch == '"':
			inQuote = ch
		case ch == ' ' || ch == '\t' || ch == '\n':
			flush()
		default:
			current = append(current, ch)
		}
	}

	if escaping {
		return nil, fmt.Errorf("invalid command: trailing escape")
	}
	if inQuote != 0 {
		return nil, fmt.Errorf("invalid command: unterminated quote")
	}

	flush()
	return args, nil
}
