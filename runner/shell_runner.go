package runner

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

type ShellRunner struct {
}

func NewShellRunner() *ShellRunner {
	return &ShellRunner{}
}

func (r *ShellRunner) RunCommand(command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", errors.New("empty command")
	}

	cmd := exec.Command("bash", "-lc", command)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if stderr.Len() > 0 {
			return strings.TrimSpace(stderr.String()), err
		}
		return strings.TrimSpace(stdout.String()), err
	}

	return strings.TrimSpace(stdout.String()), nil
}
