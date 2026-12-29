# Multi-stage Dockerfile for OrderMesh microservices
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -o /out/inventory-svc ./cmd/inventory-svc && \
    CGO_ENABLED=0 go build -o /out/order-svc ./cmd/order-svc && \
    CGO_ENABLED=0 go build -o /out/outbox-relay ./cmd/outbox-relay && \
    CGO_ENABLED=0 go build -o /out/gateway ./cmd/gateway

FROM alpine:3.19
WORKDIR /app
COPY --from=builder /out/ /app/
EXPOSE 8080 8081 8082 8083
