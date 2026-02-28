# INDUS Tester Makefile

.PHONY: all build clean test run-controller run-agent run-cli install deps fmt vet

# Build variables
BINARY_DIR=bin
CONTROLLER_BIN=$(BINARY_DIR)/controller
AGENT_BIN=$(BINARY_DIR)/agent
CLI_BIN=$(BINARY_DIR)/indus-tester

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOFMT=$(GOCMD) fmt
GOVET=$(GOCMD) vet

all: deps build

deps:
	$(GOMOD) download
	$(GOMOD) tidy

build: build-controller build-agent build-cli

build-controller:
	@mkdir -p $(BINARY_DIR)
	$(GOBUILD) -o $(CONTROLLER_BIN) ./cmd/controller

build-agent:
	@mkdir -p $(BINARY_DIR)
	$(GOBUILD) -o $(AGENT_BIN) ./cmd/agent

build-cli:
	@mkdir -p $(BINARY_DIR)
	$(GOBUILD) -o $(CLI_BIN) ./cmd/indus-tester

install: build
	cp $(CLI_BIN) $(GOPATH)/bin/indus-tester

clean:
	$(GOCLEAN)
	rm -rf $(BINARY_DIR)

test:
	$(GOTEST) -v -race -coverprofile=coverage.out ./...

fmt:
	$(GOFMT) ./...

vet:
	$(GOVET) ./...

# Development helpers
run-controller:
	$(CONTROLLER_BIN) --grpc-addr=:50051 --metrics-addr=:9090 --agents=localhost:50052,localhost:50053

run-agent-1:
	$(AGENT_BIN) --id=agent-1 --grpc-addr=:50052 --metrics-addr=:9091

run-agent-2:
	$(AGENT_BIN) --id=agent-2 --grpc-addr=:50053 --metrics-addr=:9092

run-example:
	$(CLI_BIN) --controller=localhost:50051 run examples/basic.yaml

# Docker targets
docker-build:
	docker build -t indus-tester:latest .

docker-compose-up:
	docker-compose up -d

docker-compose-down:
	docker-compose down
