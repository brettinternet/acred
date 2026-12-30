//go:build unix

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/vault"
)

// TestHangup runs itself as a process that, like a fill, waits on a credential
// command under acred's signal context.
func TestHangup(t *testing.T) {
	if command := os.Getenv("ACRED_TEST_COMMAND"); command != "" {
		ctx, stop := signalContext()
		defer stop()
		_, err := vault.RunCommand(ctx, "password", command)
		fmt.Println(errors.Is(err, context.Canceled))
		os.Exit(0)
	}

	// Caught here, so SIGHUP starts at its default in the children even when the
	// test run itself ignores it.
	hangups := make(chan os.Signal, 1)
	signal.Notify(hangups, syscall.SIGHUP)
	defer signal.Stop(hangups)

	for _, tc := range []struct {
		name, shell string
		killed      bool
	}{
		{name: "kills the command", shell: `exec "$0" "$@"`, killed: true},
		{name: "ignored as under nohup", shell: `trap '' HUP; exec "$0" "$@"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			started, survived := filepath.Join(dir, "started"), filepath.Join(dir, "survived")
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c", tc.shell, os.Args[0], "-test.run=^TestHangup$")
			// The inner subshell stands for what the command's shell starts.
			cmd.Env = append(os.Environ(), "ACRED_TEST_COMMAND=(touch '"+started+"'; sleep 1; touch '"+survived+"') | cat; echo pw")
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for {
				if _, err := os.Stat(started); err == nil {
					break
				}
				if ctx.Err() != nil {
					t.Fatal("the command did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
				t.Fatal(err)
			}
			cancelled, _ := bufio.NewReader(stdout).ReadString('\n')
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			// Long enough for a child that was not killed to finish.
			time.Sleep(1200 * time.Millisecond)
			_, statErr := os.Stat(survived)
			if want := fmt.Sprintf("%t\n", tc.killed); cancelled != want || (statErr != nil) != tc.killed {
				t.Fatalf("cancelled=%q survived=%t", cancelled, statErr == nil)
			}
		})
	}
}
