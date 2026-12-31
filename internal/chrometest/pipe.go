package chrometest

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/extension"
)

// pipe is the browser's CDP connection over file descriptors 3 and 4, which
// alone may click an extension's toolbar button. It is used from one goroutine.
type pipe struct {
	in   *os.File // to the browser
	out  *os.File // from it
	read *bufio.Reader
	id   int
}

// flags that open the pipe beside the debugging port.
var pipeFlags = []string{"--remote-debugging-pipe", "--enable-unsafe-extension-debugging"}

// attach gives cmd the browser's end of a new pipe, to be closed once it starts.
func attach(t *testing.T, cmd *exec.Cmd) (*pipe, func()) {
	t.Helper()
	browserIn, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, browserOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{browserIn, browserOut}
	t.Cleanup(func() {
		_ = in.Close()
		_ = out.Close()
	})
	return &pipe{in: in, out: out, read: bufio.NewReader(out)}, func() {
		_ = browserIn.Close()
		_ = browserOut.Close()
	}
}

func (p *pipe) call(t *testing.T, session, method string, params map[string]any) json.RawMessage {
	t.Helper()
	p.id++
	request := map[string]any{"id": p.id, "method": method, "params": params}
	if session != "" {
		request["sessionId"] = session
	}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.in.Write(append(data, 0)); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	_ = p.out.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		line, err := p.read.ReadBytes(0)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		var reply struct {
			ID            int
			Result, Error json.RawMessage
		}
		if json.Unmarshal(line[:len(line)-1], &reply) != nil || reply.ID != p.id {
			continue // an event
		}
		if reply.Error != nil {
			t.Fatalf("%s: %s", method, reply.Error)
		}
		return reply.Result
	}
}

// target returns the ID of the first target of a type whose URL match accepts,
// waiting for one.
func (p *pipe) target(t *testing.T, kind string, match func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var found struct {
			TargetInfos []struct{ TargetID, Type, URL string }
		}
		result := p.call(t, "", "Target.getTargets", map[string]any{"filter": []any{map[string]any{}}})
		if err := json.Unmarshal(result, &found); err != nil {
			t.Fatal(err)
		}
		for _, info := range found.TargetInfos {
			if info.Type == kind && match(info.URL) {
				return info.TargetID
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s target", kind)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Click clicks the extension's toolbar button on the tab at url, which gives it
// access to that tab and opens the popup.
func (x Extension) Click(t *testing.T, url string) {
	t.Helper()
	tab := x.pipe.target(t, "tab", func(u string) bool { return u == url })
	x.pipe.call(t, "", "Extensions.triggerAction", map[string]any{"id": extension.ID, "targetId": tab})
}

// isPopup accepts the page of the popup, which has a fragment in the form's window.
func isPopup(url string) bool {
	return strings.HasPrefix(url, extension.Origin+"popup.html")
}

// Popup returns the target ID of the open popup, or of the form's window.
func (x Extension) Popup(t *testing.T) string {
	t.Helper()
	return x.pipe.target(t, "page", isPopup)
}

// ClosePopup closes the popup, if it is open, and waits for that.
func (x Extension) ClosePopup(t *testing.T) {
	t.Helper()
	var found struct {
		TargetInfos []struct{ TargetID, URL string }
	}
	result := x.pipe.call(t, "", "Target.getTargets", nil)
	if err := json.Unmarshal(result, &found); err != nil {
		t.Fatal(err)
	}
	for _, info := range found.TargetInfos {
		if isPopup(info.URL) {
			x.pipe.call(t, "", "Target.closeTarget", map[string]any{"targetId": info.TargetID})
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for x.PopupOpen(t) {
		if time.Now().After(deadline) {
			t.Fatal("the popup did not close")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// PopupOpen reports whether a popup, or the form's window, is open.
func (x Extension) PopupOpen(t *testing.T) bool {
	t.Helper()
	var found struct {
		TargetInfos []struct{ URL string }
	}
	result := x.pipe.call(t, "", "Target.getTargets", nil)
	if err := json.Unmarshal(result, &found); err != nil {
		t.Fatal(err)
	}
	for _, info := range found.TargetInfos {
		if isPopup(info.URL) {
			return true
		}
	}
	return false
}

// InPage evaluates an expression in a page of the extension, opened behind the
// others for it, which may ask the worker what the popup asks.
func (x Extension) InPage(t *testing.T, expression string) string {
	t.Helper()
	var created struct{ TargetID string }
	result := x.pipe.call(t, "", "Target.createTarget",
		map[string]any{"url": extension.Origin + "options.html", "background": true})
	if err := json.Unmarshal(result, &created); err != nil {
		t.Fatal(err)
	}
	defer x.pipe.call(t, "", "Target.closeTarget", map[string]any{"targetId": created.TargetID})
	deadline := time.Now().Add(10 * time.Second)
	for x.Eval(t, created.TargetID, `function () { return location.protocol + document.readyState }`) !=
		`"chrome-extension:complete"` {
		if time.Now().After(deadline) {
			t.Fatal("the extension's page did not load")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return x.EvalMain(t, created.TargetID, expression)
}

func (x Extension) workerTarget(t *testing.T) string {
	t.Helper()
	return x.pipe.target(t, "service_worker", func(u string) bool { return u == extension.Origin+"worker.js" })
}

// StopWorker stops the extension's worker where it is, as the browser may. The
// next message or event starts another.
func (x Extension) StopWorker(t *testing.T) {
	t.Helper()
	x.pipe.call(t, "", "Target.closeTarget", map[string]any{"targetId": x.workerTarget(t)})
}

// Worker evaluates an expression in the extension's worker, awaits its promise,
// and returns its JSON.
func (x Extension) Worker(t *testing.T, expression string) string {
	t.Helper()
	worker := x.workerTarget(t)
	var attached struct{ SessionID string }
	result := x.pipe.call(t, "", "Target.attachToTarget", map[string]any{"targetId": worker, "flatten": true})
	if err := json.Unmarshal(result, &attached); err != nil {
		t.Fatal(err)
	}
	defer x.pipe.call(t, "", "Target.detachFromTarget", map[string]any{"sessionId": attached.SessionID})
	var evaluated struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails json.RawMessage
	}
	result = x.pipe.call(t, attached.SessionID, "Runtime.evaluate",
		map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true})
	if err := json.Unmarshal(result, &evaluated); err != nil || evaluated.ExceptionDetails != nil {
		t.Fatalf("evaluate %s: %v %s", expression, err, evaluated.ExceptionDetails)
	}
	return string(evaluated.Result.Value)
}
