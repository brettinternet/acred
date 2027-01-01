package activity

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Writers that shorten a full file at once must not cut or join lines.
func TestManyWritersAtTheLimit(t *testing.T) {
	log := &Log{Path: filepath.Join(t.TempDir(), "acred", "activity.jsonl")}
	for range Limit {
		if err := log.Append(Entry{Client: "cli", Operation: "fill", Result: OK}); err != nil {
			t.Fatal(err)
		}
	}
	var writers sync.WaitGroup
	for range 20 {
		writers.Go(func() {
			for range 25 {
				// Each opens and locks the file of its own, as a process does.
				if err := (&Log{Path: log.Path}).Append(Entry{Client: "mcp", Operation: "fill", Result: OK}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	writers.Wait()
	// One that gave up on the lock leaves a line for the next to take off.
	if err := log.Append(Entry{Client: "cli", Operation: "fill", Result: OK}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(lines) != Limit {
		t.Fatalf("%d lines, want %d", len(lines), Limit)
	}
	for _, line := range lines {
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
	}
}
