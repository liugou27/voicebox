BINARY := bin/voicebox

.PHONY: build test e2e clean

build: $(BINARY)

$(BINARY): $(shell find web/src web/index.html web/embed.go web/package.json cmd internal go.mod 2>/dev/null)
	cd web && npm ci && npm run build
	mkdir -p bin
	go build -o $@ ./cmd/voicebox

test:
	go test ./...
	cd web && npm test

e2e: $(BINARY)
	cd web && npx playwright install chromium && npm run e2e

clean:
	rm -rf bin web/dist
