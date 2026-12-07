# AGENTS.md — AIRoute

## Overview
Multi-service Smart Hosts patcher and fail-closed local proxy gateway (`127.0.0.1:2080`) for AI services and IDEs, built with Wails v2 (`Go 1.23`) and Svelte (`TypeScript`, `Vite`).

## Repository Layout
- `main.go`, `app.go` — Wails v2 application lifecycle and Go-to-JS bindings.
- `internal/hosts/` — atomic OS `hosts` manipulation (`# === AIROUTE START ===` markers).
- `internal/proxy/` — fail-closed local HTTP/HTTPS/SOCKS5 gateway (`127.0.0.1:2080`).
- `internal/providers/`, `internal/probe/` — Smart DNS pools and TLS/RTT latency probing.
- `internal/apps/`, `internal/diagnostics/` — AI client discovery, Windows Firewall kill-switch, and VPN/TUN/FakeIP conflict detection.
- `internal/singleinstance/`, `internal/tray/`, `internal/autostart/` — single-instance lock + IPC, system tray, and OS autostart.
- `frontend/` — Svelte + TypeScript + Vite UI.

## Commands
- Go tests: `go test ./...`
- Frontend check: `cd frontend && npm run check`
- Frontend build: `cd frontend && npm run build`
- Wails dev/build: `wails dev` / `wails build`

## Engineering Rules
- **Fail-closed proxy**: Never fall back to direct connections when Proxy Shield upstream fails.
- **Credential redaction**: Never log or persist raw upstream proxy credentials in diagnostics or UI state.
- **No script hosts**: Shipped code (`internal/autostart/`, `internal/apps/`, NSIS) must not invoke script hosts (`powershell.exe`, `cmd.exe /c`, `sh -c`, `wscript`) — use native OS APIs or direct `exec.Command` argv calls.
- **Guards say why & test rigor**: Document the OS quirk or regression behind every network/lock guard (`FakeIP`, `LockFileEx`, DPI stubs); verify bug-fix tests fail with the fix reverted.
- **UI tokens & a11y**: Avoid hardcoded pixel/color literals in `frontend/` outside theme tokens; ensure `Esc` closes popovers/modals and restores focus.
- **Commit discipline**: English Conventional Commits (`feat(scope): ...`, `fix(scope): ...`, `docs(scope): ...`). Zero emojis in commits, code, and docs.

## Tooling & MCP
- **CLI-first**: Verify changes with `go test ./...` and `cd frontend && npm run check`.
- **Proactive MCP offer**: For `wails v2`, `Svelte`, or OS-specific Go APIs, use `Context7` if connected or proactively offer connecting it. For live UI/DOM layout or WebView issues, proactively offer Playwright / Chrome DevTools MCP (or a built-in browser agent) instead of blind code reading.
