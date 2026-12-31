package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envy(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestCLI(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("# app\nSECRET=hunter2\n"), 0o600)

	if code, out, _ := envy(t, "", "set", "PORT", "3000", "-f", p); code != 0 || !strings.Contains(out, "added PORT") {
		t.Fatalf("set new: %d %q", code, out)
	}
	if code, out, _ := envy(t, "", "-f", p, "set", "PORT", "8080"); code != exitUsage {
		t.Fatalf("flags before command should be a usage error, got %d %q", code, out)
	}
	if code, out, _ := envy(t, "", "replace", "-f", p, "PORT", "8080"); code != 0 || !strings.Contains(out, "updated PORT") {
		t.Fatalf("replace: %d %q", code, out)
	}
	if code, _, errs := envy(t, "", "replace", "MISSING", "x", "--file", p); code != exitNotFound {
		t.Fatalf("replace missing: %d %q", code, errs)
	}
	if code, _, _ := envy(t, "s3cr3t value\n", "set", "TOKEN", "--stdin", "-f", p); code != 0 {
		t.Fatalf("stdin: %d", code)
	}
	if code, _, _ := envy(t, "", "set", "NEG", "-f", p, "--", "-1"); code != 0 {
		t.Fatalf("dash value: %d", code)
	}
	if code, _, _ := envy(t, "", "set", "1BAD", "x", "-f", p); code != exitUsage {
		t.Fatalf("bad key: %d", code)
	}
	if code, _, _ := envy(t, "", "set", "ONLYKEY", "-f", p); code != exitUsage {
		t.Fatalf("missing value: %d", code)
	}

	code, out, _ := envy(t, "", "keys", "-f", p)
	if code != 0 || out != "SECRET\nPORT\nTOKEN\nNEG\n" {
		t.Fatalf("keys: %d %q", code, out)
	}
	if strings.Contains(out, "hunter2") {
		t.Fatal("keys leaked a value")
	}

	b, _ := os.ReadFile(p)
	want := "# app\nSECRET=hunter2\nPORT=8080\nTOKEN='s3cr3t value'\nNEG=-1\n"
	if string(b) != want {
		t.Fatalf("file:\n got %q\nwant %q", b, want)
	}
}
