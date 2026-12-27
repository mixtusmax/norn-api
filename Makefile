.PHONY: dev-api dev-web build build-web build-api test vet clean docker-up docker-down

dev-api:
	go run ./cmd/norn-api

dev-web:
	cd web && pnpm dev

build-web:
	cd web && pnpm install --frozen-lockfile || pnpm install
	cd web && pnpm build

build-api:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/norn-api ./cmd/norn-api

build: build-web build-api

vet:
	go vet ./...

test:
	go test -v -race ./...

clean:
	rm -rf bin web/dist

docker-up:
	docker compose -f deploy/docker-compose.yml up -d --build

docker-down:
	docker compose -f deploy/docker-compose.yml down
