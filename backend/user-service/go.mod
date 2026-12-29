module github.com/FTNDreamTeam/FileSify/backend/user-service

go 1.27.4

require (
	gen v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/idempotency v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/logger v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil v0.0.0-00010101000000-000000000000
	github.com/golang-jwt/jwt/v5 v5.3.1
	github.com/redis/go-redis/v9 v9.23.0
	go.mongodb.org/mongo-driver v1.17.10
	golang.org/x/crypto v0.58.0
	google.golang.org/genproto v0.0.0-20261123191846-1e707ab9fbc2
	google.golang.org/grpc v1.85.1
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/golang/snappy v0.0.4 // indirect
	github.com/grpc-ecosystem/go-grpc-middleware/v2 v2.3.4 // indirect
	github.com/klauspost/compress v1.19.2 // indirect
	github.com/montanaflynn/stats v0.7.1 // indirect
	github.com/sony/gobreaker/v2 v2.4.0 // indirect
	github.com/xdg-go/pbkdf2 v1.0.0 // indirect
	github.com/xdg-go/scram v1.2.0 // indirect
	github.com/xdg-go/stringprep v1.0.4 // indirect
	github.com/youmark/pkcs8 v0.0.0-20240726163527-a2c0da244d78 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261118221215-c8830f628b3f // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
)

replace gen => ../gen

replace github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil => ../pkg/tlsutil

replace github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient => ../pkg/rpcclient

replace github.com/FTNDreamTeam/FileSify/backend/pkg/idempotency => ../pkg/idempotency

replace github.com/FTNDreamTeam/FileSify/backend/pkg/logger => ../pkg/logger
