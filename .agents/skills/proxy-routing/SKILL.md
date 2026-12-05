---
name: proxy-routing
description: Invariants and verification checklist for AIRoute changes covering fail-closed Proxy Shield, atomic hosts, diagnostics, and Wails/Svelte UI.
---

# AIRoute Engineering Checklist

1. **Fail-closed invariant**: `internal/proxy/` must never fall back to direct egress if the upstream proxy drops or fails TLS/handshake checks.
2. **Atomic hosts boundaries**: Only modify lines inside `# === AIROUTE START ===` markers in `internal/hosts/`; preserve user entries outside markers.
3. **Cross-OS & single-instance**: Keep Windows (`Shell_NotifyIconW`, Firewall kill-switch) and Linux (D-Bus SNI, XDG autostart) paths compiling cleanly without breaking `internal/singleinstance/`.
4. **Redaction**: Mask `user:pass` in proxy URLs before returning diagnostics or probe errors to `frontend/`.
5. **Verification**:
   ```powershell
   go test ./...
   cd frontend; npm run check
   ```
