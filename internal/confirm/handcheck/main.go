//go:build handcheck

// Command handcheck checks the confirmation by hand. It runs an acred as the
// extension's native host, as a browser does, with a HOME and an encrypted file
// store of its own, and asks it to save, edit, and remove a made-up account.
// Each step raises the real authentication dialog: it is for a person at the
// computer, and for nothing automated.
//
//	task cli:build && go run -tags handcheck ./internal/confirm/handcheck bin/acred
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/brettinternet/acred/internal/extension"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: handcheck <path to acred>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string) error {
	acred, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// Under /tmp, so that the socket's path is short enough.
	home, err := os.MkdirTemp("/tmp", "acred-hand-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(home) }()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	config := fmt.Sprintf("store:\n  type: file\n  path: %s/vault\n  key-file: %s/key\n", home, home)
	for name, content := range map[string]string{
		"config.yaml": config, "key": base64.StdEncoding.EncodeToString(key) + "\n",
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	host := exec.Command(acred, extension.Origin)
	// Nothing of the user's configuration or stores.
	host.Env = []string{"HOME=" + home, "ACRED_CONFIG=" + home + "/config.yaml", "PATH=" + os.Getenv("PATH")}
	host.Stderr = os.Stderr
	in, err := host.StdinPipe()
	if err != nil {
		return err
	}
	out, err := host.StdoutPipe()
	if err != nil {
		return err
	}
	if err := host.Start(); err != nil {
		return err
	}
	defer func() {
		_ = in.Close()
		_ = host.Wait()
	}()

	id := 0
	var result json.RawMessage // of the last request
	ask := func(op string, args any) error {
		id++
		data, err := json.Marshal(map[string]any{"id": id, "op": op, "args": args})
		if err != nil {
			return err
		}
		if _, err := in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(data))), data...)); err != nil {
			return err
		}
		var size [4]byte
		if _, err := io.ReadFull(out, size[:]); err != nil {
			return fmt.Errorf("the host ended: %w", err)
		}
		data = make([]byte, binary.NativeEndian.Uint32(size[:]))
		if _, err := io.ReadFull(out, data); err != nil {
			return err
		}
		var reply struct {
			Result json.RawMessage
			Error  *struct{ Code, Message string }
		}
		if err := json.Unmarshal(data, &reply); err != nil {
			return err
		}
		result = reply.Result
		switch {
		case op == "hello" || op == "view":
		case reply.Error != nil:
			fmt.Printf("  refused: %s: %s\n", reply.Error.Code, reply.Error.Message)
		default:
			fmt.Println("  approved")
		}
		return nil
	}
	if err := ask("hello", map[string]any{"protocol": 14, "script": "none", "name": "handcheck", "product": "none/0"}); err != nil {
		return err
	}

	save := func(alias string, origins ...string) map[string]any {
		return map[string]any{"alias": alias, "origins": origins, "password": "made-up"} // gitleaks:allow
	}
	// An edit of the account as it is now: it keeps the password and adds a
	// site.
	edit := func() (map[string]any, error) {
		if err := ask("view", map[string]any{"alias": "hand-check"}); err != nil {
			return nil, err
		}
		var viewed struct {
			SavedAt string `json:"saved_at"`
		}
		if err := json.Unmarshal(result, &viewed); err != nil {
			return nil, err
		}
		return map[string]any{
			"alias": "hand-check", "origins": []string{"https://bank.example", "https://other.example"},
			"replaces": map[string]any{"alias": "hand-check", "saved_at": viewed.SavedAt}, "keep": []string{"password"},
		}, nil
	}
	// As long a text as is shown, which must be whole down to its last origin.
	var long []string
	for i := range 8 {
		long = append(long, fmt.Sprintf("https://host%d.a-rather-long-name.example", i))
	}
	long = append(long, "https://the-end.example")
	for _, step := range []struct {
		say, op string
		args    any
	}{
		{"Save a new account. Approve with Touch ID.", "save", save("hand-check", "https://bank.example")},
		{"Add a site to it. Approve with the login password (\"Use Password\").", "save", nil},
		{"Remove it. Press Cancel.", "remove", map[string]any{"alias": "hand-check"}},
		{"A long one. See that it ends with " + long[len(long)-1] + ", then Cancel.", "save", save("long", long...)},
		{"Do not answer: in two minutes the dialog must go away by itself.", "save", save("late", "https://bank.example")},
	} {
		fmt.Printf("%s\n", step.say)
		if step.args == nil {
			if step.args, err = edit(); err != nil {
				return err
			}
		}
		if err := ask(step.op, step.args); err != nil {
			return err
		}
	}
	fmt.Println(strings.TrimSpace(`
Expected: approved, approved, refused, refused, refused. Each dialog names acred
and shows the operation, the alias, and every origin.`))
	return nil
}
