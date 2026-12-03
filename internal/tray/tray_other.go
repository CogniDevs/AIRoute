//go:build !windows && !linux

package tray

type platformTray struct{}

func (m *Manager) startPlatform() bool {
	return false
}

func (m *Manager) updatePlatform(running bool, addr string) {}

func (m *Manager) stopPlatform() {}
