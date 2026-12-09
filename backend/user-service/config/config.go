package config

import (
	"os"
	"strconv"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient"
)

type Config struct {
	PORT                 string
	SMTP_PORT            string
	MAIL_PORT            string
	NODE_ENV             string
	MONGO_URI            string
	JWT_SECRET           string
	REDIS_PORT           string
	HMAC_SERCRET         string
	STORAGE_PORT         string
	USER_PORT            string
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
		PORT:                 os.Getenv("PORT"),
		SMTP_PORT:            os.Getenv("SMTP_PORT"),
		MAIL_PORT:            os.Getenv("MAIL_PORT"),
		NODE_ENV:             os.Getenv("NODE_ENV"),
		MONGO_URI:            os.Getenv("MONGO_URI"),
		JWT_SECRET:           os.Getenv("JWT_SECRET"),
		REDIS_PORT:           os.Getenv("REDIS_PORT"),
		HMAC_SERCRET:         os.Getenv("HMAC_SERCRET"),
		STORAGE_PORT:         os.Getenv("STORAGE_PORT"),
		USER_PORT:            os.Getenv("USER_PORT"),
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
