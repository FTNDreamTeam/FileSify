package config

import (
	"log"
	"os"
)

type Config struct {
	Port              string
	Neo4jURI          string
	Neo4jUser         string
	Neo4jPass         string
	UserServiceTarget string
	EnableTLS         bool
	TLSCert           string
	TLSKey            string
	TLSCA             string
}

func Load() Config {
	return Config{
		Port:              getEnv("SHARING_PORT", "8089"),
		Neo4jURI:          getEnv("NEO4J_URI", "bolt://neo4j:7687"),
		Neo4jUser:         getEnv("NEO4J_USER", "neo4j"),
		Neo4jPass:         getEnv("NEO4J_PASS", "password123"),
		UserServiceTarget: getEnv("USER_SERVICE_TARGET", "user-service:50051"),
		EnableTLS:         os.Getenv("ENABLE_TLS") == "true",
		TLSCert:           getEnv("TLS_CERT_PATH", "/certs/sharing-service.crt"),
		TLSKey:            getEnv("TLS_KEY_PATH", "/certs/sharing-service.key"),
		TLSCA:             getEnv("TLS_CA_PATH", "/certs/ca.crt"),
	}
}

func getEnv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	log.Printf("[config] %s not set, using default %q", k, def)
	return def
}
