FROM golang:1.27.4-alpine AS builder

WORKDIR /app

COPY ./gen ./gen
COPY ./pkg ./pkg
COPY ./certs/ca.crt ./certs/data-storage-service.crt ./certs/data-storage-service.key ./certs/

COPY ./data-storage-service/go.mod ./data-storage-service/go.sum ./data-storage-service/
WORKDIR /app/data-storage-service
RUN go mod download

COPY ./data-storage-service/ .

RUN CGO_ENABLED=0 GOOS=linux go build -o /data-storage-service .

FROM alpine:latest

WORKDIR /app

COPY --from=builder /app/certs /app/certs

COPY --from=builder /data-storage-service /data-storage-service

EXPOSE 8083 9000

CMD ["/data-storage-service"]