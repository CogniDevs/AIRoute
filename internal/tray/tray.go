package tray

import (
	"fmt"
	"sync"
)

const (
	menuIDShow        = 1
	menuIDToggleProxy = 2
	menuIDSeparator   = 3
	menuIDQuit        = 4
)

// Callbacks defines actions triggered from the system tray icon and menu.
type Callbacks struct {
	OnShowWindow  func()
	OnToggleProxy func()
	OnQuit        func()
}

// Manager controls the cross-platform system tray icon.
type Manager struct {
	cb       Callbacks
	icoBytes []byte
	pngBytes []byte

	lifecycleMu  sync.Mutex
	mu           sync.RWMutex
	available    bool
	started      bool
	stopped      bool
	proxyRunning bool
	proxyAddr    string

	platform platformTray
}

// New creates a new tray Manager.
func New(cb Callbacks, icoBytes, pngBytes []byte) *Manager {
	return &Manager{
		cb:       cb,
		icoBytes: icoBytes,
		pngBytes: pngBytes,
	}
}

// Start initializes and displays the system tray icon if supported by the current session.
// It returns true if the tray is active, or false if unavailable (e.g. Wayland without SNI).
// Start never panics or crashes the application.
func (m *Manager) Start() bool {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	if m.started || m.stopped {
		avail := m.available
		m.mu.Unlock()
		return avail
	}
	m.started = true
	m.mu.Unlock()

	ok := m.startPlatform()

	m.mu.Lock()
	m.available = ok
	m.mu.Unlock()
	return ok
}

// IsAvailable reports whether the system tray icon was initialized successfully.
func (m *Manager) IsAvailable() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.available && !m.stopped
}

// UpdateProxyStatus updates the tray menu label and tooltip for the current proxy state.
func (m *Manager) UpdateProxyStatus(running bool, addr string) {
	m.mu.Lock()
	m.proxyRunning = running
	m.proxyAddr = addr
	avail := m.available && !m.stopped
	m.mu.Unlock()

	if avail {
		m.updatePlatform(running, addr)
	}
}

// Stop removes the system tray icon and releases platform resources.
func (m *Manager) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	m.stopped = true
	avail := m.available
	m.available = false
	m.mu.Unlock()

	if avail {
		m.stopPlatform()
	}
}

func (m *Manager) currentProxyState() (bool, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.proxyRunning, m.proxyAddr
}

func (m *Manager) triggerShowWindow() {
	if m.cb.OnShowWindow != nil {
		go m.cb.OnShowWindow()
	}
}

func (m *Manager) triggerToggleProxy() {
	if m.cb.OnToggleProxy != nil {
		go m.cb.OnToggleProxy()
	}
}

func (m *Manager) triggerQuit() {
	if m.cb.OnQuit != nil {
		go m.cb.OnQuit()
	}
}

// FormatProxyMenuLabel returns the tray menu label for the proxy toggle item.
func FormatProxyMenuLabel(running bool, addr string) string {
	if running {
		if addr != "" {
			return fmt.Sprintf("Proxy: ON (%s)", addr)
		}
		return "Proxy: ON"
	}
	return "Proxy: OFF"
}

// FormatTooltip returns the tray icon tooltip text.
func FormatTooltip(running bool, addr string) string {
	if running {
		if addr != "" {
			return fmt.Sprintf("AIRoute — Proxy ON (%s)", addr)
		}
		return "AIRoute — Proxy ON"
	}
	return "AIRoute"
}
