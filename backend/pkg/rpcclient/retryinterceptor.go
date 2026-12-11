package rpcclient

import (
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

func RetryInterceptor(max uint, backoff time.Duration) grpc.UnaryClientInterceptor {
	return retry.UnaryClientInterceptor(
		retry.WithMax(max),
		retry.WithBackoff(retry.BackoffExponential(backoff)),
		retry.WithCodes(codes.Unavailable),
	)
}
