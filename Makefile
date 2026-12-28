export PATH := /usr/local/go/bin:/usr/local/bin:$(PATH)

.PHONY: build web server test run clean
build: web server
web:
	cd web && npm ci --no-audit --no-fund && npm run build
server:
	mkdir -p bin && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o bin/dgxo-drive ./cmd/drive
test:
	go vet ./... && go test ./...
run: build
	./bin/dgxo-drive
clean:
	rm -rf bin web/dist/* && touch web/dist/.gitkeep
