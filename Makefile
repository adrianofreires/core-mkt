.PHONY: stack-up stack-down stack-reset test test-race test-arch lint lint-boundaries lint-design-system

ARCH_MIGRATION_URL ?= postgres://erp_migrator:erp_migrator_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable&search_path=framework
ARCH_APP_URL ?= postgres://erp_app:erp_app_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable&search_path=framework

stack-up:
	docker compose up -d

stack-down:
	docker compose down

stack-reset:
	docker compose down -v
	docker compose up -d

test:
	go test ./sdk/... ./internal/core/...

test-race:
	go test -race -count=1 ./sdk/... ./internal/core/...

test-arch:
	ARCH_MIGRATION_URL="$(ARCH_MIGRATION_URL)" 	ARCH_APP_URL="$(ARCH_APP_URL)" 	go test -race -v -count=1 ./tests/arch/...

lint-boundaries:
	@bash scripts/check-boundaries.sh

lint-design-system:
	@bash scripts/check-design-system.sh

lint: lint-boundaries lint-design-system
	go vet ./...
