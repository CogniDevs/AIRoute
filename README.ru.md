[English](README.md) | **Русский**

# AIRoute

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
