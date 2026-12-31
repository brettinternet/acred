package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The example site hands out a fake account to whoever reaches it, so it must
// stay on this machine, without the pages that try to misdirect a fill, and
// must not depend on the person's configuration.
func TestExampleSite(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(config, []byte("not: [a configuration"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACRED_CONFIG", config)

	ctx, stop := context.WithCancel(t.Context())
	out, in := io.Pipe()
	done := make(chan int, 1)
	go func() {
		// No dependencies: opening a store would panic.
		done <- RunWithDeps(ctx, []string{"acred", "--json", "example-site", "--port", "0", "--lookalike-port", "0"},
			BuildInfo{}, Dependencies{}, in, io.Discard)
		_ = in.Close()
	}()
	var site exampleSiteInfo
	if err := json.NewDecoder(out).Decode(&site); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]int{
		"/login": http.StatusOK, "/register": http.StatusOK,
		"/trap/combined": http.StatusNotFound, "/trap/totp": http.StatusNotFound,
		"/trap/wait": http.StatusNotFound, "/trap/spring": http.StatusNotFound,
	} {
		res, err := http.Get(site.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, res.StatusCode, want)
		}
	}

	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{site.URL, site.LookalikeURL} {
		u, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range addresses {
			ip, ok := a.(*net.IPNet)
			if !ok || ip.IP.IsLoopback() || ip.IP.To4() == nil {
				continue
			}
			address := net.JoinHostPort(ip.IP.String(), u.Port())
			if conn, err := net.DialTimeout("tcp", address, time.Second); err == nil {
				conn.Close()
				t.Errorf("%s is served at %s, off loopback", base, address)
			}
		}
	}

	stop()
	if code := <-done; code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
}
