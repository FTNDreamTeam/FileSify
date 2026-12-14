protoc \
--go_out=../gen/sharing-service-gen --go_opt=paths=source_relative \
--go-grpc_out=../gen/sharing-service-gen --go-grpc_opt=paths=source_relative \
./sharing-service.proto