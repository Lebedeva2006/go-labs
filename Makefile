.PHONY: migrate migrate-down run generate build test test-integration lint fmt

migrate:
	go tool goose -dir migrations postgres "$$DATABASE_URL" up

migrate-down:
	go tool goose -dir migrations postgres "$$DATABASE_URL" down

run:
	go run ./cmd/service

generate:
	go tool oapi-codegen \
	 -generate types,chi-server \
	 -include-operation-ids createTrip,getTrip,finishTrip,health,ready,createTripPosition,listTripPositions \
	 -package api \
	 -o internal/generated/api.gen.go \
 	 contracts/openapi/trip-service.openapi.yaml
	 protoc \
	  --plugin=protoc-gen-go="$$(go tool -n protoc-gen-go)" \
	  --plugin=protoc-gen-go-grpc="$$(go tool -n protoc-gen-go-grpc)" \
	  --go_out=internal/generated --go_opt=paths=source_relative \
	  --go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
	  -I contracts/proto \
	  contracts/proto/trip/v1/trip_service.proto \
	  contracts/proto/push/v1/push.proto

build:
	go build -o bin/service ./cmd/service

lint:
	go tool golangci-lint run ./...

fmt:
	go tool golangci-lint fmt ./...

test:
	go test -race -cover ./...

test-integration:
	go test -race -tags=integration ./...
