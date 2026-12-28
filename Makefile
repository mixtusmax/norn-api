VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "1.0.0")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "dev")
DATE    ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w \
	-X github.com/mixtusmax/norn-api/internal/version.Version=$(VERSION) \
	-X github.com/mixtusmax/norn-api/internal/version.Commit=$(COMMIT) \
	-X github.com/mixtusmax/norn-api/internal/version.BuildDate=$(DATE)

.PHONY: dev-api dev-web build build-web build-api test vet bench clean docker-build docker-up docker-down release-binaries

dev-api:
	go run ./cmd/norn-api

dev-web:
	cd web && pnpm dev

build-web:
	cd web && pnpm install --frozen-lockfile || pnpm install
	cd web && pnpm build

build-api:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/norn-api ./cmd/norn-api

build: build-web build-api

vet:
	go vet ./...

test:
	go test -v -race ./...

bench:
	go run ./cmd/norn-bench -c 500 -n 10000
	go run ./cmd/norn-bench -c 500 -n 10000 -stream

clean:
	rm -rf bin dist web/dist

docker-build:
	docker build \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg BUILD_DATE=$(DATE) \
		-t norn-api:$(VERSION) \
		-t norn-api:latest \
		-f deploy/Dockerfile .

docker-up:
	docker compose -f deploy/docker-compose.yml up -d --build

docker-down:
	docker compose -f deploy/docker-compose.yml down

release-binaries: build-web
	rm -rf dist && mkdir -p dist
	@for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do \
		OS=$${target%/*}; ARCH=$${target#*/}; \
		EXT=""; [ "$$OS" = "windows" ] && EXT=".exe"; \
		STAGE="dist/norn-api-$(VERSION)-$$OS-$$ARCH"; \
		mkdir -p "$$STAGE/web"; \
		echo "Building $$OS/$$ARCH..."; \
		CGO_ENABLED=0 GOOS=$$OS GOARCH=$$ARCH go build -trimpath -ldflags="$(LDFLAGS)" -o "$$STAGE/norn-api$$EXT" ./cmd/norn-api; \
		cp -r web/dist "$$STAGE/web/dist"; \
		cp LICENSE NOTICE .env.example README.md "$$STAGE/"; \
		if [ "$$OS" = "windows" ]; then \
			(cd dist && zip -rq "norn-api-$(VERSION)-$$OS-$$ARCH.zip" "norn-api-$(VERSION)-$$OS-$$ARCH"); \
		else \
			tar -czf "dist/norn-api-$(VERSION)-$$OS-$$ARCH.tar.gz" -C dist "norn-api-$(VERSION)-$$OS-$$ARCH"; \
		fi; \
		rm -rf "$$STAGE"; \
	done
	(cd dist && sha256sum *.tar.gz *.zip > SHA256SUMS.txt)
	ls -lh dist/
