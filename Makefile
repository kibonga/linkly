# linkly Makefile. Local stack: docker compose (L-008). Cluster: kind (L-101).

CLUSTER := linkly
IMAGES  := linkly/shortener:dev linkly/analytics-worker:dev linkly/web:dev

# These targets are commands, not files: without .PHONY, a file or directory
# named e.g. "build" would make `make build` think it is already up to date.
.PHONY: help build up down clean ps logs psql redis nats cluster-up cluster-down kind-load apply

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-14s %s\n", $$1, $$2}'

build: ## Build service images
	docker compose build

up: ## Start the local stack (builds images if needed)
	docker compose up -d --build --wait shortener analytics-worker web
	docker compose ps

down: ## Stop the local stack (keeps Postgres and NATS data)
	docker compose down

clean: ## Stop the local stack and delete its data volumes
	docker compose down -v

ps: ## Show stack containers
	docker compose ps -a

logs: ## Follow logs of the app services
	docker compose logs -f shortener analytics-worker web

psql: ## Open psql in the Postgres container
	docker compose exec postgres psql -U linkly -d linkly

redis: ## Open redis-cli in the Redis container
	docker compose exec redis redis-cli

nats: ## Open a nats-box shell connected to the stack's NATS
	docker compose run --rm --entrypoint sh nats-init

cluster-up: ## Create the kind cluster (L-101)
	kind create cluster --name $(CLUSTER) --config kind/kind-config.yaml

cluster-down: ## Delete the kind cluster
	kind delete cluster --name $(CLUSTER)

kind-load: build ## Copy app images into every kind node's containerd (L-102)
	kind load docker-image --name $(CLUSTER) $(IMAGES)

apply: ## Apply the hand-written manifests in deploy/base to the kind cluster
	kubectl --context kind-$(CLUSTER) apply -f deploy/base/
