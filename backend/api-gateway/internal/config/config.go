package config

import (
	"log"
	"os"
	"pkg/rpcclient"
	"strconv"
	"time"
)

type Config struct {
	USER_SERVICE_PORT    string
	GATEWAY_PORT         string
	STORAGE_PORT         string
	NOTIFICATION_PORT    string
	SHARING_PORT         string
	ENABLE_TLS           bool
	TLS_CERT_PATH        string
	TLS_KEY_PATH         string
	TLS_CA_PATH          string
	CB_MAX_REQUESTS      uint32
	CB_INTERVAL          time.Duration
	CB_TIMEOUT           time.Duration
	CB_FAILURE_THRESHOLD uint32
	RETRY_MAX            uint
	RETRY_BACKOFF        time.Duration
	HTTP_TIMEOUT         time.Duration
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

	RETRY_MAX, err := strconv.Atoi(os.Getenv("RETRY_MAX"))
	if err != nil {
		log.Printf("Failed to parse RETRY_MAX: %v", err)
	}
	if RETRY_MAX < 0 {
		RETRY_MAX = 0
	}

	RETRY_BACKOFF, err := time.ParseDuration(os.Getenv("RETRY_BACKOFF"))
	if err != nil {
		log.Printf("Failed to parse RETRY_BACKOFF: %v", err)
	}

	httpTimeoutSec := 15
	if val := os.Getenv("HTTP_TIMEOUT_SEC"); val != "" {
		parsed, err := strconv.Atoi(val)
		if err != nil {
			log.Printf("Failed to parse HTTP_TIMEOUT_SEC: %v", err)
		} else {
			httpTimeoutSec = parsed
		}
	}
	HTTP_TIMEOUT := time.Duration(httpTimeoutSec) * time.Second

	return Config{
		USER_SERVICE_PORT:    os.Getenv("USER_SERVICE_PORT"),
		GATEWAY_PORT:         os.Getenv("GATEWAY_PORT"),
		STORAGE_PORT:         os.Getenv("STORAGE_PORT"),
		NOTIFICATION_PORT:    os.Getenv("NOTIFICATION_PORT"),
		SHARING_PORT:         os.Getenv("SHARING_PORT"),
		ENABLE_TLS:           enable_tls,
		TLS_CERT_PATH:        os.Getenv("TLS_CERT_PATH"),
		TLS_KEY_PATH:         os.Getenv("TLS_KEY_PATH"),
		TLS_CA_PATH:          os.Getenv("TLS_CA_PATH"),
		CB_MAX_REQUESTS:      CB_MAX_REQUESTS,
		CB_INTERVAL:          CB_INTERVAL,
		CB_TIMEOUT:           CB_TIMEOUT,
		CB_FAILURE_THRESHOLD: CB_FAILURE_THRESHOLD,
		RETRY_MAX:            uint(RETRY_MAX),
		RETRY_BACKOFF:        RETRY_BACKOFF,
		HTTP_TIMEOUT:         HTTP_TIMEOUT,
	}
}
