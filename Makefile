.DEFAULT_GOAL := help
COMPOSE := docker compose -f infra/docker/compose.yaml
ALL := $(COMPOSE) --profile cluster
N ?= 1

.PHONY: help up cluster status cql shell logs stop start kill down reset check

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z]+:.*## / {printf "  make %-9s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo "  Add N=2 or N=3 to cql, shell, status, logs, stop, start and kill to pick a node."

up: ## Start one node and wait until it is ready
	$(COMPOSE) up -d --wait --wait-timeout 600

cluster: ## Start three nodes, one after another
	$(ALL) up -d --wait --wait-timeout 1200

status: ## Show cluster status as seen by node N
	docker exec cassandra-$(N) nodetool status

cql: ## Open cqlsh on node N
	docker exec -it cassandra-$(N) cqlsh

shell: ## Open a shell on node N
	docker exec -it cassandra-$(N) bash

logs: ## Follow the log of node N
	docker logs -f --tail 100 cassandra-$(N)

stop: ## Stop node N cleanly
	docker stop cassandra-$(N)

start: ## Start node N again
	docker start cassandra-$(N)

kill: ## Kill node N, as a crash would
	docker kill cassandra-$(N)

down: ## Remove the containers, keep the data
	$(ALL) down

reset: ## Remove the containers AND all lab data
	$(ALL) down -v

check: ## Validate the Compose file
	$(ALL) config -q && echo "compose file OK"
