# Learn Apache Cassandra 5, hands-on

A free, self-paced learning path for **open-source Apache Cassandra 5.0**. You learn by running
a real cluster on your own machine, breaking it on purpose, and finding out why it behaved the
way it did.

Each unit has the theory you need, a lab with real output, and questions with answers. You do
not need to know Cassandra already.

## Quick start

You need Docker with Compose v2, `make`, and about 6 GB of memory for Docker.

```bash
make up        # one node, ready when the command returns
make status    # should show UN (Up, Normal)
make cql       # opens cqlsh
```

## Versions

Labs target **Cassandra 5.0.9**.
