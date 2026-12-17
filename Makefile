BACKEND := bin/voicebox

.PHONY: build build-backend build-frontend dev-backend dev-frontend test e2e clean

build: build-backend build-frontend

build-backend: $(BACKEND)

$(BACKEND): $(shell find cmd internal go.mod 2>/dev/null)
	mkdir -p bin
	go build -o $@ ./cmd/voicebox

build-frontend:
	cd web && npm ci && npm run build

dev-backend:
	VOICEBOX_TLS=off VOICEBOX_LISTEN=127.0.0.1:8080 VOICEBOX_UDP_PORT=18443 go run ./cmd/voicebox

dev-frontend:
	cd web && npm run dev

test:
	go test ./...
	cd web && npm test

e2e:
	cd web && npm run e2e

clean:
	rm -rf bin web/dist
