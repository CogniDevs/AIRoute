package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load(missing) error = %v", err)
	}
	want := Settings{
		GatewayHost:      DefaultGatewayHost,
		LocalProxyPort:   DefaultLocalProxyPort,
		UpstreamStrategy: DefaultUpstreamStrategy,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load(missing) = %+v, want %+v", got, want)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	in := Settings{
		GatewayHost:      "::1",
		LocalProxyPort:   19090,
		UpstreamProxies:  []string{"socks5h://1.2.3.4:1080", "http://5.6.7.8:8080"},
		UpstreamStrategy: "lha",
	}
	if err := Save(path, in); err != nil {
		t.Fatalf("Save error = %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load error = %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("Load(Save) = %+v, want %+v", got, in)
	}
}
