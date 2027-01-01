# Local cluster with Docker

Used for most labs. Run everything from the repo root.

| Command | What it does |
|---|---|
| `make up` | One node |
| `make cluster` | Three nodes, joining one at a time |
| `make status` | `nodetool status` |
| `make cql N=2` | `cqlsh` on node 2 |
| `make stop N=3` / `make start N=3` | Take a node down and bring it back |
| `make down` | Remove containers, keep data |
| `make reset` | Remove containers and **all lab data** |

## Requirements

Docker with Compose v2. Give Docker about 6 GB of memory for three nodes. If a node
exits with code 137, it ran out of memory.

## Addresses

| Node | Address |
|---|---|
| cassandra-1 | 172.28.0.11 (also `127.0.0.1:9042` on your machine) |
| cassandra-2 | 172.28.0.12 |
| cassandra-3 | 172.28.0.13 |
| cassandra-4 | 172.28.0.14 (only in labs that add a node) |

The addresses are fixed so you can match `nodetool` output to containers. If the subnet
clashes with one of yours, change it in `compose.yaml`.

## Python and Go

Some labs use code. These open a shell in a container that can reach all nodes, with this
repo mounted:

```bash
docker compose -f infra/docker/compose.yaml run --rm python
docker compose -f infra/docker/compose.yaml run --rm go
```

## Settings

Set these in your shell or in `infra/docker/.env`: `CASSANDRA_VERSION`, `MAX_HEAP_SIZE`,
`HEAP_NEWSIZE`, `CQL_PORT`.

## Why one rack?

It is tempting to give each container its own rack. Cassandra 5.0 plans token ownership
for three replicas by default. If it finds more than one rack but fewer than three, it can
refuse to assign tokens ("Token allocation failed: the number of racks..."). One rack
avoids that. In production, use one rack or at least as many racks as replicas.

## Limits of this setup

All nodes share one machine, so this shows how Cassandra *behaves*, not how fast it is.
There is no authentication or encryption. Do not expose it to a network.
