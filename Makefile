VERSION ?= 0.1.0-dev
LDFLAGS := -s -w -X github.com/yuhnix/akslab/internal/version.Version=$(VERSION)
BICEP   ?= $(shell command -v bicep || echo $(HOME)/.azure/bin/bicep)
TF_DIRS := infra/terraform/bootstrap scenarios/aks-001-acr-auth/terraform
AZURITE := mcr.microsoft.com/azure-storage/azurite:3.35.0
DOCKER  ?= docker

.PHONY: build check fmt-check vet lint test test-azurite terraform bicep vuln release clean

build: ## Build bin/akslab
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/akslab ./cmd/akslab

check: ## Every check that needs no Azure subscription; try `make -j4 check`
check: fmt-check vet lint test terraform bicep

fmt-check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	terraform fmt -check -recursive infra
	terraform fmt -check -recursive scenarios

vet:
	go vet ./...

lint:
	golangci-lint run ./...

test: ## Unit, contract and simulated janitor tests
	go test -race ./...

# The work is done on a copy, so no provider files end up in the source tree.
terraform: ## Validate both roots and run the plan tests with a mocked provider
	@set -e; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; cp -r infra scenarios "$$tmp"; \
	for d in $(TF_DIRS); do \
	  terraform -chdir="$$tmp/$$d" init -backend=false -input=false -lockfile=readonly >/dev/null; \
	  terraform -chdir="$$tmp/$$d" validate; \
	done; \
	terraform -chdir="$$tmp/scenarios/aks-001-acr-auth/terraform" test

bicep: ## Compile and lint both Bicep entry points
	$(BICEP) build --stdout infra/bicep/bootstrap/main.bicep >/dev/null
	$(BICEP) build --stdout scenarios/aks-001-acr-auth/bicep/main.bicep >/dev/null

test-azurite: ## Run registry and janitor against the Azure Storage emulator
	DOCKER=$(DOCKER) AZURITE=$(AZURITE) scripts/test-azurite.sh

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 ./...

release: ## Build release archives and checksums in dist/
	VERSION=$(VERSION) scripts/release.sh

clean:
	rm -rf bin dist
