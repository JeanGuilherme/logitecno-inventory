package main

import (
	"bufio"
	"os"
	"strings"
)

type Config struct {
	WebhookURL   string
	LoteID       string
	IDFornecedor string
	ForceOffline bool
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// loadConfig le config.env do pendrive. Formato KEY=VALUE, uma por linha.
func loadConfig() Config {
	cfg := Config{
		WebhookURL:   os.Getenv("LOGITECNO_WEBHOOK_URL"),
		LoteID:       os.Getenv("LOGITECNO_LOTE"),
		IDFornecedor: os.Getenv("LOGITECNO_ID_FORNECEDOR"),
		ForceOffline: os.Getenv("LOGITECNO_OFFLINE") == "1",
	}

	path := envOr("LOGITECNO_CONFIG", "/mnt/config.env")
	f, err := os.Open(path)
	if err != nil {
		return cfg
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(strings.Trim(parts[1], `"'`))

		switch key {
		case "WEBHOOK_URL":
			if cfg.WebhookURL == "" {
				cfg.WebhookURL = val
			}
		case "LOTE":
			if cfg.LoteID == "" {
				cfg.LoteID = val
			}
		case "ID_FORNECEDOR":
			if cfg.IDFornecedor == "" {
				cfg.IDFornecedor = val
			}
		case "OFFLINE":
			if val == "1" {
				cfg.ForceOffline = true
			}
		}
	}
	return cfg
}