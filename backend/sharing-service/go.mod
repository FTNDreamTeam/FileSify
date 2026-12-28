module github.com/FTNDreamTeam/FileSify/backend/sharing-service

go 1.27.4

require (
	gen v0.0.1
	github.com/FTNDreamTeam/FileSify/backend/pkg/logger v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient v0.0.0-00010101000000-000000000000
	github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil v0.0.0-00010101000000-000000000000
	github.com/google/uuid v1.6.0
	github.com/neo4j/neo4j-go-driver/v5 v5.28.7
	google.golang.org/grpc v1.85.0
)

require (
	github.com/grpc-ecosystem/go-grpc-middleware/v2 v2.3.4 // indirect
	github.com/sony/gobreaker/v2 v2.4.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	google.golang.org/genproto v0.0.0-20261123191846-1e707ab9fbc2 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261118221215-c8830f628b3f // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
)

replace gen => ../gen

replace github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil => ../pkg/tlsutil

replace github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient => ../pkg/rpcclient

replace github.com/FTNDreamTeam/FileSify/backend/pkg/logger => ../pkg/logger
