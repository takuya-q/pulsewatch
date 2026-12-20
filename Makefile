.PHONY: build run test lint up down

build:
	go build -o bin/pulsewatch ./cmd/pulsewatch

run:
	go run ./cmd/pulsewatch

test:
	go test -race -v ./...

lint:
	golangci-lint run ./...

up:
	docker compose up -d --build

down:
	docker compose down
