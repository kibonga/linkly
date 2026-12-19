# linkly Makefile. Targets are stubs until the tickets that fill them:
#   build -> L-007 (Dockerfiles), up/down -> L-008 (docker compose).

CLUSTER := linkly

# These targets are commands, not files: without .PHONY, a file or directory
# named e.g. "build" would make `make build` think it is already up to date.
.PHONY: help build up down cluster-up cluster-down

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-14s %s\n", $$1, $$2}'

build: ## Build service images (L-007)
	@echo "TODO(L-007): build images"

up: ## Start the stack locally with docker compose (L-008)
	@echo "TODO(L-008): docker compose up"

down: ## Stop the local stack (L-008)
	@echo "TODO(L-008): docker compose down"

cluster-up: ## Create the kind cluster (L-101)
	kind create cluster --name $(CLUSTER) --config kind/kind-config.yaml

cluster-down: ## Delete the kind cluster
	kind delete cluster --name $(CLUSTER)
