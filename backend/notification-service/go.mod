module github.com/FTNDreamTeam/FileSify/backend/notification-service

go 1.27.4

require (
	gen v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/logger v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil v0.0.0-00010101000000-000000000000
	github.com/gocql/gocql v1.7.0
	google.golang.org/grpc v1.85.0
	google.golang.org/protobuf v1.36.12
	rpcclient v0.0.1
)

require (
	github.com/golang/snappy v0.0.3 // indirect
	github.com/grpc-ecosystem/go-grpc-middleware/v2 v2.3.4 // indirect
	github.com/hailocab/go-hostpool v0.0.0-20160125115350-e80d13ce29ed // indirect
	github.com/sony/gobreaker/v2 v2.4.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	google.golang.org/genproto v0.0.0-20261123191846-1e707ab9fbc2 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261118221215-c8830f628b3f // indirect
	gopkg.in/inf.v0 v0.9.1 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
)

replace gen => ../gen

replace github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil => ../pkg/tlsutil

replace rpcclient => ../pkg/rpcclient

replace github.com/FTNDreamTeam/FileSify/backend/pkg/logger => ../pkg/logger
