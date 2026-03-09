package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
)

type Config struct {
	LogFile   string   `json:"log_file"`
	StatsFile string   `json:"stats_file"`
	Telegram  Telegram `json:"telegram"`
	Servers   []Server `json:"servers"`
}

type Telegram struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
	ChatID  string `json:"chat_id"`
}

type Server struct {
	Name           string `json:"name"`
	Port           int    `json:"port"`
	Target         string `json:"target"`
	TCP            bool   `json:"tcp"`
	UDP            bool   `json:"udp"`
	MaxConnections int    `json:"max_connections"`
	HealthCheck    bool   `json:"health_check"`
	ProxyProtocol  bool   `json:"proxy_protocol"`
}

// Load reads and validates the configuration file at the given path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if cfg.StatsFile == "" {
		cfg.StatsFile = "/var/lib/mcproxy/stats.json"
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

func (c *Config) validate() error {
	if len(c.Servers) == 0 {
		return errors.New("at least one server is required")
	}

	names := make(map[string]struct{}, len(c.Servers))
	ports := make(map[int]struct{}, len(c.Servers))

	for i, s := range c.Servers {
		if s.Name == "" {
			return fmt.Errorf("server[%d]: name is required", i)
		}
		if s.Port <= 0 || s.Port > 65535 {
			return fmt.Errorf("server[%d] %q: invalid port %d", i, s.Name, s.Port)
		}
		if s.Target == "" {
			return fmt.Errorf("server[%d] %q: target is required", i, s.Name)
		}
		if _, _, err := net.SplitHostPort(s.Target); err != nil {
			return fmt.Errorf("server[%d] %q: invalid target %q: %w", i, s.Name, s.Target, err)
		}
		if !s.TCP && !s.UDP {
			return fmt.Errorf("server[%d] %q: at least one of tcp/udp must be enabled", i, s.Name)
		}
		if _, dup := names[s.Name]; dup {
			return fmt.Errorf("server[%d]: duplicate name %q", i, s.Name)
		}
		names[s.Name] = struct{}{}
		if _, dup := ports[s.Port]; dup {
			return fmt.Errorf("server[%d] %q: duplicate port %d", i, s.Name, s.Port)
		}
		ports[s.Port] = struct{}{}
	}

	if c.Telegram.Enabled {
		if c.Telegram.Token == "" {
			return errors.New("telegram: token is required when enabled")
		}
		if c.Telegram.ChatID == "" {
			return errors.New("telegram: chat_id is required when enabled")
		}
	}

	return nil
}
