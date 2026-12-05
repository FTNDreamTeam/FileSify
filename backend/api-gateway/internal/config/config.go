package config

import (
	"os"
	"strconv"
)

type Config struct {
	USER_SERVICE_PORT string
	GATEWAY_PORT      string
	STORAGE_PORT      string
	NOTIFICATION_PORT string
	ENABLE_TLS        bool
	TLS_CERT_PATH     string
	TLS_KEY_PATH      string
	TLS_CA_PATH       string
}

func LoadConfigs() Config {
	enable_tls, err := strconv.ParseBool(os.Getenv("ENABLE_TLS"))
	if err != nil {
		enable_tls = false
	}
	return Config{
		USER_SERVICE_PORT: os.Getenv("USER_SERVICE_PORT"),
		GATEWAY_PORT:      os.Getenv("GATEWAY_PORT"),
		STORAGE_PORT:      os.Getenv("STORAGE_PORT"),
		NOTIFICATION_PORT: os.Getenv("NOTIFICATION_PORT"),
		ENABLE_TLS:        enable_tls,
		TLS_CERT_PATH:     os.Getenv("TLS_CERT_PATH"),
		TLS_KEY_PATH:      os.Getenv("TLS_KEY_PATH"),
		TLS_CA_PATH:       os.Getenv("TLS_CA_PATH"),
	}
}
