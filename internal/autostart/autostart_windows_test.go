//go:build windows

package autostart

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

type mockRegStore struct {
	values map[string]string
}

func (m *mockRegStore) GetStringValue(name string) (string, uint32, error) {
	v, ok := m.values[name]
	if !ok {
		return "", 0, registry.ErrNotExist
	}
	return v, registry.SZ, nil
}

func (m *mockRegStore) SetStringValue(name, value string) error {
	if m.values == nil {
		m.values = make(map[string]string)
	}
	m.values[name] = value
	return nil
}

func (m *mockRegStore) DeleteValue(name string) error {
	if _, ok := m.values[name]; !ok {
		return registry.ErrNotExist
	}
	delete(m.values, name)
	return nil
}

func TestWindowsRegistryAutostart(t *testing.T) {
	store := &mockRegStore{values: make(map[string]string)}

	enabled, err := isEnabledWithStore(store)
	if err != nil {
		t.Fatalf("isEnabledWithStore failed: %v", err)
	}
	if enabled {
		t.Fatalf("expected disabled initially")
	}

	exe := `C:\Users\Test\AIRoute\airoute.exe`
	if err := setEnabledWithStore(store, exe, true); err != nil {
		t.Fatalf("setEnabledWithStore(true) failed: %v", err)
	}

	enabled, err = isEnabledWithStore(store)
	if err != nil {
		t.Fatalf("isEnabledWithStore after enable failed: %v", err)
	}
	if !enabled {
		t.Fatalf("expected enabled")
	}

	want := `"C:\Users\Test\AIRoute\airoute.exe" --minimized`
	if got := store.values[AppName]; got != want {
		t.Fatalf("registry value = %q, want %q", got, want)
	}

	if err := setEnabledWithStore(store, "", false); err != nil {
		t.Fatalf("setEnabledWithStore(false) failed: %v", err)
	}
	// Idempotent disable when key does not exist
	if err := setEnabledWithStore(store, "", false); err != nil {
		t.Fatalf("second setEnabledWithStore(false) failed: %v", err)
	}

	enabled, err = isEnabledWithStore(store)
	if err != nil {
		t.Fatalf("isEnabledWithStore after disable failed: %v", err)
	}
	if enabled {
		t.Fatalf("expected disabled after delete")
	}
}
