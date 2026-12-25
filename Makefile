.PHONY: build fmt fmt-check test test-race test-integration migrate up down bench

build:
	go build ./...

fmt:
	gofmt -w .

fmt-check:
	test -z "$$(gofmt -l .)"

test:
	go test ./...

test-race:
	go test -race ./...

test-integration:
	go test -race -count=1 -tags=integration ./...

migrate:
	go run ./cmd/migrate

up:
	docker compose up -d --build --wait

down:
	docker compose down

bench:
	python benchmarks/run.py
