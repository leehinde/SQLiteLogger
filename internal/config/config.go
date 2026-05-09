package config

import "flag"

type Config struct {
	DBPath        string
	ListenAddr    string
	APIKey        string
	RetentionDays int
}

func Parse() Config {
	cfg := Config{}
	flag.StringVar(&cfg.DBPath, "db", "./logs.sqlite", "SQLite database path")
	flag.StringVar(&cfg.ListenAddr, "listen", "127.0.0.1:8787", "HTTP listen address")
	flag.StringVar(&cfg.APIKey, "api-key", "", "optional API key required in X-Log-API-Key")
	flag.IntVar(&cfg.RetentionDays, "retention-days", 30, "number of days of logs to retain; set 0 to disable")
	flag.Parse()

	if cfg.RetentionDays < 0 {
		cfg.RetentionDays = 0
	}
	return cfg
}
