package config

import (
	"os"
	"strconv"
)

type Config struct {
	SMTP_HOST     string
	SMTP_PORT     string
	SMTP_FROM     string
	SMTP_USER     string
	SMTP_PASS     string
	PORT          string
	ENABLE_TLS    bool
	TLS_CERT_PATH string
	TLS_KEY_PATH  string
	TLS_CA_PATH   string
}

func LoadConfigs() Config {
	enable_tls, err := strconv.ParseBool(os.Getenv("ENABLE_TLS"))
	if err != nil {
		enable_tls = false
	}
	return Config{
		SMTP_HOST:     os.Getenv("SMTP_HOST"),
		SMTP_PORT:     os.Getenv("SMTP_PORT"),
		SMTP_FROM:     os.Getenv("SMTP_FROM"),
		SMTP_USER:     os.Getenv("SMTP_USER"),
		SMTP_PASS:     os.Getenv("SMTP_PASS"),
		PORT:          os.Getenv("PORT"),
		ENABLE_TLS:    enable_tls,
		TLS_CERT_PATH: os.Getenv("TLS_CERT_PATH"),
		TLS_KEY_PATH:  os.Getenv("TLS_KEY_PATH"),
		TLS_CA_PATH:   os.Getenv("TLS_CA_PATH"),
	}
}
