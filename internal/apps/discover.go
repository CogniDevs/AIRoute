package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	codexBlockStart = "# BEGIN AIRoute Codex"
	codexBlockEnd   = "# END AIRoute Codex"
)

var codexBlockRe = regexp.MustCompile(`(?ms)\r?\n?` + regexp.QuoteMeta(codexBlockStart) + `\r?\n.*?^` + regexp.QuoteMeta(codexBlockEnd) + `\r?\n?`)

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func firstExisting(candidates ...string) string {
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func lookPathInEnv(pathEnv string, names ...string) string {
	for _, dir := range filepath.SplitList(pathEnv) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, name := range names {
			cand := filepath.Join(dir, name)
			if fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

func findAntigravity(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.LocalAppData, "Programs", "Antigravity", "Antigravity.exe"),
		); p != "" {
			return p
		}
		return lookPathInEnv(env.PathEnv, "Antigravity.exe")
	}
	if env.GOOS == "darwin" {
		return firstExisting("/Applications/Antigravity.app/Contents/MacOS/Antigravity")
	}
	if p := firstExisting(
		"/usr/bin/antigravity",
		"/usr/share/antigravity/antigravity",
	); p != "" {
		return p
	}
	return lookPathInEnv(env.PathEnv, "antigravity")
}

func findAntigravityCLI(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.HomeDir, ".gemini", "bin", "agy.exe"),
			filepath.Join(env.LocalAppData, "Programs", "Antigravity", "bin", "agy.cmd"),
		); p != "" {
			return p
		}
		return lookPathInEnv(env.PathEnv, "agy.exe", "agy.cmd")
	}
	if p := firstExisting(
		filepath.Join(env.HomeDir, ".local", "bin", "agy"),
		filepath.Join(env.HomeDir, ".gemini", "bin", "agy"),
		"/usr/local/bin/agy",
	); p != "" {
		return p
	}
	return lookPathInEnv(env.PathEnv, "agy")
}

func findCursor(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.LocalAppData, "Programs", "cursor", "Cursor.exe"),
		); p != "" {
			return p
		}
		return lookPathInEnv(env.PathEnv, "Cursor.exe", "cursor.exe")
	}
	if env.GOOS == "darwin" {
		return firstExisting("/Applications/Cursor.app/Contents/MacOS/Cursor")
	}
	if p := firstExisting(
		"/usr/bin/cursor",
		"/usr/share/cursor/cursor",
		"/opt/Cursor/cursor",
		filepath.Join(env.HomeDir, ".local", "bin", "cursor"),
	); p != "" {
		return p
	}
	return lookPathInEnv(env.PathEnv, "cursor")
}

func isWindowsAppsCodex(path string) bool {
	return strings.Contains(strings.ToLower(path), `\windowsapps\openai.codex_`)
}

func findCodexCLI(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.LocalAppData, "Programs", "OpenAI", "Codex", "bin", "codex.exe"),
			filepath.Join(env.HomeDir, ".codex", "packages", "standalone", "current", "bin", "codex.exe"),
			filepath.Join(env.HomeDir, ".codex", "packages", "app-server-daemon", "current", "bin", "codex.exe"),
			filepath.Join(env.LocalAppData, "Microsoft", "WinGet", "Links", "codex.exe"),
			filepath.Join(env.HomeDir, "scoop", "shims", "codex.exe"),
			filepath.Join(env.HomeDir, ".local", "bin", "codex.exe"),
			filepath.Join(env.HomeDir, ".cargo", "bin", "codex.exe"),
			filepath.Join(env.AppData, "npm", "codex.cmd"),
			filepath.Join(env.AppData, "npm", "codex.exe"),
		); p != "" {
			return p
		}
		if p := lookPathInEnv(env.PathEnv, "codex.exe", "codex.cmd"); p != "" && !isWindowsAppsCodex(p) {
			return p
		}
		return ""
	}
	if p := firstExisting(
		filepath.Join(env.HomeDir, ".codex", "packages", "standalone", "current", "bin", "codex"),
		filepath.Join(env.HomeDir, ".local", "bin", "codex"),
		filepath.Join(env.HomeDir, ".cargo", "bin", "codex"),
		"/usr/local/bin/codex",
	); p != "" {
		return p
	}
	return lookPathInEnv(env.PathEnv, "codex")
}

func findClaudeCode(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.HomeDir, ".local", "bin", "claude.exe"),
			filepath.Join(env.AppData, "npm", "claude.cmd"),
			filepath.Join(env.AppData, "npm", "claude.exe"),
		); p != "" {
			return p
		}
		return lookPathInEnv(env.PathEnv, "claude.exe", "claude.cmd")
	}
	if p := firstExisting(
		filepath.Join(env.HomeDir, ".local", "bin", "claude"),
		"/usr/local/bin/claude",
	); p != "" {
		return p
	}
	return lookPathInEnv(env.PathEnv, "claude")
}

func findClaudeDesktop(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		if p := firstExisting(
			filepath.Join(env.LocalAppData, "AnthropicClaude", "claude.exe"),
		); p != "" {
			return p
		}
		matches, _ := filepath.Glob(filepath.Join(env.LocalAppData, "Packages", "Claude_*"))
		if len(matches) > 0 {
			return matches[0]
		}
		return ""
	}
	if env.GOOS == "darwin" {
		return firstExisting("/Applications/Claude.app/Contents/MacOS/Claude")
	}
	return firstExisting("/usr/bin/claude-desktop", "/opt/Claude/claude-desktop")
}

func codexProfilePaths(env EnvSnapshot) []string {
	if env.GOOS == "windows" {
		docs := env.DocumentsDir
		if docs == "" {
			docs = filepath.Join(env.HomeDir, "Documents")
		}
		return []string{
			filepath.Join(docs, "WindowsPowerShell", "profile.ps1"),
			filepath.Join(docs, "PowerShell", "profile.ps1"),
		}
	}
	return []string{
		filepath.Join(env.HomeDir, ".bashrc"),
		filepath.Join(env.HomeDir, ".zshrc"),
	}
}

func isCodexHookActive(env EnvSnapshot) bool {
	for _, p := range codexProfilePaths(env) {
		raw, err := os.ReadFile(p)
		if err == nil && strings.Contains(string(raw), codexBlockStart) {
			return true
		}
	}
	return false
}

func configureCodexHook(env EnvSnapshot, proxyURL string, enable bool) error {
	for _, file := range codexProfilePaths(env) {
		raw, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if os.IsNotExist(err) && !enable {
			continue
		}
		text := string(raw)
		cleaned := strings.TrimRight(codexBlockRe.ReplaceAllString(text, ""), "\r\n")

		next := cleaned
		if enable {
			block := renderCodexHook(env.GOOS, proxyURL)
			if next != "" {
				next += "\n\n"
			}
			next += block
		}
		if next != "" {
			next += "\n"
		}
		if next == text {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(next), 0644); err != nil {
			return err
		}
	}
	return nil
}

func renderCodexHook(goos, proxyURL string) string {
	if goos == "windows" {
		return fmt.Sprintf(`%s
function global:codex {
    $prev = @{}
    $vars = @{
        HTTP_PROXY  = '%s'
        HTTPS_PROXY = '%s'
        ALL_PROXY   = '%s'
        WS_PROXY    = '%s'
        WSS_PROXY   = '%s'
        NO_PROXY    = 'localhost,127.0.0.1,::1'
    }
    foreach ($k in $vars.Keys) {
        $prev[$k] = [Environment]::GetEnvironmentVariable($k, 'Process')
        [Environment]::SetEnvironmentVariable($k, $vars[$k], 'Process')
    }
    try {
        $exe = Get-Command codex.exe, codex.cmd -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if (-not $exe) { throw 'Codex CLI executable not found.' }
        & $exe.Source @args
    } finally {
        foreach ($k in $prev.Keys) {
            [Environment]::SetEnvironmentVariable($k, $prev[$k], 'Process')
        }
    }
}
%s`, codexBlockStart, proxyURL, proxyURL, proxyURL, proxyURL, proxyURL, codexBlockEnd)
	}

	return fmt.Sprintf(`%s
codex() {
    HTTP_PROXY=%q HTTPS_PROXY=%q ALL_PROXY=%q WS_PROXY=%q WSS_PROXY=%q NO_PROXY="localhost,127.0.0.1,::1" command codex "$@"
}
%s`, codexBlockStart, proxyURL, proxyURL, proxyURL, proxyURL, proxyURL, codexBlockEnd)
}

func antigravityLauncherPath(env EnvSnapshot) string {
	if env.GOOS == "windows" {
		base := env.LocalAppData
		if base == "" {
			base = filepath.Join(env.HomeDir, "AppData", "Local")
		}
		return filepath.Join(base, "AIRoute", "Antigravity-Proxy.cmd")
	}
	return filepath.Join(env.HomeDir, ".local", "bin", "antigravity-proxy")
}

func configureAntigravityLauncher(env EnvSnapshot, proxyURL string, enable bool) error {
	launcher := antigravityLauncherPath(env)
	if !enable {
		if err := os.Remove(launcher); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	agPath := findAntigravity(env)
	if agPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(launcher), 0755); err != nil {
		return err
	}
	var body string
	if env.GOOS == "windows" {
		body = fmt.Sprintf(
			"@echo off\r\nset \"HTTP_PROXY=%s\"\r\nset \"HTTPS_PROXY=%s\"\r\nset \"ALL_PROXY=%s\"\r\nset \"NO_PROXY=localhost,127.0.0.1,::1\"\r\nstart \"\" \"%s\" %%*\r\n",
			proxyURL, proxyURL, proxyURL, agPath,
		)
		return os.WriteFile(launcher, []byte(body), 0644)
	}
	body = fmt.Sprintf(
		"#!/bin/sh\nexport HTTP_PROXY=%q HTTPS_PROXY=%q ALL_PROXY=%q NO_PROXY=\"localhost,127.0.0.1,::1\"\nexec %q \"$@\"\n",
		proxyURL, proxyURL, proxyURL, agPath,
	)
	return os.WriteFile(launcher, []byte(body), 0755)
}

const (
	agyBlockStart = "# BEGIN AIRoute Antigravity CLI"
	agyBlockEnd   = "# END AIRoute Antigravity CLI"
)

var agyBlockRe = regexp.MustCompile(`(?ms)\r?\n?` + regexp.QuoteMeta(agyBlockStart) + `\r?\n.*?^` + regexp.QuoteMeta(agyBlockEnd) + `\r?\n?`)

func isAgyHookActive(env EnvSnapshot) bool {
	for _, file := range terminalProfileFiles(env) {
		raw, err := os.ReadFile(file)
		if err == nil && strings.Contains(string(raw), agyBlockStart) {
			return true
		}
	}
	return false
}

func configureAgyHook(env EnvSnapshot, proxyURL string, enable bool) error {
	block := ""
	if enable {
		if env.GOOS == "windows" {
			block = fmt.Sprintf(`%s
function global:agy {
    $prev = @{}
    $vars = @{ HTTP_PROXY = '%s'; HTTPS_PROXY = '%s'; ALL_PROXY = '%s'; NO_PROXY = 'localhost,127.0.0.1,::1' }
    foreach ($k in $vars.Keys) { $prev[$k] = [Environment]::GetEnvironmentVariable($k, 'Process'); [Environment]::SetEnvironmentVariable($k, $vars[$k], 'Process') }
    try {
        $exe = Get-Command agy.exe, agy.cmd -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if (-not $exe) { throw 'Antigravity CLI (agy) not found.' }
        & $exe.Source @args
    } finally {
        foreach ($k in $prev.Keys) { [Environment]::SetEnvironmentVariable($k, $prev[$k], 'Process') }
    }
}
%s`, agyBlockStart, proxyURL, proxyURL, proxyURL, agyBlockEnd)
		} else {
			block = fmt.Sprintf(`%s
agy() {
    HTTP_PROXY=%q HTTPS_PROXY=%q ALL_PROXY=%q NO_PROXY="localhost,127.0.0.1,::1" command agy "$@"
}
%s`, agyBlockStart, proxyURL, proxyURL, proxyURL, agyBlockEnd)
		}
	}
	return updateMarkedFiles(terminalProfileFiles(env), agyBlockRe, block, enable)
}
