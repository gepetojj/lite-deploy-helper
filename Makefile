.PHONY: test test-unit test-integration build

test: test-unit test-integration

test-unit:
	go test ./... -count=1

test-integration:
	go test ./integration/... -tags=integration -count=1

build:
	go build -o ldh ./cmd/ldh
