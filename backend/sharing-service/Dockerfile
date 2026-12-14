FROM golang:1.27.4-alpine AS builder

WORKDIR /app

COPY ./gen ./gen
COPY ./pkg ./pkg

COPY ./certs/ca.crt ./certs/sharing-service.crt ./certs/sharing-service.key ./certs/

COPY ./sharing-service/go.mod ./sharing-service/go.sum ./sharing-service/
WORKDIR /app/sharing-service
RUN go mod download

COPY ./sharing-service/ .

RUN CGO_ENABLED=0 GOOS=linux go build -o /sharing-service ./cmd/server

FROM alpine:latest

WORKDIR /app

COPY --from=builder /app/certs /app/certs
COPY --from=builder /sharing-service /sharing-service

EXPOSE 8089

CMD ["/sharing-service"]