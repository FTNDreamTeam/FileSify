FROM golang:1.27.4-alpine AS builder

WORKDIR /app

COPY ./gen ./gen
COPY certs /app/certs
COPY ./data-storage-service/go.mod ./data-storage-service/go.sum ./data-storage-service/
COPY ./pkg ./pkg 
WORKDIR /app/data-storage-service
RUN go mod download

COPY ./data-storage-service/ .

RUN CGO_ENABLED=0 GOOG=linux go build -o /data-storage-service .

FROM alpine:latest

WORKDIR /app

COPY --from=builder /data-storage-service /data-storage-service

EXPOSE 8083 9000

CMD ["/data-storage-service"]