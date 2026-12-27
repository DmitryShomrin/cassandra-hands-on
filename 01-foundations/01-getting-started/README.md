# Unit 1: Getting started

**Cluster:** one node, `make up`

## What you will learn

- Start Cassandra and check that it is healthy
- Look inside a node with system and virtual tables
- Create a keyspace and a table, then write and read rows
- See why some queries that look normal in SQL are refused
- Check that written data survives a crash

## Theory

**Cassandra is a distributed database without a main server.** Every node can accept reads
and writes. Here you run a single node, so you can meet the basic objects first.

| Term | Meaning |
|---|---|
| Node | One running Cassandra instance |
| Cluster | Nodes working together as one database |
| Keyspace | A group of tables with a shared replication setting |
| Table | Rows with a defined set of columns and a primary key |
| CQL | The query language. Looks like SQL, but has no joins |
| `cqlsh` | Command-line client for CQL |
| `nodetool` | Command-line tool for operating a node |

**Replication belongs to the keyspace.** You state how many copies of each row to keep per
datacenter. With one node, the only sensible answer is one.

### How a write is kept safe

Each write goes to two places on the node:

```text
             +--> commit log (file on disk)    read only after a crash
write -------+
             +--> memtable (memory) --flush--> SSTable (file on disk)
```

- The **commit log** is a file that new writes are added to the end of. All tables share it.
  Its only job is recovery.
- A **memtable** holds recent writes in memory, sorted. Usually there is one per table.
- An **SSTable** is a data file on disk. It never changes once written.

Two different things happen "later", and they are easy to mix up:

| | Commit log **sync** | Memtable **flush** |
|---|---|---|
| What it does | Makes sure recent commit log entries are really on the disk | Writes a memtable out as a new SSTable |
| When | Every 10 seconds by default | When memtables use too much memory, when the commit log gets too big, or when you run `nodetool flush` |
| Why | To survive a power loss | To free memory and commit log space |

So a memtable flush is normally triggered by *size*, not by a clock. On a quiet node, data
can stay in the memtable for a long time.

**Why does the commit log need a sync, if it is already a file on disk?** When a program
writes to a file, the operating system first keeps the data in its own memory, the *page
cache*, because disks are slow. A sync tells it to put that data on the physical disk now.

By default Cassandra does not wait for this. It confirms the write to the client at once and
syncs in the background. So a write from a moment ago can be in three places:

| Where | Cassandra process crashes | Machine loses power |
|---|---|---|
| Memtable, in Cassandra's own memory | Lost | Lost |
| Commit log entry in the page cache, in the operating system's memory | **Survives** | Lost |
| Commit log entry on the physical disk, once synced | Survives | **Survives** |

**If only Cassandra crashes**, its memory is gone, and the memtables with it. The page cache
belongs to the operating system, which is still running, so the commit log entries are safe
and still get written to disk. On restart, Cassandra reads the commit log and rebuilds the
memtables from it.

**If the whole machine stops**, for example in a power cut, the page cache is gone too. Only
what was already synced is left, so you may lose about 10 seconds of writes, sometimes more.

#### How the page cache reaches the disk

If Cassandra has crashed, who writes those commit log entries to disk? The operating system's
kernel, which does this for every program.

- **Dirty pages.** When a program changes file data, the kernel marks the changed pages in the
  page cache as *dirty*: newer than the copy on disk. Background threads in the kernel write
  dirty pages out, on Linux typically within about 30 seconds. The program that made the
  change does not need to be running.
- **What a sync adds.** The write would happen anyway. A sync means "do it now, and tell me
  when it is done", so Cassandra knows from which point its data is safe.
- **Pages belong to the file, not to the process.** A process's private memory, such as a
  memtable, is freed when the process ends. Page cache pages stay.
- **A new process sees the same data.** After a restart, Cassandra opens the commit log file
  and reads it as usual. The kernel answers from the page cache if the pages are still there,
  and from the disk if not. Cassandra cannot tell the difference.

Containers do not have a kernel of their own. They use the kernel of the machine they run on,
or of Docker's virtual machine on macOS and Windows. Killing a container therefore leaves the
page cache intact.

To see how much data is waiting to be written:

```bash
docker exec cassandra-1 grep -E '^(Dirty|Writeback):' /proc/meminfo
```

`Dirty` is waiting, `Writeback` is being written right now. The numbers cover the whole
machine, not only Cassandra.

#### Choosing when to sync

The setting is `commitlog_sync` in `cassandra.yaml`:

- `periodic` (default): confirm at once, sync every `commitlog_sync_period`.
- `batch`: confirm only after the sync. Safer, but each write waits for the disk.
- `group`: like `batch`, but collects writes for a short time and syncs them together.

Most clusters keep `periodic` and rely on replication. If one machine loses its last seconds
of writes, other replicas on other machines still have them.

Once a memtable has been flushed, its part of the commit log is no longer needed and can be
removed.

### Tokens and `num_tokens`

Cassandra turns each partition key into a number called a *token*. The full range of tokens
is divided between the nodes, and each node stores the data for its share.

`num_tokens` says how many separate pieces of the range a node takes. The default is 16. You
can see it in the `Tokens` column of `nodetool status`. Many small pieces are easier to
spread evenly than one large piece when nodes join or leave. Unit 2 shows tokens in action.

### System keyspaces

Cassandra keeps information about itself in tables that you can read with normal CQL. They
live in keyspaces whose names start with `system`:

| Keyspace | What it holds | Where |
|---|---|---|
| `system` | This node's own state, and what it knows about other nodes | Each node has its own |
| `system_schema` | Definitions of all keyspaces, tables and columns | Each node has its own copy |
| `system_auth` | Users, roles and permissions | Replicated |
| `system_distributed` | Shared history, such as past repairs | Replicated |
| `system_traces` | Results of query tracing | Replicated |
| `system_views` | Virtual tables: live information about this node | Not stored |
| `system_virtual_schema` | Definitions of the virtual tables | Not stored |

Read them freely, but do not change them by hand.

**A virtual table looks like a table but has no data on disk.** When you query it, the node
builds the answer from its current state. Three things follow:

- It describes **only the node you are connected to**. Ask another node and you may get a
  different answer.
- It is read-only.
- It works with any CQL client, so you need no extra tool.

Useful virtual tables in `system_views`:

| Table | What it shows |
|---|---|
| `settings` | Current configuration values |
| `clients` | Connected clients |
| `caches` | Cache size and hit rate |
| `thread_pools` | Running and waiting internal tasks |
| `sstable_tasks` | Compactions in progress |
| `disk_usage` | Disk space per table |

## Lab

### 1. Start a node

```bash
make up
make status
```

The line for your node starts with `UN`: **U**p and **N**ormal. Unit 2 explains the other
columns.

```bash
$ make status
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load        Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  114.64 KiB  16      100.0%            d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
```

### 2. Look around

```bash
make cql
```

List the keyspaces. On a new node you see only system ones:

```cql
cqlsh> DESCRIBE KEYSPACES;

system       system_distributed  system_traces  system_virtual_schema
system_auth  system_schema       system_views 
```

Tables are written as `keyspace.table`. So `system.local` means the table `local` in the
keyspace `system`. You can leave out the keyspace only after choosing one with `USE`.

```
system . local
  |        |
keyspace  table
```

Ask the node about itself. `local` is a normal table with one row, describing the node you are
connected to:

```cql
cqlsh> SELECT cluster_name, data_center, release_version FROM system.local;

 cluster_name  | data_center | release_version
---------------+-------------+-----------------
 cassandra-lab |         dc1 |           5.0.9
```

The following query will fail:

```bash
cqlsh> SELECT cluster_name, data_center, release_version FROM system;
InvalidRequest: Error from server: code=2200 [Invalid query] message="No keyspace has been specified. USE a keyspace, or explicitly specify keyspace.tablename"
```

In `FROM system`, Cassandra read system as a table name. You hadn't said which keyspace to look in, so it answered "No keyspace has been specified".

You can choose a keyspace first and then leave it out:

```cql
USE system;
SELECT cluster_name, data_center, release_version FROM local;
```

Now list the virtual tables and look at one of them:

```cql
cqlsh> USE system_views;
cqlsh:system_views>
cqlsh:system_views> DESCRIBE TABLES;

batch_metrics                     pending_hints             
caches                            permissions_cache_keys    
cidr_filtering_metrics_counts     queries                   
cidr_filtering_metrics_latencies  repair_jobs               
clients                           repair_participates       
coordinator_read_latency          repair_sessions           
coordinator_scan_latency          repair_validations        
coordinator_write_latency         repairs                   
cql_metrics                       roles_cache_keys          
credentials_cache_keys            rows_per_read             
disk_usage                        sai_column_indexes        
gossip_info                       sai_sstable_index_segments
internode_inbound                 sai_sstable_indexes       
internode_outbound                settings                  
jmx_permissions_cache_keys        snapshots                 
local_read_latency                sstable_tasks             
local_scan_latency                streaming                 
local_write_latency               system_logs               
max_partition_size                system_properties         
max_sstable_duration              thread_pools              
max_sstable_size                  tombstones_per_read       
network_permissions_cache_keys 
cqlsh:system_views>
cqlsh:system_views>
cqlsh:system_views> DESCRIBE TABLE settings;

/*
Warning: Table system_views.settings is a virtual table and cannot be recreated with CQL.
Structure, for reference:
VIRTUAL TABLE system_views.settings (
    name text PRIMARY KEY,
    value text
) WITH comment = 'current settings';
*/
```

`DESCRIBE TABLE` prints the CQL that would create the table. A virtual table is built into
Cassandra, so you cannot create it yourself, and that is all the warning means. The useful part
is the structure: `settings` has two text columns, `name` and `value`. `name` is the primary
key, so you can look up a setting by its name.

Read the settings from the theory section:

```cql
SELECT name, value FROM system_views.settings WHERE name = 'num_tokens';
SELECT name, value FROM system_views.settings WHERE name = 'commitlog_sync';
SELECT name, value FROM system_views.settings WHERE name = 'commitlog_sync_period';
```

`num_tokens` should match the `Tokens` column from step 1.

### 3. Create a keyspace and a table

```cql
CREATE KEYSPACE getting_started
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 1};

USE getting_started;

CREATE TABLE books (
  isbn   text PRIMARY KEY,
  title  text,
  author text,
  year   int
);
```

`dc1` must match the `data_center` value from step 2 exactly.

```cql
cqlsh:getting_started> DESCRIBE TABLE books;

CREATE TABLE getting_started.books (
    isbn text PRIMARY KEY,
    author text,
    title text,
    year int
) WITH additional_write_policy = '99p'
    AND allow_auto_snapshot = true
    AND bloom_filter_fp_chance = 0.01
    AND caching = {'keys': 'ALL', 'rows_per_partition': 'NONE'}
    AND cdc = false
    AND comment = ''
    AND compaction = {'class': 'org.apache.cassandra.db.compaction.SizeTieredCompactionStrategy', 'max_threshold': '32', 'min_threshold': '4'}
    AND compression = {'chunk_length_in_kb': '16', 'class': 'org.apache.cassandra.io.compress.LZ4Compressor'}
    AND memtable = 'default'
    AND crc_check_chance = 1.0
    AND default_time_to_live = 0
    AND extensions = {}
    AND gc_grace_seconds = 864000
    AND incremental_backups = true
    AND max_index_interval = 2048
    AND memtable_flush_period_in_ms = 0
    AND min_index_interval = 128
    AND read_repair = 'BLOCKING'
    AND speculative_retry = '99p';
```

### 4. Write and read

```cql
INSERT INTO books (isbn, title, author, year)
  VALUES ('b-001', 'The Clockwork Harbour', 'M. Lind', 2019);
INSERT INTO books (isbn, title, author, year)
  VALUES ('b-002', 'Notes on Rivers', 'A. Okafor', 2021);

SELECT * FROM books WHERE isbn = 'b-001';
```

Now insert the first key again, with different values:

```cql
INSERT INTO books (isbn, title, year) VALUES ('b-001', 'The Clockwork Harbor', 2020);
SELECT * FROM books WHERE isbn = 'b-001';
```

There is no "duplicate key" error. In Cassandra, `INSERT` writes the values whether or not
the row exists. The author is still there, because you did not write that column.

### 5. Ask a question the table cannot answer

```bash
cqlsh:getting_started> SELECT * FROM books WHERE author = 'A. Okafor';
InvalidRequest: Error from server: code=2200 [Invalid query] message="Cannot execute this query as it might involve data filtering and thus may have unpredictable performance. If you want to execute this query despite the performance unpredictability, use ALLOW FILTERING"
```

Cassandra refuses and mentions `ALLOW FILTERING`. The table is organised by `isbn`, so
finding an author means reading everything. That is harmless with two rows and painful with
two billion. Cassandra makes you say explicitly that you accept the cost.

The usual fix is a second table organised by author. Unit 2 explains why.

### 6. Break it

Write a row and crash the node straight away. The row is only in the memtable and the commit
log, and the commit log may not be synced yet. **Before you look, predict:** will the row
still be there?

```cql
INSERT INTO books (isbn, title, author, year)
  VALUES ('b-003', 'A Short Crash', 'You', 2026);
EXIT
```

```bash
make kill
make up
docker logs cassandra-1 2>&1 | grep -i replay | tail -5
make cql
```

```cql
SELECT * FROM getting_started.books;
```

The row is back. The log lines show the node replaying its commit log at startup.

**What happened, step by step:**

1. Your `INSERT` went to the commit log and to the memtable, and Cassandra confirmed it.
2. `make kill` ended the process at once, with no chance to save anything. The memtable was
   lost.
3. The commit log entry survived. It was in the page cache or already on disk, and neither
   depends on the Cassandra process.
4. On startup, Cassandra read the commit log and applied again every write that was not yet in
   an SSTable. This is the *replay*. The writes went into new memtables.
5. Cassandra then flushed those memtables, so your row is now in an SSTable on disk.
6. Only after that did the node start accepting queries.

The log line looks like this:

```text
CommitLog.java:210 - Log replay complete, 52 replayed mutations in 310 ms
```

A *mutation* is a write as Cassandra sees it internally. The number is higher than the number
of rows you inserted, because Cassandra also writes to its own system tables, for example when
you create a keyspace or a table. Your number will differ.

You did not have to wait for the 10-second sync, because only the process stopped. The
operating system kept running and still had the data. In a power cut, the page cache would be
lost too, and with it any write that was not synced yet.

### 7. Clean up

```cql
DROP KEYSPACE getting_started;
```

Keep the node running for Unit 2, or stop it with `make down`.

## Questions

**1. Why did the second `INSERT` with the same key not fail?**

<details><summary>Answer</summary>

Checking whether a row exists would need a read before every write, and in a cluster it
would need agreement between replicas. Cassandra skips that by default. Each column value
has a timestamp and the newest one wins. `INSERT ... IF NOT EXISTS` does the check, at a
clear cost in speed.

</details>

**2. What is the difference between the commit log and an SSTable?**

<details><summary>Answer</summary>

The commit log is an append-only record used only for recovery. SSTables hold the data
itself, sorted, and serve reads. Once a memtable is flushed to an SSTable, its part of the
commit log is no longer needed.

</details>

**3. When is `ALLOW FILTERING` acceptable?**

<details><summary>Answer</summary>

When the amount of data read is small and known, for example filtering inside one small
partition, or a one-off check on a tiny table. In regular application queries it usually
means the table does not fit the query.

</details>

**4. A node confirms a write, and two seconds later its machine loses power. Is the write
lost?**

<details><summary>Answer</summary>

On that node, possibly. With the default settings, the commit log may not have been synced
yet. If the keyspace has several replicas, the other nodes that received the write still have
it.

</details>

**5. You query `system_views.clients` on node 1. Do you see everyone connected to the
cluster?**

<details><summary>Answer</summary>

No. A virtual table describes only the node that answers. For the whole cluster, you would
have to ask each node.

</details>

## Further reading

- [Storage engine: commit log, memtables and SSTables](https://cassandra.apache.org/doc/5.0/cassandra/architecture/storage-engine.html)
- [Virtual tables](https://cassandra.apache.org/doc/5.0/cassandra/managing/operating/virtualtables.html)
- [CQL reference](https://cassandra.apache.org/doc/5.0/cassandra/developing/cql/index.html)
- Video: [Quick Wins, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=zVKdxbKyshI). Made for an older version of
  Cassandra, but the ideas still apply
