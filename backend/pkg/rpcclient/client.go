package rpcclient

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
)

type ClientConfig struct {
	Target            string
	EnableTLS         bool
	CertFile          string
	KeyFile           string
	CAFile            string
	ConnectionTimeout time.Duration
	CallTimeout       time.Duration
	KeepAliveTime     time.Duration
	KeepAliveTimeout  time.Duration
}

func NewClient(cfg ClientConfig) (*grpc.ClientConn, error) {
	// Making gRPC credentials to use for our client
	var creds credentials.TransportCredentials
	if cfg.EnableTLS {
		tlsCfg, err := loadMTLSConfig(cfg.CertFile, cfg.KeyFile, cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("Failed to load mTLS config: %w", err)
		}
		creds = credentials.NewTLS(tlsCfg)
	} else {
		creds = insecure.NewCredentials()
	}

	//Checking for invalid time configs and assigning default if it is the case
	if cfg.KeepAliveTime == 0 {
		cfg.KeepAliveTime = 30 * time.Second
	}
	if cfg.KeepAliveTimeout == 0 {
		cfg.KeepAliveTimeout = 10 * time.Second
	}
	if cfg.ConnectionTimeout == 0 {
		cfg.ConnectionTimeout = 3 * time.Second
	}
	if cfg.CallTimeout == 0 {
		if v := os.Getenv("RPC_CALL_TIMEOUT"); v != "" {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				cfg.CallTimeout = d
			}
		}
		if cfg.CallTimeout == 0 {
			cfg.CallTimeout = 3 * time.Second
		}
	}

	kaParams := keepalive.ClientParameters{
		Time:                cfg.KeepAliveTime,
		Timeout:             cfg.KeepAliveTimeout,
		PermitWithoutStream: true,
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithKeepaliveParams(kaParams),
		grpc.WithConnectParams(grpc.ConnectParams{
			MinConnectTimeout: cfg.ConnectionTimeout,
		}),
		grpc.WithChainUnaryInterceptor(
			UnaryTimeoutInterceptor(cfg.CallTimeout),
			ForwardMetadataInterceptor,
		),
	}

	return grpc.NewClient(cfg.Target, opts...)
}

func loadMTLSConfig(certFile, keyFile, caFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}

	caBytes, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}

	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caBytes) {
		return nil, fmt.Errorf("Failed to parse CA certificate")
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caPool,
		MinVersion:   tls.VersionTLS13,
	}, nil
}
