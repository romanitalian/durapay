APP_NAME=durapay
MODULE=github.com/romanitalian/durapay
COMPOSE=docker compose -f deploy/compose/docker-compose.yaml --env-file .env
MIGRATE_DSN?=postgres://durapay:durapay@localhost:5432/durapay?sslmode=disable
GO?=go
KUBECTL?=kubectl
KIND?=kind
KIND_CLUSTER?=notify
K8S_NS?=durapay
K8S_OVERLAY=deploy/k8s/overlays/local
APP?=api
# ls first: default goal lists targets (make / make ls / make help)
.DEFAULT_GOAL := ls

.PHONY: ls help up down logs migrate migrate-down test test-bdd test-e2e lint build proto openapi chaos tidy \
	k8s-build k8s-load k8s-apply k8s-wait k8s-up k8s-down k8s-status k8s-logs k8s-pf

.PHONY: ls help
ls: ## List available make targets (default: ls first)
	@echo "Available commands:"
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n make \033[36m<target>\033[0m\n\n"} /^[a-zA-Z0-9_-]+:.*?##/ { printf " \033[36m%-20s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[0;33m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
	@echo ""

help: ls ## Same as ls

##@ Infrastructure

up: ## Start docker compose stack
	$(COMPOSE) up -d --build

down: ## Stop docker compose stack and remove volumes
	$(COMPOSE) down -v

logs: ## Follow docker compose logs
	$(COMPOSE) logs -f

##@ Kubernetes (local kind)

k8s-build: ## Build api/worker/admin images tagged :local
	docker build -f deploy/docker/Dockerfile.api -t durapay-api:local .
	docker build -f deploy/docker/Dockerfile.worker -t durapay-worker:local .
	docker build -f deploy/docker/Dockerfile.admin -t durapay-admin:local .

k8s-load: ## Load local images into kind cluster (KIND_CLUSTER)
	$(KIND) load docker-image durapay-api:local --name $(KIND_CLUSTER)
	$(KIND) load docker-image durapay-worker:local --name $(KIND_CLUSTER)
	$(KIND) load docker-image durapay-admin:local --name $(KIND_CLUSTER)

k8s-apply: ## Apply local kustomize overlay to current kubectl context
	cp migrations/*.sql $(K8S_OVERLAY)/migrations/
	-$(KUBECTL) -n $(K8S_NS) delete job migrate --ignore-not-found
	$(KUBECTL) apply -k $(K8S_OVERLAY)

k8s-wait: ## Wait for migrate job and deployments
	$(KUBECTL) -n $(K8S_NS) wait --for=condition=complete job/migrate --timeout=180s
	$(KUBECTL) -n $(K8S_NS) rollout status deploy/postgres --timeout=120s
	$(KUBECTL) -n $(K8S_NS) rollout status deploy/nats --timeout=120s
	$(KUBECTL) -n $(K8S_NS) rollout status deploy/api --timeout=180s
	$(KUBECTL) -n $(K8S_NS) rollout status deploy/worker --timeout=180s
	$(KUBECTL) -n $(K8S_NS) rollout status deploy/admin --timeout=180s

k8s-up: ## Fresh local stack: down, build, load, apply, wait, port-forward
	@$(MAKE) k8s-down
	@$(MAKE) k8s-build
	@$(MAKE) k8s-load
	@$(MAKE) k8s-apply
	@$(MAKE) k8s-wait
	@./scripts/k8s_port_forward.sh start
	@echo '{"level":"info","msg":"k8s local stack ready","ns":"$(K8S_NS)","api":"http://localhost:18081","admin":"http://localhost:18082"}'

k8s-down: ## Stop port-forward and delete local kustomize overlay
	-./scripts/k8s_port_forward.sh stop
	-$(KUBECTL) delete -k $(K8S_OVERLAY) --ignore-not-found
	-$(KUBECTL) -n $(K8S_NS) delete pvc postgres-data --ignore-not-found

k8s-status: ## Show pods/services/jobs in durapay namespace
	$(KUBECTL) -n $(K8S_NS) get pods,svc,deploy,job,pvc

k8s-logs: ## Follow logs (APP=api|worker|admin|postgres|nats)
	$(KUBECTL) -n $(K8S_NS) logs -l app=$(APP) -f --all-containers=true

k8s-pf: ## Port-forward api :18081 and admin :18082 (foreground)
	./scripts/k8s_port_forward.sh foreground

##@ Database

migrate: ## Apply database migrations
	$(COMPOSE) run --rm migrate

migrate-down: ## Rollback one database migration
	$(COMPOSE) run --rm migrate down 1

##@ Development

tidy: ## Tidy go modules
	$(GO) mod tidy

build: ## Build api, worker and admin binaries
	$(GO) build -o bin/api ./cmd/api
	$(GO) build -o bin/worker ./cmd/worker
	$(GO) build -o bin/admin ./cmd/admin

lint: ## Run golangci-lint
	golangci-lint run ./...

proto: ## Generate protobuf/gRPC code
	protoc --go_out=. --go-grpc_out=. api/proto/order/v1/order.proto

openapi: ## Show OpenAPI source path
	@echo "OpenAPI source: api/openapi/openapi.yaml"

##@ Testing

test: ## Run unit tests with coverage
	$(GO) test ./... -count=1 -cover

test-bdd: ## Run BDD tests
	$(GO) test ./test/bdd -count=1 -v

test-e2e: ## Run end-to-end tests
	$(GO) test ./test/e2e -count=1 -v -tags=e2e

chaos: ## Run worker kill chaos script
	./scripts/chaos_worker_kill.sh
