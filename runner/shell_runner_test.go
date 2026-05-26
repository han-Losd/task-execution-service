package runner

import (
	"context"
	"strings"
	"testing"
)

func TestShellRunnerExecutesCommandWithoutShellInterpolation(t *testing.T) {
	// 验证命令会被直接执行，shell 控制符不会被当成额外命令解释。
	runner := NewShellRunner()

	_, err := runner.RunCommand(context.Background(), "false; echo injected")
	if err == nil {
		t.Fatal("RunCommand() succeeded, want command lookup failure")
	}
	if strings.Contains(err.Error(), "injected") {
		t.Fatalf("RunCommand() error = %v, want no shell interpolation", err)
	}
}

func TestShellRunnerParsesQuotedArguments(t *testing.T) {
	// 验证带引号的参数会作为单个参数传给目标程序。
	runner := NewShellRunner()

	output, err := runner.RunCommand(context.Background(), `printf '%s %s' hello world`)
	if err != nil {
		t.Fatalf("RunCommand() error = %v", err)
	}
	if output != "hello world" {
		t.Fatalf("output = %q, want %q", output, "hello world")
	}
}

func TestShellRunnerRejectsUnterminatedQuote(t *testing.T) {
	// 验证命令参数语法不完整时会在执行前被拒绝。
	runner := NewShellRunner()

	_, err := runner.RunCommand(context.Background(), `printf "oops`)
	if err == nil || !strings.Contains(err.Error(), "unterminated quote") {
		t.Fatalf("RunCommand() error = %v, want unterminated quote rejection", err)
	}
}
