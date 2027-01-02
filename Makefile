# NoEMR Makefile (local Docker development)

GOBASE := $(shell pwd)
GOBIN := $(GOBASE)/bin
VERSION ?= local

# Platform binaries
SERVICES := processor dispatcher migrate mcp-server api bus ontology eval noemr dev-signin
# Long-running services started by run-all (the API, MCP server and dispatcher: scripts/dev-up.sh)
RUN_SERVICES := processor
# Local settings written by scripts/dev-up.sh; without them the environment is used as is
DEV_ENV := if [ -f .dev/current ]; then source .dev/current; fi;
# Images: services with a Dockerfile
IMAGE_SERVICES := processor dispatcher migrate mcp-server api

GOCMD := go
GOBUILD := $(GOCMD) build
GOTEST := $(GOCMD) test
GOMOD := $(GOCMD) mod
GOFMT := $(GOCMD) fmt

.DEFAULT_GOAL := help

.PHONY: help fhir-validate test-cloud check-deploy
help: ## Display this help screen
	@grep -E '^[a-zA-Z_%-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-24s\033[0m %s\n", $$1, $$2}'

## Local stack

.PHONY: dev-up
dev-up: ## Start Postgres, Kafka, migrations, API, MCP server and dispatcher (scripts/dev-up.sh)
	@scripts/dev-up.sh up

.PHONY: dev-down
dev-down: ## Stop the API, MCP server, dispatcher and containers (data kept)
	@scripts/dev-up.sh down

.PHONY: dev-reset
dev-reset: ## Stop everything and delete the Docker volumes
	@scripts/dev-up.sh reset

.PHONY: bootstrap
bootstrap: ## Onboard a demo organization and patient with a sample record
	@scripts/bootstrap-clinic.sh

## Build and run

.PHONY: deps
deps: ## Download Go dependencies
	$(GOMOD) download

.PHONY: build
build: ## Build all binaries into bin/
	@$(foreach b,$(SERVICES),echo "Building $(b)..." && $(GOBUILD) -o $(GOBIN)/$(b) ./cmd/$(b) &&) true

.PHONY: build-%
build-%: ## Build one binary (e.g. make build-api)
	$(GOBUILD) -o $(GOBIN)/$* ./cmd/$*

.PHONY: run-%
run-%: build-% ## Run one service with the local settings of scripts/dev-up.sh (e.g. make run-processor)
	@bash -c '$(DEV_ENV) SERVICE_NAME=$* exec $(GOBIN)/$*'

.PHONY: run-all
run-all: build ## Run the processor in the background (logs in logs/)
	@mkdir -p logs
	@$(foreach service,$(RUN_SERVICES),bash -c '$(DEV_ENV) SERVICE_NAME=$(service) exec $(GOBIN)/$(service)' > logs/$(service).log 2>&1 & echo $$! > .$(service).pid;)
	@echo "Started: $(RUN_SERVICES). Stop with: make stop-all"

.PHONY: stop-all
stop-all: ## Stop the services started by run-all
	@for service in $(RUN_SERVICES); do \
		if [ -f .$$service.pid ]; then kill $$(cat .$$service.pid) 2>/dev/null || true; rm -f .$$service.pid; fi; \
	done

.PHONY: docker-build
docker-build: ## Build all Docker images locally (noemr/<service>:$(VERSION))
	@$(foreach service,$(IMAGE_SERVICES),echo "Building image $(service)..." && docker build -t noemr/$(service):$(VERSION) -f cmd/$(service)/Dockerfile . &&) true

.PHONY: docker-build-%
docker-build-%: ## Build one Docker image (e.g. make docker-build-processor)
	docker build -t noemr/$*:$(VERSION) -f cmd/$*/Dockerfile .

## Ontology

.PHONY: ontology
ontology: ## Regenerate ontology/tags.json from ontology/canonical-tags.md
	$(GOCMD) run ./cmd/ontology gen

.PHONY: ontology-check
ontology-check: ## Fail if ontology/tags.json is stale
	$(GOCMD) run ./cmd/ontology check

## Testing

.PHONY: test
test: ## Run unit tests
	$(GOTEST) -race -coverprofile=coverage.txt -covermode=atomic ./...

.PHONY: test-coverage
test-coverage: test ## Run tests with an HTML coverage report
	$(GOCMD) tool cover -html=coverage.txt -o coverage.html

.PHONY: test-integration
test-cloud: ## Test S3, Cloud Storage and AWS KMS against emulators in Docker (scripts/test-cloud.sh)
	@scripts/test-cloud.sh

check-deploy: ## Render and check the Helm chart, Terraform and production Compose (scripts/check-deploy.sh)
	@scripts/check-deploy.sh

test-integration: ## Run integration tests (NOEMR_TEST_DATABASE_URL); the bus test uses NOEMR_TEST_BUS, postgres by default
	NOEMR_TEST_BUS=$${NOEMR_TEST_BUS:-postgres} $(GOTEST) -count=1 -tags=integration ./tests/integration/...

.PHONY: eval
eval: ## Measure extraction on synthetic documents with the configured model (AI_PRIMARY_PROVIDER; ARGS="-run ^rx-")
	$(GOCMD) run ./cmd/eval $(ARGS)

## Code quality

.PHONY: fmt
FHIR_VALIDATOR_VERSION ?= 7.0.11
fhir-validate: ## Check the FHIR view of a sample record with the HL7 FHIR validator (needs Java 17+)
	@mkdir -p .cache/fhir
	@[ -f .cache/fhir/validator_cli-$(FHIR_VALIDATOR_VERSION).jar ] || curl -fsSL -o .cache/fhir/validator_cli-$(FHIR_VALIDATOR_VERSION).jar \
		https://github.com/hapifhir/org.hl7.fhir.core/releases/download/$(FHIR_VALIDATOR_VERSION)/validator_cli.jar
	NOEMR_FHIR_SAMPLE=$(GOBASE)/.cache/fhir/sample.json $(GOTEST) -count=1 -run TestWriteFHIRSample ./internal/export/
	java -jar .cache/fhir/validator_cli-$(FHIR_VALIDATOR_VERSION).jar .cache/fhir/sample.json -version 4.0.1 -tx n/a -level errors

fmt: ## Format Go code
	gofmt -w .

.PHONY: lint
lint: ## Run golangci-lint if installed
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run --timeout=5m; \
	else \
		echo "golangci-lint not installed; skipping (CI runs it)"; \
	fi

.PHONY: vet
vet: ## Run go vet (with and without the integration tag)
	$(GOCMD) vet ./...
	$(GOCMD) vet -tags=integration ./...

.PHONY: check
check: fmt vet lint test ontology-check ## Run all checks (fmt, vet, lint, test, ontology)

## Message bus and database

.PHONY: bus-setup
bus-setup: ## Create the platform's Kafka topics
	$(GOCMD) run ./cmd/bus setup

.PHONY: bus-check
bus-check: ## Report missing Kafka topics
	$(GOCMD) run ./cmd/bus check

.PHONY: db-migrate
db-migrate: ## Apply database migrations (needs DATABASE_URL)
	@if [ -z "$(DATABASE_URL)" ]; then echo "Error: DATABASE_URL not set (source .dev/current)"; exit 1; fi
	SERVICE_NAME=migrate $(GOCMD) run ./cmd/migrate up

## Security

.PHONY: security-check
security-check: ## Check the tree for secret files and credentials
	@./scripts/security-check.sh

.PHONY: check-secrets
check-secrets: ## Check staged changes for secret files and credentials
	@git diff --cached --name-only | grep -E "\.(env|key|pem|crt|json)$$" || echo "✓ No secret files staged"
	@git diff --cached | grep -iE "password|secret|api_key|token" | grep -v "// " | head -5 || echo "✓ No obvious credentials in diff"

.PHONY: scan-repo
scan-repo: ## Scan the repository and its history for secrets (requires gitleaks)
	@if command -v gitleaks >/dev/null 2>&1; then \
		gitleaks detect --verbose --source=. --report-format=json --report-path=gitleaks-report.json || true; \
		echo "Report saved to: gitleaks-report.json"; \
	else \
		echo "gitleaks not installed. Install with: brew install gitleaks"; \
	fi

## Cleanup

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf $(GOBIN) coverage.txt coverage.html
