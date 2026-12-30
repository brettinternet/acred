package vault

import (
	"bytes"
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

// RunCommand runs an account's command for field ("username", "password", or
// "totp") through the shell, with acred's environment and an empty stdin, and
// returns its stdout less one trailing newline.
//
// The output is a secret, and so may be anything the command says about its
// failure, so a source_failed error reports the exit status alone.
func RunCommand(ctx context.Context, field, command string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	// A nil Stdin and Stderr are the null device.
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Env = os.Environ()
	// Do not wait on a process that outlives the shell and holds stdout open.
	cmd.WaitDelay = time.Second
	killGroup(cmd)

	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	failed := func(status string) (string, error) {
		return "", &acrederr.Error{
			Code:    acrederr.SourceFailed,
			Message: fmt.Sprintf("the %s command failed: %s", field, status),
			Details: map[string]any{"field": field, "status": status},
		}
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
	value, ok := strings.CutSuffix(stdout.String(), "\r\n")
	if !ok {
		value = strings.TrimSuffix(value, "\n")
	}
	if value == "" {
		return failed("exit status 0 with no output")
	}
	return value, nil
}
