PREFIX ?= $(HOME)/.local

.PHONY: build test vet check install release clean
build:
	go build -trimpath -o bin/spoticli ./cmd/spoticli
test:
	go test ./...
vet:
	go vet ./...
check: test vet
	go test -race ./...
install: build
	install -Dm755 bin/spoticli $(DESTDIR)$(PREFIX)/bin/spoticli
release:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/spoticli-linux-amd64 ./cmd/spoticli
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o dist/spoticli-linux-arm64 ./cmd/spoticli
	sha256sum dist/spoticli-linux-* > dist/SHA256SUMS
clean:
	rm -rf bin dist
