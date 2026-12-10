package rpcclient

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/sony/gobreaker/v2"
	"google.golang.org/grpc"
)

func BreakerInterceptor(cb *gobreaker.CircuitBreaker[any]) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any,
		cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {

		_, err := cb.Execute(func() (any, error) {
			return nil, invoker(ctx, method, req, reply, cc, opts...)
		})
		if err != nil {
			if errors.Is(err, gobreaker.ErrOpenState) {
				log.Printf("breaker %s: request REJECTED, circuit open", cb.Name())
			} else {
				log.Printf("breaker %s: failure recorded (%v)", cb.Name(), err)
			}
		}
		return err
	}
}

func BreakerSettingsFromEnv() (maxRequests uint32, interval, timeout time.Duration, threshold uint32) {
	if v, err := strconv.Atoi(os.Getenv("CB_MAX_REQUESTS")); err == nil && v > 0 {
		maxRequests = uint32(v)
	}
	if v, err := strconv.Atoi(os.Getenv("CB_INTERVAL")); err == nil && v > 0 {
		interval = time.Duration(v) * time.Second
	}
	if v, err := strconv.Atoi(os.Getenv("CB_TIMEOUT")); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	if v, err := strconv.Atoi(os.Getenv("CB_FAILURE_THRESHOLD")); err == nil && v > 0 {
		threshold = uint32(v)
	}
	return
}
