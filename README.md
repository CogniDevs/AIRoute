# AIRoute

<details open>
<summary><b>English</b></summary>

## Overview

**AIRoute** (binary `air`) decouples network routing from heavy background proxy daemons. It operates at the operating system hosts level with atomic updates and automated DNS cache flushing, providing instant direct connectivity to blocked or rate-limited AI endpoints.

## Features

- **Zero-RAM Hosts Routing**: Manipulates system hosts entries directly within marked comment boundaries (`# === AIROUTE START ===`). When idle, consumes 0 MB RAM and 0% CPU.
- **AI Ecosystem Registries**: Pre-configured target profiles for:
  - **Google Gemini & Google AI Studio** (`gemini.google.com`, `aistudio.google.com`, `generativelanguage.googleapis.com`)
  - **Claude AI & Anthropic** (`claude.ai`, `api.anthropic.com`, `cdn.claude.ai`)
  - **ChatGPT & OpenAI** (`chatgpt.com`, `api.openai.com`, `oaistatic.com`)
  - **Antigravity IDE** (`cloudcode-pa.googleapis.com`, `aicode.googleapis.com`)
  - **Cursor IDE** (`cursor.com`, `api2.cursor.sh`)
- **Built-in Gateway Pool**: Includes verified, low-latency Smart DNS providers:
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
- **Modern Minimalist Desktop UI**: Built with Wails v2, Go, Svelte, and TypeScript. Dark theme, zero horizontal overflow, and vector SVG iconography.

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
</details>

<details>
<summary><b>Русский</b></summary>

## Обзор

**AIRoute** — универсальный легковесный Smart DNS и hosts-маршрутизатор для прямого доступа к зарубежным нейросетям (Google Gemini, Claude AI, ChatGPT, Antigravity IDE, Cursor) без использования VPN, сторонних прокси-клиентов и фоновых служб.

## Возможности

- **Маршрутизация без фоновых служб (Zero-RAM)**: управление системным файлом hosts с атомарным обновлением внутри изолированных маркеров (`# === AIROUTE START ===`). В пассивном режиме утилита потребляет 0 МБ RAM.
- **Готовые профили экосистем**:
  - **Google Gemini и AI Studio** (`gemini.google.com`, `aistudio.google.com`)
  - **Claude AI и Anthropic API** (`claude.ai`, `api.anthropic.com`)
  - **ChatGPT и OpenAI API** (`chatgpt.com`, `api.openai.com`)
  - **Antigravity IDE** (`cloudcode-pa.googleapis.com`, `aicode.googleapis.com`)
  - **Cursor IDE** (`cursor.com`, `api2.cursor.sh`)
- **Проверенный пул шлюзов**: интеграция с DNS-AI.RU, GeoHide, MagicDNS, Bezmezhau и Zapret с автоматическим замером задержки (RTT / пинг).
- **Валидация TLS**: проверка подлинности сертификатов Google, Cloudflare и OpenAI с фильтрацией капчи и заглушек.
- **Прокси-щит (HTTP / HTTPS / SOCKS5 / SOCKS5H)**: локальный шлюз (`127.0.0.1:2080`, с выбором порта) со строгой защитой **fail-closed** (при падении внешнего прокси трафик не уходит напрямую с реальным IP). Поддерживает ввод в формате `ip:port:user:pass`, `user:pass@ip:port` и полные URL, а также проверку прокси по каждому AI-сервису.
- **AI-агенты и Kill-Switch**: автообнаружение и привязка прокси для **Antigravity**, **Cursor**, **Codex CLI**, **Claude Code** и **Claude Desktop** + опциональный Kill-Switch через брандмауэр Windows.
- **Диагностика конфликтов**: проверка активных VPN/TUN-туннелей (включая split-маршруты `0.0.0.0/1 + 128.0.0.0/1`), сторонних переменных прокси (`HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`), посторонних записей в `hosts` и фильтрация FakeIP (`198.18.0.0/15`).
- **Пользовательские DNS**: поддержка добавления и сохранения собственных DoH (DNS-over-HTTPS) и стандартных DNS-серверов.
- **Минималистичный темный интерфейс**: быстрое включение в один клик, нативные векторные иконки и разделение режимов по вкладкам.

## Использование внешних прокси и совместимость с VPN

- **Smart Hosts или Прокси-щит**: режим **Smart Hosts** меняет только файл `hosts` и не требует фонового процесса, однако системный VPN в режиме туннеля (TUN) перекрывает правила `hosts`. Если вы пользуетесь VPN или хотите пускать AI-агентов через собственный зарубежный прокси (HTTP/HTTPS/SOCKS5), используйте вкладку **Прокси-щит** (она работает изолированно от `hosts`).
- **Исключения в VPN (Split Tunneling)**: если на компьютере включён системный VPN на весь трафик, добавьте `AIRoute.exe` / `airoute` (или IP-адрес вашего внешнего прокси) в список исключений (Bypass / Direct) вашего VPN-клиента, чтобы соединение до прокси шло напрямую без двойного туннеля.

## Установка

### Windows (10 / 11)
- **Установщик**: скачайте `AIRoute_Windows_Installer.exe` из раздела [Releases](https://github.com/CogniDevs/AIRoute/releases) и следуйте указаниям мастера.
- **Портативная версия**: скачайте и запустите `AIRoute_Windows_Portable.exe` без установки.

### Linux (Ubuntu 22.04+ / Ubuntu 24.04+ / Debian 12+)
- **Ubuntu / Debian (.deb)**:
  ```bash
  sudo apt update
  sudo apt install ./AIRoute_Linux_amd64.deb
  ```
- **Портативный архив (.tar.gz)**:
  ```bash
  # Установка рантайм-зависимостей WebKit и GTK:
  sudo apt install -y libgtk-3-0 libwebkit2gtk-4.1-0
  mkdir -p airoute && tar -xzf AIRoute_Linux_amd64.tar.gz -C airoute
  ./airoute/bin/airoute
  ```

## Сборка из исходников

Требуются Go 1.23+, Node.js 20+ и Wails CLI v2:

```bash
# Клонирование
git clone https://github.com/CogniDevs/AIRoute.git
cd AIRoute

# Установка зависимостей интерфейса
cd frontend && npm install && cd ..

# Режим разработки
wails dev

# Релизная сборка
wails build -platform windows/amd64
```

## Лицензия

MIT License (c) 2026 CogniDevs.
</details>
