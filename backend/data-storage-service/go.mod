module github.com/FTNDreamTeam/FileSify/backend/data-storage-service

go 1.27.4

require (
	gen v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/idempotency v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/logger v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil v0.0.0
	github.com/elastic/go-elasticsearch/v8 v8.19.7
	github.com/minio/minio-go/v7 v7.4.1
	go.mongodb.org/mongo-driver v1.17.10
	google.golang.org/genproto v0.0.0-20261123191846-1e707ab9fbc2
	google.golang.org/grpc v1.85.1
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/elastic/elastic-transport-go/v8 v8.9.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/golang/snappy v0.0.4 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/grpc-ecosystem/go-grpc-middleware/v2 v2.3.4 // indirect
	github.com/klauspost/compress v1.20.3 // indirect
	github.com/klauspost/cpuid/v2 v2.4.0 // indirect
	github.com/klauspost/crc32 v1.3.0 // indirect
	github.com/minio/crc64nvme v1.1.1 // indirect
	github.com/minio/md5-simd v1.1.2 // indirect
	github.com/montanaflynn/stats v0.7.1 // indirect
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/rs/xid v1.6.0 // indirect
	github.com/sony/gobreaker/v2 v2.4.0 // indirect
	github.com/tinylib/msgp v1.6.4 // indirect
	github.com/xdg-go/scram v1.4.0 // indirect
	github.com/xdg-go/stringprep v1.0.4 // indirect
	github.com/youmark/pkcs8 v0.0.0-20240726163527-a2c0da244d78 // indirect
	github.com/zeebo/xxh3 v1.1.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel v1.45.0 // indirect
	go.opentelemetry.io/otel/metric v1.45.0 // indirect
	go.opentelemetry.io/otel/trace v1.45.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/crypto v0.58.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261118221215-c8830f628b3f // indirect
	gopkg.in/ini.v1 v1.67.3 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
)

replace gen => ../gen

replace github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil => ../pkg/tlsutil

replace github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient => ../pkg/rpcclient

replace github.com/FTNDreamTeam/FileSify/backend/pkg/idempotency => ../pkg/idempotency

replace github.com/FTNDreamTeam/FileSify/backend/pkg/logger => ../pkg/logger
