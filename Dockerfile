# syntax=docker/dockerfile:1.7

# На первом этапе собирается статический бинарный файл без отладочной информации.
FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN GOMAXPROCS=2 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -p 2 \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/service \
    ./cmd/service

# Итоговый образ содержит только бинарный файл и запускается без прав root.
FROM scratch

COPY --from=builder /out/service /service
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/service"]
