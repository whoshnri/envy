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

func TestDeleteCheckCopy(t *testing.T) {
	dir := t.TempDir()
	env, local := filepath.Join(dir, ".env"), filepath.Join(dir, ".env.local")
	os.WriteFile(env, []byte("API_KEY=\"sk-fake\nline2\"\nEMPTY=''\nGONE=1\n"), 0o600)

	code, out, _ := envy(t, "", "check", "API_KEY", "-f", env)
	if code != exitOK || strings.Contains(out, "sk-fake") {
		t.Fatalf("check set: %d %q", code, out)
	}
	if code, _, _ := envy(t, "", "check", "EMPTY", "-f", env); code != exitEmpty {
		t.Fatalf("check empty: %d", code)
	}
	if code, _, _ := envy(t, "", "check", "NOPE", "-f", env); code != exitNotFound {
		t.Fatalf("check missing: %d", code)
	}
	if code, _, _ := envy(t, "", "check", "NOPE", "-f", filepath.Join(dir, "missing")); code != exitNotFound {
		t.Fatalf("check missing file: %d", code)
	}

	if code, out, _ := envy(t, "", "delete", "GONE", "-f", env); code != exitOK || !strings.Contains(out, "deleted GONE") {
		t.Fatalf("delete: %d %q", code, out)
	}
	if code, _, _ := envy(t, "", "delete", "GONE", "-f", env); code != exitNotFound {
		t.Fatalf("delete again: %d", code)
	}

	code, out, errs := envy(t, "", "copy", "API_KEY", "--from", env, "--to", local)
	if code != exitOK || strings.Contains(out+errs, "sk-fake") {
		t.Fatalf("copy: %d %q %q", code, out, errs)
	}
	if code, _, _ := envy(t, "", "copy", "API_KEY", "--from", env, "--to", local, "--as", "OTHER"); code != exitOK {
		t.Fatalf("copy as: %d", code)
	}
	if code, _, _ := envy(t, "", "copy", "NOPE", "--from", env, "--to", local); code != exitNotFound {
		t.Fatalf("copy missing: %d", code)
	}
	if code, _, _ := envy(t, "", "copy", "API_KEY", "--from", env, "--to", env); code != exitUsage {
		t.Fatalf("copy onto itself: %d", code)
	}
	if code, _, _ := envy(t, "", "copy", "API_KEY"); code != exitUsage {
		t.Fatalf("copy without --to: %d", code)
	}

	b, _ := os.ReadFile(env)
	if want := "API_KEY=\"sk-fake\nline2\"\nEMPTY=''\n"; string(b) != want {
		t.Fatalf(".env: got %q want %q", b, want)
	}
	b, _ = os.ReadFile(local)
	if want := "API_KEY=\"sk-fake\nline2\"\nOTHER=\"sk-fake\nline2\"\n"; string(b) != want {
		t.Fatalf(".env.local: got %q want %q", b, want)
	}
}

func TestGuardHook(t *testing.T) {
	code, _, errs := envy(t, `{"tool_name":"Bash","tool_input":{"command":"cat .env"},"cwd":"/tmp"}`, "guard")
	if code != 2 || !strings.Contains(errs, "Blocked by envy guard") {
		t.Fatalf("block: %d %q", code, errs)
	}
	if code, _, _ := envy(t, `{"tool_name":"Read","tool_input":{"file_path":"/x/.env.local"}}`, "guard"); code != 2 {
		t.Fatalf("read block: %d", code)
	}
	if code, _, errs := envy(t, `{"tool_name":"Bash","tool_input":{"command":"envy keys"}}`, "guard"); code != 0 {
		t.Fatalf("allow: %d %q", code, errs)
	}
	if code, _, _ := envy(t, `not json`, "guard"); code == 2 || code == 0 {
		t.Fatalf("bad input should be a non-blocking error, got %d", code)
	}
}

func TestGuardInstall(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	if code, out, errs := envy(t, "", "guard", "install", "--settings", p); code != 0 || !strings.Contains(out, "installed") {
		t.Fatalf("install: %d %q %q", code, out, errs)
	}
	if code, out, _ := envy(t, "", "guard", "install", "--settings", p); code != 0 || !strings.Contains(out, "already") {
		t.Fatalf("reinstall: %d %q", code, out)
	}
	if code, out, _ := envy(t, "", "guard", "print", "--project"); code != 0 || !strings.Contains(out, `"envy guard"`) {
		t.Fatalf("print: %d %q", code, out)
	}
	if code, out, _ := envy(t, "", "guard", "uninstall", "--settings", p); code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("uninstall: %d %q", code, out)
	}
}

func TestVersion(t *testing.T) {
	if code, out, _ := envy(t, "", "version"); code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("version: %d %q", code, out)
	}
}
