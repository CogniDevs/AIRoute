package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverAndConfigureApps(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "LocalAppData")
	roaming := filepath.Join(root, "AppData")
	home := filepath.Join(root, "Home")
	docs := filepath.Join(home, "Documents")

	mustWrite := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("stub"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(filepath.Join(local, "Programs", "Antigravity", "Antigravity.exe"))
	mustWrite(filepath.Join(local, "Programs", "cursor", "Cursor.exe"))
	mustWrite(filepath.Join(home, ".codex", "packages", "standalone", "current", "bin", "codex.exe"))
	mustWrite(filepath.Join(roaming, "npm", "claude.cmd"))

	env := EnvSnapshot{
		GOOS:         "windows",
		LocalAppData: local,
		AppData:      roaming,
		HomeDir:      home,
		DocumentsDir: docs,
		ProxyAddr:    "127.0.0.1:2080",
	}

	list := Discover(env)
	if len(list) != 5 {
		t.Fatalf("expected 5 apps, got %d", len(list))
	}
	byID := map[AppID]AppStatus{}
	for _, st := range list {
		byID[st.ID] = st
	}
	for _, id := range []AppID{AppAntigravity, AppCursor, AppCodexCLI, AppClaudeCode} {
		if !byID[id].Installed {
			t.Errorf("expected %s to be discovered as installed", id)
		}
		if byID[id].ProxyEnabled {
			t.Errorf("expected %s proxy to be initially disabled", id)
		}
	}
	if byID[AppClaudeDesktop].Installed {
		t.Errorf("expected Claude Desktop to be not installed")
	}

	// Enable proxy for Cursor, Antigravity, Claude Code, Codex CLI
	for _, id := range []AppID{AppCursor, AppAntigravity, AppClaudeCode, AppCodexCLI} {
		if err := ConfigureProxy(env, id, true); err != nil {
			t.Fatalf("ConfigureProxy(%s, true) failed: %v", id, err)
		}
	}

	after := Discover(env)
	for _, st := range after {
		if st.ID == AppClaudeDesktop {
			continue
		}
		if !st.ProxyEnabled {
			t.Errorf("expected %s ProxyEnabled=true after configure", st.ID)
		}
	}

	// Disable and verify clean removal
	for _, id := range []AppID{AppCursor, AppAntigravity, AppClaudeCode, AppCodexCLI} {
		if err := ConfigureProxy(env, id, false); err != nil {
			t.Fatalf("ConfigureProxy(%s, false) failed: %v", id, err)
		}
	}
	afterOff := Discover(env)
	for _, st := range afterOff {
		if st.ProxyEnabled {
			t.Errorf("expected %s ProxyEnabled=false after disable", st.ID)
		}
	}
}

func TestReadJSONObject_JSONC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	content := `{
  // VS Code-style comment
  "http.proxy": "http://127.0.0.1:2080", // inline comment
  /* block comment */
  "editor.tabSize": 4,
  "files.exclude": [
    "**/.git",
  ],
}`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	obj, err := readJSONObject(path)
	if err != nil {
		t.Fatalf("readJSONObject failed on JSONC: %v", err)
	}
	if got, _ := obj["http.proxy"].(string); got != "http://127.0.0.1:2080" {
		t.Fatalf("http.proxy = %q, want %q", got, "http://127.0.0.1:2080")
	}
	if got, _ := obj["editor.tabSize"].(float64); got != 4 {
		t.Fatalf("editor.tabSize = %v, want 4", got)
	}
}
