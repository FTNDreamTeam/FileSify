package config

import (
	"os"
	"strconv"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient"
)

type Config struct {
	STORAGE_PORT         string
	MINIO_ROOT_USER      string
	MINIO_ROOT_PASSWORD  string
	SILO_ENDPOINT        string
	USER_SERVICE_PORT    string
	SHARING_PORT         string
	NOTIFICATION_PORT    string
	ES_ADDRESS           string
	METADATA_URI         string
	META_DB              string
	ENABLE_TLS           bool
	TLS_CERT_PATH        string
	TLS_KEY_PATH         string
	TLS_CA_PATH          string
	CB_MAX_REQUESTS      uint32
	CB_INTERVAL          time.Duration
	CB_TIMEOUT           time.Duration
	CB_FAILURE_THRESHOLD uint32
}

func LoadConfigs() Config {
	enable_tls, err := strconv.ParseBool(os.Getenv("ENABLE_TLS"))
	if err != nil {
		enable_tls = false
	}

	CB_MAX_REQUESTS,
		CB_INTERVAL,
		CB_TIMEOUT,
		CB_FAILURE_THRESHOLD := rpcclient.BreakerSettingsFromEnv()

	return Config{
		STORAGE_PORT:         os.Getenv("STORAGE_PORT"),
		MINIO_ROOT_USER:      os.Getenv("MINIO_ROOT_USER"),
		MINIO_ROOT_PASSWORD:  os.Getenv("MINIO_ROOT_PASSWORD"),
		SILO_ENDPOINT:        os.Getenv("SILO_ENDPOINT"),
		USER_SERVICE_PORT:    os.Getenv("USER_SERVICE_PORT"),
		SHARING_PORT:         os.Getenv("SHARING_PORT"),
		NOTIFICATION_PORT:    os.Getenv("NOTIFICATION_PORT"),
		ES_ADDRESS:           os.Getenv("ES_ADDRESS"),
		METADATA_URI:         os.Getenv("METADATA_URI"),
		META_DB:              os.Getenv("META_DB"),
		ENABLE_TLS:           enable_tls,
		TLS_CERT_PATH:        os.Getenv("TLS_CERT_PATH"),
		TLS_KEY_PATH:         os.Getenv("TLS_KEY_PATH"),
		TLS_CA_PATH:          os.Getenv("TLS_CA_PATH"),
		CB_MAX_REQUESTS:      CB_MAX_REQUESTS,
		CB_INTERVAL:          CB_INTERVAL,
		CB_TIMEOUT:           CB_TIMEOUT,
		CB_FAILURE_THRESHOLD: CB_FAILURE_THRESHOLD,
	}
}
