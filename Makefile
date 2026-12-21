-include .env
-include .env.local
export

export GOOSE_DRIVER := postgres
export GOOSE_DBSTRING := $(DATABASE_URL)
export GOOSE_MIGRATION_DIR := migrations

PROTOC_VERSION := 36.2
PROTOC_DIR := bin/protoc-$(PROTOC_VERSION)
GOEXE := $(shell go env GOEXE)

.PHONY: run generate migrate migrate-down migrate-status test test-integration lint

run:
	go run ./cmd/service

lint:
	go tool golangci-lint run ./...

generate:
	go run ./tools/protoc $(PROTOC_VERSION)
	go tool oapi-codegen \
		-generate types,chi-server \
		-include-operation-ids createTrip,getTrip,finishTrip,createTripPosition,listTripPositions,health,ready \
		-package api \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml
	go build -o bin/protoc-gen-go$(GOEXE) google.golang.org/protobuf/cmd/protoc-gen-go
	go build -o bin/protoc-gen-go-grpc$(GOEXE) google.golang.org/grpc/cmd/protoc-gen-go-grpc
	$(PROTOC_DIR)/bin/protoc$(GOEXE) \
		--plugin=protoc-gen-go=bin/protoc-gen-go$(GOEXE) \
		--plugin=protoc-gen-go-grpc=bin/protoc-gen-go-grpc$(GOEXE) \
		--go_out=internal/generated --go_opt=paths=source_relative \
		--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
		-I contracts/proto \
		-I $(PROTOC_DIR)/include \
		contracts/proto/trip/v1/trip_service.proto contracts/proto/push/v1/push.proto

migrate:
	go tool goose up

migrate-down:
	go tool goose down

migrate-status:
	go tool goose status

test:
	go test -race -cover ./...

test-integration:
	go test -race -p=1 -tags=integration -count=1 -timeout=5m ./internal/infra/postgres/transaction ./internal/repository/postgres/trip ./internal/repository/postgres/outbox ./internal/usecase/trip/saveposition ./internal/usecase/trip/create ./internal/usecase/trip/finish ./internal/consumer/tripcommands ./internal/worker/outbox
