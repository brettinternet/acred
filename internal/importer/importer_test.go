package importer

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const canary = "Canary-pass-9" // gitleaks:allow (test fixture)

// archive is a ZIP file with one entry.
func archive(t testing.TB, name, content string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSpoiledFilesAreRefusedWithoutTheirValues(t *testing.T) {
	deep := strings.Repeat("[", 100) + strings.Repeat("]", 100)
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"broken JSON":      {[]byte("{\"encrypted\":false,\n\"items\":[{\"password\":\"" + canary + "\" " + canary + "}]}"), "line 2"},
		"broken CSV":       {[]byte("url,username,password\nhttps://a.example,ann,\"" + canary + "\"x\n"), "line 2"},
		"deep JSON":        {[]byte(`{"encrypted":false,"items":` + deep + `}`), "too deeply"},
		"many values":      {[]byte(`{"encrypted":false,"items":[` + strings.Repeat("{},", 3<<20) + `{}]}`), "too many values"},
		"many columns":     {[]byte("url,password\n" + strings.Repeat(",", maxValues+1)), "too many values"},
		"many entries":     {[]byte("url,password\n" + strings.Repeat("a,b\n", maxEntries+1)), "entries"},
		"too large":        {make([]byte, maxData+1), "too large"},
		"ZIP bomb":         {archive(t, "export.data", strings.Repeat(" ", maxData+1)), "unpacks to over"},
		"other ZIP":        {archive(t, "data.json", "{}"), ".1pux"},
		"cut ZIP":          {archive(t, "export.data", "{}")[:30], "damaged"},
		"encrypted":        {[]byte(`{"encrypted":true,"passwordProtected":true,"data":"x"}`), "encrypted"},
		"KeePass database": {[]byte{0x03, 0xd9, 0xa2, 0x9a, 0x67}, "encrypted"},
		"acred backup":     {[]byte("acred-backup-1\n"), "acred restore"},
		"not UTF-8":        {[]byte("url,password\na,\xff\n"), ".1pux"},
		"no such columns":  {[]byte("login_uri,login_password\na," + canary + "\n"), ".1pux"},
		"empty":            {nil, ".1pux"},
		"other JSON":       {[]byte(`{"passwords":["` + canary + `"]}`), ".1pux"},
		"wrong types":      {[]byte(`{"encrypted":false,"items":[{"type":"` + canary + `"}]}`), "line 1"},
	} {
		_, err := Parse(c.data)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), canary) {
			t.Errorf("%s: the error holds a value: %v", name, err)
		}
	}
}

func TestLineOfAnotherLengthIsSkippedByNumber(t *testing.T) {
	file, err := Parse([]byte("url,username,password\nhttps://a.example,ann," + canary + ",extra\nhttps://b.example,bo,x\n"))
	if err != nil || len(file.Logins) != 2 {
		t.Fatalf("%+v, %v", file, err)
	}
	if broken := file.Logins[0]; !strings.HasPrefix(broken.Skip, "line 2 ") || broken.Password != "" || broken.Username != "" {
		t.Errorf("broken line = %q", broken.Skip)
	}
	if file.Logins[1].Password != "x" {
		t.Error("the line after was not read")
	}
}

func TestOnlyExportDataOfAFileIsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "export.1pux")
	data := archive(t, "export.data", `{"accounts":[{"vaults":[{"items":[{"categoryUuid":"003","overview":{"title":"n"}}]}]}]}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := ReadFile(t.Context(), path)
	if err != nil || len(file.Other) != 1 || file.Other[0] != (Other{"n", "secure note"}) || !file.OnDisk {
		t.Fatalf("%+v, %v", file, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("url,username,password,totp\nhttps://a.example,a,b,c\n"))
	f.Add([]byte(`{"encrypted":false,"items":[{"type":1,"login":{"uris":[{"uri":"a","match":4}]},"fields":[{"type":2}]}]}`))
	f.Add(archive(f, "export.data", `{"accounts":[{"vaults":[{"items":[{"categoryUuid":"001","details":{"sections":[{"fields":[{"value":{"totp":"A"}}]}]}}]}]}]}`))
	f.Add([]byte("name,url,username,password,$\rone,$,$,$,$\n"))
	f.Add([]byte("url,password,$,guid\n$,$,$,$\n"))
	// Each "$" of the input is a value, which no error and no name of a column
	// may hold.
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(bytes.ReplaceAll(data, []byte("$"), []byte(canary)))
		if err != nil && strings.Contains(err.Error(), canary) {
			t.Errorf("the error holds a value: %v", err)
		}
		if slices.ContainsFunc(file.Columns, func(c string) bool { return strings.Contains(c, canary) }) {
			t.Errorf("columns = %q", file.Columns)
		}
	})
}

// An export that import would refuse is not made.
func TestBitwardenWritesNothingThatParseRefuses(t *testing.T) {
	for name, entries := range map[string][]Entry{
		"entries":   make([]Entry, maxEntries+1),
		"too large": {{Password: strings.Repeat("a", maxData)}},
	} {
		if data, err := Bitwarden(entries); err == nil || data != nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %d bytes, %v", name, len(data), err)
		}
	}
}
