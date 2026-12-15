# symod: local development and builds.
# Go 1.23+ and Node 20.19+ required. Docker only for `make docker`.

PORT ?= 8338
BIN  := bin/symod

.PHONY: help dev dev-api dev-web build ui test seed seed-history docker docker-run clean

help: ## Show targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

web/node_modules: web/package.json
	cd web && npm install
	@touch $@

web/dist/.keep:
	@mkdir -p web/dist && touch $@

dev: web/node_modules web/dist/.keep ## Run the Go server and the Vite dev server (UI on :5173)
	@echo "API + ingest on http://localhost:$(PORT), UI with live reload on http://localhost:5173"
	@trap 'kill 0' INT TERM; \
	SYMOD_PORT=$(PORT) go run ./cmd/symod & \
	(cd web && SYMOD_URL=http://localhost:$(PORT) npm run dev -- --clearScreen false) & \
	wait

ui: web/node_modules ## Build the UI into web/dist
	cd web && npm run build
	@touch web/dist/.keep

build: ui ## Build one binary with the UI embedded (bin/symod)
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/symod
	@echo "Built $(BIN). Run it with: ./$(BIN)"

test: web/dist/.keep ## Run Go tests and the UI type check
	go test ./...
	cd web && npm run typecheck

seed: ## Send the test fixtures to a running symod
	go run ./scripts/seed -url http://localhost:$(PORT)

seed-history: ## Send a week of varied traces, for the dashboard
	go run ./scripts/seed -url http://localhost:$(PORT) -n 80 -spread 7d

docker: ## Build the Docker image (symod:dev)
	docker build -t symod:dev .

docker-run: ## Run the Docker image on $(PORT) with a persistent volume
	docker run --rm -p $(PORT):8338 -v symod-data:/data symod:dev

clean: ## Remove build outputs
	rm -rf bin web/dist
