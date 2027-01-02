//go:build browser

package chrometest

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// childVar names the variable that makes a run of the tests the test program of
// one of them, which starts a browser.
const childVar = "CHROMETEST_CHILD"

// TestChild is that test program.
func TestChild(t *testing.T) {
	switch os.Getenv(childVar) {
	case "":
		return
	case "start":
		if wait, err := time.ParseDuration(os.Getenv("CHROMETEST_START_TIME")); err == nil {
			startTime = wait
		}
		Start(t)
	case "wait": // to be killed
		dirs := []string{Start(t).Dir}
		// Google Chrome loads no extension, so there it is only the first.
		if version, err := browserVersion(); err != nil {
			t.Fatal(err)
		} else if !strings.HasPrefix(version, "Google Chrome") {
			profile, _ := LaunchWithoutDebugging(t, "about:blank")
			dirs = append(dirs, profile, os.Getenv("HOME")) // and what it was built in
		}
		for _, dir := range dirs {
			t.Logf("dir=%s", dir)
		}
		t.Log("started")
		time.Sleep(time.Minute)
	}
}

// child is a run of TestChild, as what, with a browser that is the shell script,
// if there is one.
func child(t *testing.T, what, script string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestChild$", "-test.v")
	cmd.Env = append(append(os.Environ(), childVar+"="+what), env...)
	if script != "" {
		path := filepath.Join(t.TempDir(), "browser")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd.Env = append(cmd.Env, "CHROME_PATH="+path)
	}
	return cmd
}

// A browser that hangs is ended and another started, once, and the log says so.
// The real browser has one try here, and so the time of the two it has elsewhere.
func TestStartAgain(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "hung")
	script := `mkdir '` + marker + `' 2>/dev/null && { echo "the first hangs" >&2; exec sleep 600; }
exec '` + Binary(t) + `' "$@"`
	out, err := child(t, "start", script, "CHROMETEST_START_TIME="+(2*startTime).String()).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "started once more") || !strings.Contains(string(out), "the first hangs") {
		t.Errorf("%v\n%s", err, out)
	}
}

// A browser that does not start fails the test with what it wrote, after two tries.
func TestStartFails(t *testing.T) {
	for name, script := range map[string]string{
		"exits": `echo "no such display" >&2; exit 3`,
		// As the script that starts Google Chrome on Linux copies the output.
		"exits behind a copy": `exec bash -c 'exec 2> >(exec cat >&2); echo "no such display" >&2; exit 3'`,
		"hangs":               `echo "no such display" >&2; exec sleep 600`,
	} {
		t.Run(name, func(t *testing.T) {
			begin := time.Now()
			out, err := child(t, "start", script, "CHROMETEST_START_TIME=1s").CombinedOutput()
			if err == nil || strings.Count(string(out), "no such display") != 2 {
				t.Errorf("%v\n%s", err, out)
			}
			if took := time.Since(begin); took > 20*time.Second {
				t.Errorf("failed after %v", took)
			}
		})
	}
}

// The browsers of a test program that is killed end with it.
func TestBrowserDiesWithTestProgram(t *testing.T) {
	cmd := child(t, "wait", "")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	var dirs []string
	var said strings.Builder
	for lines := bufio.NewScanner(out); lines.Scan(); {
		said.WriteString(lines.Text() + "\n")
		if _, dir, ok := strings.Cut(lines.Text(), "dir="); ok {
			dirs = append(dirs, dir)
		} else if strings.HasSuffix(lines.Text(), ": started") {
			break
		}
	}
	if dirs == nil {
		t.Fatalf("the test program started no browser:\n%s", said.String())
	}
	profiles := dirs[:min(len(dirs), 2)]
	// Every process of a browser names its profile.
	running := func(profile string) bool {
		return exec.Command("pgrep", "-f", regexp.QuoteMeta(profile)).Run() == nil
	}
	t.Cleanup(func() {
		for _, dir := range dirs {
			// Only what a test made.
			if name := filepath.Base(dir); !strings.HasPrefix(name, "acred-chrome-") && !strings.HasPrefix(name, "acred-x-") {
				continue
			}
			_ = exec.Command("pkill", "-9", "-f", regexp.QuoteMeta(dir)).Run()
			_ = os.RemoveAll(dir)
		}
	})
	for _, profile := range profiles {
		if !running(profile) {
			t.Fatalf("no browser on %s", profile)
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	deadline := time.Now().Add(10 * time.Second)
	for _, profile := range profiles {
		for running(profile) {
			if time.Now().After(deadline) {
				t.Fatalf("the browser on %s outlived its test program", profile)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// So does one that hangs before it opens anything.
func TestHungBrowserDiesWithTestProgram(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pid")
	cmd := child(t, "start", `echo $$ >'`+file+`'; exec sleep 600`)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	deadline := time.Now().Add(10 * time.Second)
	var pid int
	for pid == 0 {
		data, _ := os.ReadFile(file)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		if time.Now().After(deadline) {
			t.Fatal("the test program started no browser")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the browser outlived its test program")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
