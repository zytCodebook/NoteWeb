package config

import (
	"bytes"
	"errors"
	"os"

	"github.com/pelletier/go-toml/v2"
)

const (
	ModeLocal     = "local"
	DefaultPort   = 8080
	ConfigPathEnv = "DEVKNOWLEDGE_CONFIG"
	MySQLDSNEnv   = "DEVKNOWLEDGE_MYSQL_DSN"
)

type Config struct {
	Mode   string `toml:"mode"`
	Server struct {
		Port int `toml:"port"`
	} `toml:"server"`
	MySQL struct {
		DSN string `toml:"dsn"`
	} `toml:"mysql"`
}

func Load() (Config, error) {
	cfg := Config{Mode: ModeLocal}
	cfg.Server.Port = DefaultPort

	if path := os.Getenv(ConfigPathEnv); path != "" {
		body, err := os.ReadFile(path)
		if err != nil {
			return Config{}, errors.New("cannot read startup configuration; check DEVKNOWLEDGE_CONFIG")
		}
		if err := toml.NewDecoder(bytes.NewReader(body)).DisallowUnknownFields().Decode(&cfg); err != nil {
			return Config{}, errors.New("invalid startup configuration; check the TOML fields and value types")
		}
	}
	if mode := os.Getenv("MODE"); mode != "" {
		cfg.Mode = mode
	}
	if dsn, ok := os.LookupEnv(MySQLDSNEnv); ok {
		cfg.MySQL.DSN = dsn
	}
	switch cfg.Mode {
	case ModeLocal:
	case "cloud":
		return Config{}, errors.New("cloud mode is unsupported in this build")
	default:
		return Config{}, errors.New("invalid mode; select local")
	}
	if cfg.Server.Port < 0 || cfg.Server.Port > 65535 {
		return Config{}, errors.New("invalid server.port; use a port from 0 through 65535")
	}
	return cfg, nil
}
