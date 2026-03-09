package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_Valid(t *testing.T) {
	data := `{
		"servers": [{
			"name": "Test",
			"port": 25565,
			"target": "127.0.0.1:9999",
			"tcp": true
		}]
	}`

	path := writeTemp(t, data)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Servers) != 1 {
		t.Fatalf("expected 1 server, got %d", len(cfg.Servers))
	}
	if cfg.Servers[0].Name != "Test" {
		t.Fatalf("expected name 'Test', got %q", cfg.Servers[0].Name)
	}
}

func TestLoad_NoServers(t *testing.T) {
	path := writeTemp(t, `{"servers": []}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty servers")
	}
}

func TestLoad_DuplicateName(t *testing.T) {
	data := `{"servers": [
		{"name": "A", "port": 10001, "target": "1.2.3.4:1", "tcp": true},
		{"name": "A", "port": 10002, "target": "1.2.3.4:2", "tcp": true}
	]}`
	path := writeTemp(t, data)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate name")
	}
}

func TestLoad_DuplicatePort(t *testing.T) {
	data := `{"servers": [
		{"name": "A", "port": 10001, "target": "1.2.3.4:1", "tcp": true},
		{"name": "B", "port": 10001, "target": "1.2.3.4:2", "tcp": true}
	]}`
	path := writeTemp(t, data)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate port")
	}
}

func TestLoad_NoProtocol(t *testing.T) {
	data := `{"servers": [{"name": "A", "port": 10001, "target": "1.2.3.4:1"}]}`
	path := writeTemp(t, data)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error when neither tcp nor udp is set")
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	data := `{"servers": [{"name": "A", "port": 99999, "target": "1.2.3.4:1", "tcp": true}]}`
	path := writeTemp(t, data)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid port")
	}
}

func TestLoad_InvalidTarget(t *testing.T) {
	data := `{"servers": [{"name": "A", "port": 10001, "target": "not-a-host-port", "tcp": true}]}`
	path := writeTemp(t, data)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid target format")
	}
}

func TestLoad_DefaultStatsFile(t *testing.T) {
	data := `{"servers": [{"name": "A", "port": 10001, "target": "127.0.0.1:9999", "tcp": true}]}`
	path := writeTemp(t, data)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.StatsFile == "" {
		t.Fatal("expected default stats_file to be set")
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}
