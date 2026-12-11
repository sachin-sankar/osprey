#!/usr/bin/env bash
# osprey build tasks. Run `just` (no args) to list them.

# osprey is pure Go (no cgo); keep it static and buildable without a C compiler
export CGO_ENABLED := "0"

# Build the osprey binary into ./osprey
build:
	go build -o osprey ./cmd/osprey

# Run unit tests
test:
	go test ./...

# Run go vet
vet:
	go vet ./...

# Format all Go files
fmt:
	gofmt -w cmd/osprey

# Fail if any Go file is not gofmt-clean
check-format:
	test -z "$(gofmt -l cmd/osprey)" && echo "gofmt clean" || { echo "needs gofmt: $(gofmt -l cmd/osprey)" >&2; exit 1; }

# build + vet + test
check: build vet test

# Run the daemon in the foreground using the default config location
run:
	./osprey
