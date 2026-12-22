.PHONY: stack-up stack-down stack-reset test test-race lint-boundaries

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

lint-boundaries:
	@echo "Checking SDK single-gate boundary (ADR-03)..."
	@if grep -rn 'core-mkt/internal/core' sdk/ modules/ 2>/dev/null; then 		echo "ERROR: Direct import of internal/core detected outside core!"; 		exit 1; 	fi
	@echo "OK: No direct internal/core imports found in sdk/ or modules/."
