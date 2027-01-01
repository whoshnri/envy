package guard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCommandBlocks(t *testing.T) {
	for _, cmd := range []string{
		"cat .env",
		"cat ./.env.local",
		"head -n 5 /home/u/app/.env.production",
		"less .env",
		"grep API_KEY .env",
		"rg SECRET .env.local",
		"sed -n 1p .env",
		"awk -F= '{print $2}' .env",
		"cp .env /tmp/x",
		"base64 .env",
		"source .env && echo $KEY",
		". ./.env; printenv",
		"set -a; . .env; env",
		"export $(cat .env | xargs)",
		"cd app && cat .env",
		"bash -c 'cat .env'",
		`python -c "print(open('.env').read())"`,
		"node -e \"require('dotenv').config({path:'.env.local'})\"",
		"cat .e*",
		"cat .env*",
		"tail .*",
		"echo SECRET=1 >> .env",
		"envy keys > .env",
		"while read l; do echo $l; done < .env",
		"cat < .env",
		"ls \"$(cat .env)\"",
		"envy keys -f \"$(cat .env)\"",
		"diff .env .env.local",
		"git diff .env",
		"git show HEAD:.env",
		"docker compose --env-file .env config",
		"grep -r API_KEY .",
		"grep -rn token src/ .",
		"grep --recursive secret",
		"rg --hidden token",
		"rg -uu token",
		"cat ..env.envy-123.tmp",
		"FOO=1 cat .env",
		"sudo cat .env",
		"cat <<EOF\n$(cat .env)\nEOF",
		"cat .env \\\n  | grep X",
	} {
		if CheckCommand(cmd) == "" {
			t.Errorf("not blocked: %q", cmd)
		}
	}
}

func TestCheckCommandAllows(t *testing.T) {
	for _, cmd := range []string{
		"envy keys",
		"envy set PORT 3000",
		"envy replace API_KEY x -f .env.local",
		"envy copy DB_URL --from .env --to .env.local",
		"printf %s \"$V\" | envy set KEY --stdin -f .env.local",
		"openssl rand -hex 32 | envy set SESSION_SECRET --stdin",
		"envy set NOTE 'see .env docs'",
		"ENVY=1 envy keys -f .env",
		"/home/u/go/bin/envy check KEY -f .env.local",
		"cat .env.example",
		"cp .env.example .env.sample",
		"ls -la",
		"ls -la .env",
		"test -f .env && echo exists",
		"[ -f .env.local ] || touch .env.local",
		"chmod 600 .env",
		"echo '.env' >> .gitignore",
		"printf '.env\\n.env.local\\n' >> .gitignore",
		"git check-ignore .env",
		"git status",
		"cat >> .gitignore <<'EOF'\n.env\n.env.local\nEOF",
		"cat >> .gitignore <<EOF\n.env\nEOF",
		"go test ./...",
		"node -e 'console.log(process.env.PORT)'",
		"grep -r TODO --exclude='.env*' .",
		"grep -rn foo --exclude=.env .",
		"rg --hidden --glob '!.env*' token",
		"rg token",
		"grep token file.txt",
		"cat README.md 2>&1",
		"direnv allow .envrc",
		"ls .*",
	} {
		if r := CheckCommand(cmd); r != "" {
			t.Errorf("blocked %q: %s", cmd, r)
		}
	}
}

func TestIsEnvName(t *testing.T) {
	yes := []string{".env", ".env.local", ".env.production", ".env.development.local", ".env.envy.lock", "..env.envy-1.tmp"}
	no := []string{".env.example", ".env.sample", ".env.template", ".env.dist", ".envrc", "env", "dotenv", "prod.env", "process.env"}
	for _, n := range yes {
		if !IsEnvName(n) {
			t.Errorf("IsEnvName(%q) = false", n)
		}
	}
	for _, n := range no {
		if IsEnvName(n) {
			t.Errorf("IsEnvName(%q) = true", n)
		}
	}
}

func decide(t *testing.T, tool, cwd string, args map[string]string) string {
	t.Helper()
	b, _ := json.Marshal(args)
	return Decide(Input{ToolName: tool, ToolInput: b, Cwd: cwd})
}

func TestDecideFileTools(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte("K=v\n"), 0o600)
	os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "config"))

	blocked := []struct {
		tool string
		args map[string]string
	}{
		{"Read", map[string]string{"file_path": filepath.Join(dir, ".env")}},
		{"Read", map[string]string{"file_path": ".env.local"}},
		{"Read", map[string]string{"file_path": "config"}}, // symlink to .env
		{"Edit", map[string]string{"file_path": "/x/.env"}},
		{"Write", map[string]string{"file_path": ".env"}},
		{"MultiEdit", map[string]string{"file_path": ".env.production"}},
		{"Grep", map[string]string{"pattern": "KEY", "path": ".env"}},
		{"Grep", map[string]string{"pattern": "KEY", "glob": ".env*"}},
		{"Bash", map[string]string{"command": "cat .env"}},
	}
	for _, c := range blocked {
		if decide(t, c.tool, dir, c.args) == "" {
			t.Errorf("not blocked: %s %v", c.tool, c.args)
		}
	}
	allowed := []struct {
		tool string
		args map[string]string
	}{
		{"Read", map[string]string{"file_path": filepath.Join(dir, ".env.example")}},
		{"Read", map[string]string{"file_path": "main.go"}},
		{"Grep", map[string]string{"pattern": "KEY", "path": "src"}},
		{"Glob", map[string]string{"pattern": "**/.env*"}},
		{"Bash", map[string]string{"command": "envy keys"}},
		{"WebFetch", map[string]string{"url": "https://example.test/.env"}},
	}
	for _, c := range allowed {
		if r := decide(t, c.tool, dir, c.args); r != "" {
			t.Errorf("blocked %s %v: %s", c.tool, c.args, r)
		}
	}
}

func TestInstallMergeAndUninstall(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	orig := `{"model":"opus","permissions":{"allow":["Bash(go test:*)"],"deny":["Read(./secrets/**)"]},` +
		`"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"other-hook"}]}]}}`
	os.WriteFile(p, []byte(orig), 0o600)

	changed, err := Install(p, "/opt/bin/envy")
	if err != nil || !changed {
		t.Fatalf("install: %v %v", changed, err)
	}
	if changed, _ := Install(p, "/opt/bin/envy"); changed {
		t.Fatal("second install should be a no-op")
	}
	if changed, _ := Install(p, "/new/envy"); !changed {
		t.Fatal("moved binary should update the hook command")
	}

	var s map[string]any
	b, _ := os.ReadFile(p)
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{`"model": "opus"`, `Bash(go test:*)`, `Read(./secrets/**)`, `other-hook`, `/new/envy guard`, `Read(**/.env)`, `Edit(**/.env.local)`} {
		if !strings.Contains(text, want) {
			t.Errorf("settings missing %s", want)
		}
	}
	if strings.Contains(text, "/opt/bin/envy") {
		t.Error("stale hook command left behind")
	}
	if bak, _ := os.ReadFile(p + ".bak"); len(bak) == 0 {
		t.Error("no backup written")
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("perm changed to %v", fi.Mode().Perm())
	}

	if changed, err := Uninstall(p); err != nil || !changed {
		t.Fatalf("uninstall: %v %v", changed, err)
	}
	b, _ = os.ReadFile(p)
	text = string(b)
	if strings.Contains(text, "envy guard") || strings.Contains(text, "Read(**/.env)") {
		t.Errorf("uninstall left envy entries: %s", text)
	}
	for _, want := range []string{`Read(./secrets/**)`, `other-hook`, `"model": "opus"`} {
		if !strings.Contains(text, want) {
			t.Errorf("uninstall removed unrelated %s", want)
		}
	}
}

func TestInstallRefusesInvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	if _, err := Install(p, "envy"); err == nil {
		t.Fatal("expected error")
	}
	if b, _ := os.ReadFile(p); string(b) != "{not json" {
		t.Fatal("file was modified")
	}
}
