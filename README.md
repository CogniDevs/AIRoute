**English** | [Русский](README.ru.md)

<div align="center">
  <h1 style="border-bottom: none">AIRoute</h1>
  <p>Zero-RAM hosts routing, Smart DNS, and fail-closed local proxy gateway for AI services and IDEs — without a system-wide VPN.</p>
  <p>
    <a href="https://github.com/CogniDevs/AIRoute/releases"><img src="https://img.shields.io/badge/Download-Releases-0078D4?style=for-the-badge&logo=github" alt="Releases" /></a>
    <img src="https://img.shields.io/badge/Wails_v2-Go_%2B_Svelte-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Wails v2 Go + Svelte" />
    <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-2ea44f?style=for-the-badge" alt="MIT License" /></a>
  </p>
  <p>
    <a href="#overview">Overview</a> •
    <a href="#features">Features</a> •
    <a href="#installation">Installation</a> •
    <a href="#development--build">Build</a>
  </p>
</div>

## Overview

**AIRoute** (binary `air`) routes AI service and IDE traffic via atomic OS `hosts` updates, Smart DNS, and a local fail-closed proxy gateway without a system-wide VPN.

```mermaid
flowchart LR
  App["AI Agents & IDEs (Antigravity, Cursor, Claude, Codex)"] --> Mode{"Routing Mode"}
  Mode -->|"Smart Hosts (0 MB RAM)"| Hosts["Atomic OS hosts + Smart DNS (DoH/DoT/DoQ)"]
  Mode -->|"Proxy Shield (127.0.0.1:2080)"| Shield["Fail-Closed HTTP/SOCKS5 Gateway"]
  Hosts --> AI["Gemini / Claude / OpenAI / Cursor"]
  Shield --> AI
```

## Features

- **Zero-RAM Hosts Routing**: Manipulates system hosts entries directly within marked comment boundaries (`# === AIROUTE START ===`). When idle, consumes 0 MB RAM and 0% CPU.
- **AI Ecosystem Registries**: Pre-configured target profiles for:
  - **Google Gemini & Google AI Studio** (`gemini.google.com`, `aistudio.google.com`, `generativelanguage.googleapis.com`)
  - **Claude AI & Anthropic** (`claude.ai`, `api.anthropic.com`, `cdn.claude.ai`)
  - **ChatGPT & OpenAI** (`chatgpt.com`, `api.openai.com`, `oaistatic.com`)
  - **Antigravity IDE** (`cloudcode-pa.googleapis.com`, `aicode.googleapis.com`)
  - **Cursor IDE** (`cursor.com`, `api2.cursor.sh`)
- **Built-in Gateway Pool**: Includes Smart DNS providers:
  - `DNS-AI.RU` (Encrypted DoH/DoT/DoQ, GeoIP bypass)
  - `GeoHide`
  - `MagicDNS`
  - `Bezmezhau`
  - `Zapret`
- **Real-Time Latency Probing**: TLS handshake verification and RTT latency measuring against Google, Cloudflare, and OpenAI to filter captchas and stale proxies.
- **Proxy Shield (HTTP / HTTPS / SOCKS5 / SOCKS5H)**: Local gateway (`127.0.0.1:2080`, configurable port) with strict fail-closed protection (never falls back to direct RU IP if the upstream proxy drops). Supports shorthand proxy strings like `ip:port:user:pass` and `user:pass@ip:port`, plus built-in per-service proxy probing.
- **AI Agents & Kill-Switch**: Built-in discovery and per-app proxy routing for **Antigravity**, **Cursor**, **Codex CLI**, **Claude Code**, and **Claude Desktop**, with optional Windows Firewall outbound kill-switch.
- **Conflict Diagnostics**: Detects active TUN/VPN tunnels (including split `0.0.0.0/1 + 128.0.0.0/1` routes), foreign proxy env variables (`HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`), conflicting hosts entries, and FakeIP (`198.18.0.0/15`) responses.
- **Custom Resolvers**: Add and persist custom DoH (DNS-over-HTTPS) or standard UDP DNS endpoints.
- **Desktop UI**: Built with Wails v2, Go, Svelte, and TypeScript (dark theme, vector SVG icons).

## Using External Proxies & VPN Compatibility

- **Smart Hosts vs Proxy Shield**: **Smart Hosts** modifies the system `hosts` file and needs no background process, but a system-wide TUN VPN will override `hosts` routing. When using a VPN or needing a dedicated foreign IP (via HTTP/HTTPS/SOCKS5 proxy), use the **Proxy Shield** tab instead.
- **VPN Split Tunneling**: If a full-tunnel VPN is active on your machine, add `AIRoute.exe` / `airoute` (or your external proxy server IP) to the VPN client's **Bypass / Split Tunneling** list so `AIRoute` connects directly to your proxy without double-tunneling.

## Installation

### Windows (10 / 11)
- **Installer**: Download `AIRoute_Windows_Installer.exe` from [Releases](https://github.com/CogniDevs/AIRoute/releases) and run setup.
- **Portable**: Download and run `AIRoute_Windows_Portable.exe` directly.

### Linux (Ubuntu 22.04+ / Ubuntu 24.04+ / Debian 12+)
- **Ubuntu / Debian (.deb)**:
  ```bash
  sudo apt update
  sudo apt install ./AIRoute_Linux_amd64.deb
  ```
- **Portable Archive (.tar.gz)**:
  ```bash
  # Ensure runtime dependencies are installed:
  sudo apt install -y libgtk-3-0 libwebkit2gtk-4.1-0
  mkdir -p airoute && tar -xzf AIRoute_Linux_amd64.tar.gz -C airoute
  ./airoute/bin/airoute
  ```

## Development & Build

Requires Go 1.23+, Node.js 20+, and Wails CLI v2:

```bash
# Clone
git clone https://github.com/CogniDevs/AIRoute.git
cd AIRoute

# Install frontend dependencies
cd frontend && npm install && cd ..

# Live dev with hot-reload
wails dev

# Production build
wails build -platform windows/amd64
```

## License

MIT License (c) 2026 CogniDevs.
