package config

import (
	"os"
	"rpcclient"
	"strconv"
	"time"
)

type Config struct {
	PORT                 string
	CASSANDRA_HOST       string
	KEYSPACE             string
	USER_SERVICE_PORT    string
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
	port := os.Getenv("PORT")
	if port == "" {
		port = "8084"
	}
	host := os.Getenv("CASSANDRA_HOSTS")
	if host == "" {
		host = "cassandra"
	}
	userPort := os.Getenv("USER_SERVICE_PORT")
	if userPort == "" {
		userPort = "8082" // Default user service port
	}

	enable_tls, err := strconv.ParseBool(os.Getenv("ENABLE_TLS"))
	if err != nil {
		enable_tls = false
	}

	CB_MAX_REQUESTS, CB_INTERVAL, CB_TIMEOUT, CB_FAILURE_THRESHOLD := rpcclient.BreakerSettingsFromEnv()

	return Config{
		PORT:                 port,
		CASSANDRA_HOST:       host,
		KEYSPACE:             "filesify",
		USER_SERVICE_PORT:    userPort,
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
