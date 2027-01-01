package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

// commandTimeout keeps a fill within a 60-second MCP request.
const commandTimeout = 10 * time.Second

// commandOutputLimit is far above any username, password, or code.
const commandOutputLimit = 64 << 10

// RunCommand runs an account's command for field ("username", "password", or
// "totp") through the shell, with acred's environment, env replacing variables of
// the same name, and an empty stdin, and returns its stdout less one trailing newline.
//
// The output is a secret, and so may be anything the command says about its
// failure, so a source_failed error reports the exit status alone.
func RunCommand(ctx context.Context, field, command string, env ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	// A nil Stdin and Stderr are the null device.
	stdout := &limitedOutput{}
	cmd.Stdout = stdout
	// Of two variables of one name, the last counts.
	cmd.Env = append(os.Environ(), env...)
	// Do not wait on a process that outlives the shell and holds stdout open.
	cmd.WaitDelay = time.Second
	killGroup(cmd)
	// Kill at once, even when the shell has exited and left a writer behind.
	stdout.kill = func() { _ = cmd.Cancel() }

	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	failed := func(status string) (string, error) {
		return "", CommandFailed(field, status)
	}
	if stdout.over {
		return failed(fmt.Sprintf("output over %d KiB", commandOutputLimit>>10))
	}
	// ErrWaitDelay means the shell succeeded and left such a process behind.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		switch {
		case runCtx.Err() != nil:
			return failed(fmt.Sprintf("timed out after %s", commandTimeout))
		case cmd.ProcessState == nil:
			return failed("did not start")
		}
		return failed(cmd.ProcessState.String())
	}
	value, ok := strings.CutSuffix(string(stdout.data), "\r\n")
	if !ok {
		value = strings.TrimSuffix(value, "\n")
	}
	if value == "" {
		return failed("exit status 0 with no output")
	}
	return value, nil
}

// RunTOTPCommand is RunCommand for the TOTP command, which must print a code of
// digits digits.
func RunTOTPCommand(ctx context.Context, command string, digits int, env ...string) (string, error) {
	code, err := RunCommand(ctx, FieldTOTP, command, env...)
	if err != nil {
		return "", err
	}
	// The page script types one digit per box, so only a whole code goes in.
	if len(code) != digits || strings.Trim(code, "0123456789") != "" {
		return "", CommandFailed(FieldTOTP, fmt.Sprintf("exit status 0 with output that is not a %d-digit code", digits))
	}
	return code, nil
}

// CommandFailed is the source_failed error for field's command. status must not
// hold anything the command printed.
func CommandFailed(field, status string) error {
	return &acrederr.Error{
		Code:    acrederr.SourceFailed,
		Message: fmt.Sprintf("the %s command failed: %s", field, status),
		Details: map[string]any{"field": field, "status": status},
	}
}

// limitedOutput keeps a command's output up to commandOutputLimit and kills the
// command when it prints more.
type limitedOutput struct {
	data []byte
	over bool
	kill func()
}

func (o *limitedOutput) Write(p []byte) (int, error) {
	if len(o.data)+len(p) > commandOutputLimit {
		o.over = true
		o.kill()
		return 0, errors.New("command output over the limit")
	}
	o.data = append(o.data, p...)
	return len(p), nil
}
