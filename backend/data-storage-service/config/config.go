package config

import (
	"os"
	"strconv"
)

type Config struct {
	STORAGE_PORT        string
	MINIO_ROOT_USER     string
	MINIO_ROOT_PASSWORD string
	SILO_ENDPOINT       string
	USER_SERVICE_PORT   string
	METADATA_URI        string
	META_DB             string
	ENABLE_TLS          bool
	TLS_CERT_PATH       string
	TLS_KEY_PATH        string
	TLS_CA_PATH         string
}

func LoadConfigs() Config {
	enable_tls, err := strconv.ParseBool(os.Getenv("ENABLE_TLS"))
	if err != nil {
		enable_tls = false
	}
	return Config{
		STORAGE_PORT:        os.Getenv("STORAGE_PORT"),
		MINIO_ROOT_USER:     os.Getenv("MINIO_ROOT_USER"),
		MINIO_ROOT_PASSWORD: os.Getenv("MINIO_ROOT_PASSWORD"),
		SILO_ENDPOINT:       os.Getenv("SILO_ENDPOINT"),
		USER_SERVICE_PORT:   os.Getenv("USER_SERVICE_PORT"),
		METADATA_URI:        os.Getenv("METADATA_URI"),
		META_DB:             os.Getenv("META_DB"),
		ENABLE_TLS:          enable_tls,
		TLS_CERT_PATH:       os.Getenv("TLS_CERT_PATH"),
		TLS_KEY_PATH:        os.Getenv("TLS_KEY_PATH"),
		TLS_CA_PATH:         os.Getenv("TLS_CA_PATH"),
	}
}
