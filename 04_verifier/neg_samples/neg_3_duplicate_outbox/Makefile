.PHONY: build test smoke clean

build:
	go build -o bin/inventory-svc ./cmd/inventory-svc
	go build -o bin/order-svc ./cmd/order-svc
	go build -o bin/outbox-relay ./cmd/outbox-relay
	go build -o bin/gateway ./cmd/gateway

test:
	go test -v ./...

smoke:
	go test -v -run TestSmoke .

clean:
	rm -rf bin data/*.json
