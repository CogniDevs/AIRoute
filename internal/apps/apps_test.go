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
	if len(list) != 6 {
		t.Fatalf("expected 6 apps, got %d", len(list))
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

	// Enable proxy for Cursor, Antigravity, Antigravity CLI, Claude Code, Codex CLI
	for _, id := range []AppID{AppCursor, AppAntigravity, AppAntigravityCLI, AppClaudeCode, AppCodexCLI} {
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
		if st.ID == AppAntigravity {
			lp := antigravityLauncherPath(env)
			if !fileExists(lp) {
				t.Errorf("expected Antigravity proxy launcher to exist at %s", lp)
			}
		}
	}

	// Disable and verify clean removal
	for _, id := range []AppID{AppCursor, AppAntigravity, AppAntigravityCLI, AppClaudeCode, AppCodexCLI} {
		if err := ConfigureProxy(env, id, false); err != nil {
			t.Fatalf("ConfigureProxy(%s, false) failed: %v", id, err)
		}
	}
	if fileExists(antigravityLauncherPath(env)) {
		t.Errorf("expected Antigravity proxy launcher to be removed on disable")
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

func TestBuildLaunchCommandInjectsProxyEnv(t *testing.T) {
	env := EnvSnapshot{GOOS: "windows"}
	target := AppStatus{
		ID:          AppAntigravity,
		Name:        "Antigravity",
		Installed:   true,
		InstallPath: `C:\Apps\Antigravity\Antigravity.exe`,
	}
	cmd, err := buildLaunchCommand(env, target, "http://127.0.0.1:2080")
	if err != nil {
		t.Fatalf("buildLaunchCommand failed: %v", err)
	}
	if cmd.Path != target.InstallPath {
		t.Fatalf("cmd.Path = %q, want %q", cmd.Path, target.InstallPath)
	}
	want := map[string]bool{
		"HTTP_PROXY=http://127.0.0.1:2080":  false,
		"HTTPS_PROXY=http://127.0.0.1:2080": false,
		"ALL_PROXY=http://127.0.0.1:2080":   false,
	}
	for _, entry := range cmd.Env {
		if _, ok := want[entry]; ok {
			want[entry] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("missing expected env %s", k)
		}
	}
}

func TestCleanupStaleProxiesRemovesLeftovers(t *testing.T) {
	dir := t.TempDir()
	env := EnvSnapshot{
		GOOS:         "windows",
		LocalAppData: filepath.Join(dir, "Local"),
		AppData:      filepath.Join(dir, "Roaming"),
		HomeDir:      filepath.Join(dir, "Home"),
		ProxyAddr:    "127.0.0.1:18080",
	}
	agExe := filepath.Join(env.LocalAppData, "Programs", "Antigravity", "Antigravity.exe")
	if err := os.MkdirAll(filepath.Dir(agExe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agExe, []byte("exe"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureProxy(env, AppAntigravity, true); err != nil {
		t.Fatalf("ConfigureProxy enable failed: %v", err)
	}

	CleanupStaleProxies(EnvSnapshot{
		GOOS:         env.GOOS,
		LocalAppData: env.LocalAppData,
		AppData:      env.AppData,
		HomeDir:      env.HomeDir,
	}, []string{"127.0.0.1:18080", "127.0.0.1:2080"})

	for _, st := range Discover(env) {
		if st.ID == AppAntigravity && st.ProxyEnabled {
			t.Fatalf("expected stale Antigravity proxy to be cleaned up")
		}
	}
	if fileExists(antigravityLauncherPath(env)) {
		t.Fatalf("expected stale Antigravity launcher to be removed")
	}
}

func TestConfigureTerminalProxy(t *testing.T) {
	dir := t.TempDir()
	env := EnvSnapshot{
		GOOS:         "windows",
		HomeDir:      dir,
		DocumentsDir: filepath.Join(dir, "Documents"),
	}
	if err := ConfigureTerminalProxy(env, "http://127.0.0.1:18080", true); err != nil {
		t.Fatalf("ConfigureTerminalProxy enable failed: %v", err)
	}
	if !IsTerminalProxyActive(env) {
		t.Fatal("expected terminal proxy to be active")
	}
	if err := ConfigureTerminalProxy(env, "", false); err != nil {
		t.Fatalf("ConfigureTerminalProxy disable failed: %v", err)
	}
	if IsTerminalProxyActive(env) {
		t.Fatal("expected terminal proxy to be removed")
	}
}
