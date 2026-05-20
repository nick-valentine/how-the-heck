package executor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Result holds stdout, stderr, execution duration, and exit status from process execution.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
}

// Executor handles formatting, interactive user prompts, and safe shell executions.
type Executor struct {
	Interactive bool // If true, prompts user before launching subprocesses.
}

// NewExecutor returns a configured shell command runner.
func NewExecutor(interactive bool) *Executor {
	return &Executor{
		Interactive: interactive,
	}
}

// Execute runs the provided command command in the host shell (sh/bash or cmd).
func (e *Executor) Execute(ctx context.Context, command string) (*Result, error) {
	if e.Interactive {
		approved, err := e.PromptApproval(command)
		if err != nil {
			return nil, err
		}
		if !approved {
			return nil, fmt.Errorf("execution rejected by user")
		}
	}

	start := time.Now()

	var cmd *exec.Cmd
	// Simple multi-platform fallback
	if strings.Contains(strings.ToLower(os.Getenv("OS")), "windows") {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	duration := time.Since(start)

	exitCode := 0
	if err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			exitCode = exitError.ExitCode()
		} else {
			exitCode = -1
		}
	}

	return &Result{
		Stdout:   stdoutBuf.String(),
		Stderr:   stderrBuf.String(),
		ExitCode: exitCode,
		Duration: duration,
	}, nil
}

// PromptApproval displays the proposed command with premium styling and waits for confirmation.
func (e *Executor) PromptApproval(command string) (bool, error) {
	fmt.Printf("\n\033[34;1mℹ\033[0m Suggested Command:\n  \033[32;1m%s\033[0m\n\n", command)
	fmt.Print("\033[33;1m? Approve execution? (y/N): \033[0m")

	reader := bufio.NewReader(os.Stdin)
	input, err := reader.ReadString('\n')
	if err != nil {
		return false, fmt.Errorf("failed to parse standard input: %w", err)
	}

	trimmed := strings.ToLower(strings.TrimSpace(input))
	return trimmed == "y" || trimmed == "yes", nil
}
