.PHONY: stack-up stack-down stack-reset db-roles test test-race test-arch test-feature certify migrate lint lint-boundaries lint-design-system

ARCH_MIGRATION_URL ?= postgres://erp_migrator:erp_migrator_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable&search_path=framework
ARCH_CONTROL_URL ?= postgres://erp_control:erp_control_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable&search_path=core
TEST_ADMIN_URL ?= postgres://postgres:postgres_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable
ARCH_APP_URL ?= postgres://erp_app:erp_app_dev_only@127.0.0.1:5432/core_mkt?sslmode=disable&search_path=framework

stack-up:
	docker compose up -d

stack-down:
	docker compose down

stack-reset:
	docker compose down -v
	docker compose up -d

# Creates database roles added after your local volume was first initialized (idempotent).
db-roles:
	docker compose exec -T postgres sh -c 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB" -v ON_ERROR_STOP=1 -f /docker-entrypoint-initdb.d/01-bootstrap.sql'

test:
	go test ./sdk/... ./internal/core/... ./handlers/... ./jobs/... ./mails/... ./middleware/... ./scripts/...

test-race:
	go test -race -count=1 ./sdk/... ./internal/core/... ./handlers/... ./jobs/... ./mails/... ./middleware/... ./scripts/...

test-arch:
	ARCH_MIGRATION_URL="$(ARCH_MIGRATION_URL)" ARCH_CONTROL_URL="$(ARCH_CONTROL_URL)" ARCH_APP_URL="$(ARCH_APP_URL)" go test -race -v -count=1 ./tests/arch/...

# Runs the application against throwaway databases, logged in as erp_app.
test-feature:
	TEST_ADMIN_URL="$(TEST_ADMIN_URL)" bash scripts/test-feature.sh

# The seven gates of ADR-03, for every module of modules.yaml and for the example of docs/modules.md.
# `make certify MODULE=projects` checks only that one.
certify:
	TEST_ADMIN_URL="$(TEST_ADMIN_URL)" MODULE="$(MODULE)" go test -v -count=1 -run TestEveryModulePassesTheGates ./tests/gates

# Applies every pending migration (framework, Core, then modules) with DATABASE_MIGRATION_URL from .env.
migrate:
	go run . erp:migrate

lint-boundaries:
	@bash scripts/check-boundaries.sh

lint-design-system:
	@bash scripts/check-design-system.sh

lint: lint-boundaries lint-design-system
	go vet ./...
