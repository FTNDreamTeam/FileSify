package rpcclient

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/sony/gobreaker/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
)

type ClientConfig struct {
	Target             string
	EnableTLS          bool
	CertFile           string
	KeyFile            string
	CAFile             string
	ConnectionTimeout  time.Duration
	CallTimeout        time.Duration
	KeepAliveTime      time.Duration
	KeepAliveTimeout   time.Duration
	CBName             string
	CBMaxRequests      uint32
	CBInterval         time.Duration
	CBTimeout          time.Duration
	CBFailureThreshold uint32
	CBDisabled         bool
	RetryMax           uint
	RetryBackoff       time.Duration
}

func NewClient(cfg ClientConfig) (*grpc.ClientConn, error) {
	// Making gRPC credentials to use for our client
	var creds credentials.TransportCredentials
	if cfg.EnableTLS {
		tlsCfg, err := loadMTLSConfig(cfg.CertFile, cfg.KeyFile, cfg.CAFile)
		if err != nil {
			slog.Error("tls_load_failed", "event", "tls.backend.failed", "target", cfg.Target, "reason", "mtls_config_load_failed", "error", err.Error(), "status", "failure")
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
		PermitWithoutStream: false,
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

	if !cfg.CBDisabled {
		if cfg.CBName == "" {
			cfg.CBName = cfg.Target
		}
		if cfg.CBMaxRequests == 0 {
			cfg.CBMaxRequests = 5
		}
		if cfg.CBInterval == 0 {
			cfg.CBInterval = 60 * time.Second
		}
		if cfg.CBTimeout == 0 {
			cfg.CBTimeout = 30 * time.Second
		}
		if cfg.CBFailureThreshold == 0 {
			cfg.CBFailureThreshold = 3
		}

		cb := gobreaker.NewCircuitBreaker[any](gobreaker.Settings{
			Name:        cfg.CBName,
			MaxRequests: cfg.CBMaxRequests,
			Interval:    cfg.CBInterval,
			Timeout:     cfg.CBTimeout,
			ReadyToTrip: func(counts gobreaker.Counts) bool {
				return counts.ConsecutiveFailures >= cfg.CBFailureThreshold
			},
			OnStateChange: func(name string, from, to gobreaker.State) {
				slog.Info("circuit_breaker_state_change", "event", "resilience.cb.state_change", "breaker", name, "from", from.String(), "to", to.String())
			},
			IsSuccessful: func(err error) bool {
				if err == nil {
					return true
				}
				switch status.Code(err) {
				case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Internal:
					return false
				default:
					return true
				}
			},
		})
		opts = append(opts, grpc.WithUnaryInterceptor(BreakerInterceptor(cb)))
	}

	slog.Info("rpcclient_dialing", "event", "tls.backend.dialing", "target", cfg.Target)

	if cfg.RetryMax > 0 {
		if cfg.RetryBackoff == 0 {
			cfg.RetryBackoff = 100 * time.Millisecond
		}
		opts = append(opts, grpc.WithChainUnaryInterceptor(RetryInterceptor(cfg.RetryMax, cfg.RetryBackoff)))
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
