# Unit 5: Node

**Cluster:** three nodes, `make cluster`

## What you will learn

- What a node really is: a process with memory, files and network ports
- Which data is where, and what survives when the node stops
- Read `nodetool info` and find out how a node is doing
- See what a node is busy with
- Stop a node properly, and why it matters

## Theory

### What a node is

A node is **one running Cassandra process**, together with its files. The process is a Java program, so it
runs inside a *Java virtual machine* (JVM). Everything you have done so far happened in three such processes.

```text
                 +----------------- node ------------------+
 clients         |  Cassandra process (JVM)                |
 port 9042 ----> |    heap:      memtables, working data   |
                 |    off-heap:  memory outside Java's heap|
 other nodes     |                                         |
 port 7000 <---> |  Files on a local disk                  |
                 |    commit log, SSTables, hints          |
 nodetool        +-----------------------------------------+
 port 7199 ---->    page cache: belongs to the operating system
```

Usually there is one node per server or virtual machine. In our lab there is one per container.

**All nodes are equal.** There is no main node with special tasks. Each one can answer any query, as you saw
in Unit 2, and each one does the same work for its own part of the data.

### What it keeps in memory

| Memory | What it is used for | When the process ends |
|---|---|---|
| **Heap** | Java's own memory: memtables and everything the node works with at the moment | Gone |
| **Off-heap** | Memory that Cassandra manages itself, outside the heap: for example helper data for finding rows in SSTables | Gone |
| **Page cache** | Recently used parts of files. It belongs to the operating system, as explained in Unit 1 | Stays |

The heap has a fixed maximum size.

#### Garbage collection, and why a node can pause

Handling a query leaves objects in the heap that nobody needs afterwards. Cassandra does not remove them itself.
Java does it from time to time: it searches the heap, finds what is no longer used and frees that memory. This is
called *garbage collection* (GC).

During parts of this work, nothing in the heap may change, so Java **stops all threads of the program**. For that
moment, the node does nothing at all: it reads nothing, writes nothing and answers nobody. Queries that arrive
have to wait. Then all threads continue as if nothing had happened.

```text
queries:   ||||||||||         ||||||||||||||||         |||||||
node:      working   | pause |     working     | pause | working
```

How much this matters depends on how full the heap is:

| Heap | What happens | What you notice |
|---|---|---|
| Plenty of free space | Short pauses, not often | Nothing |
| Almost full | Java has to collect again and again, and frees little each time | Slow queries, timeouts. If a pause is long enough, other nodes may even think that this node is down |
| Full, and nothing can be freed | Java cannot go on | See below |

This is why the heap is one of the first things to look at when a node is slow.

#### What if the heap is full?

Java reports an `OutOfMemoryError`. After that, nobody can be sure that the program still works correctly: some
part of it may have stopped in the middle of its work. For a database, a node that stops is better than a node that
continues in an unknown state. So by default, Cassandra tells Java to run `kill -9` on the process.

That is a crash like the one in Unit 1. The memtables are gone, confirmed writes are still in the commit log, and
the other replicas keep answering. But the cause is still there, and the node may crash again soon. Common causes
are very large partitions, queries that read too much at once, or a heap that is too small for the load.

**Containers are an exception.** In our lab, Cassandra is process number 1 in its container, as you will see in
step 2. Linux protects process 1 from a `kill` that comes from inside the same container, so the node may keep
running after an `OutOfMemoryError`, although it is damaged. If you find this error in the log, restart the node
yourself.

**Exit code 137 is something else.** It means that the container was killed from outside: by you with `make kill`, or
by the operating system because the *whole machine* had too little memory. In the second case, the heap may have been
fine. Give Docker more memory, or the nodes a smaller heap.

#### How much heap?

More heap is not always better. The rest of the machine's memory is not wasted: it becomes page cache, and
that makes reads faster.

### What it keeps on disk

| Directory in `/var/lib/cassandra` | Contents |
|---|---|
| `data` | SSTables, in one directory per table |
| `commitlog` | Recent writes, for recovery after a crash |
| `hints` | Writes kept for other nodes that are down. Unit 13 is about them |
| `saved_caches` | Saved copies of caches, so that they are not empty after a restart |

**Use local disks, and SSDs if possible.** Cassandra reads and writes a lot, and it already keeps copies on
other nodes. Storage that is shared over the network adds delay to every operation. It can also become one
single thing on which all your nodes depend, and that is exactly what Cassandra is built to avoid.

### Which ports it uses

| Port | Who connects | What for |
|---|---|---|
| 9042 | Applications and `cqlsh` | CQL queries |
| 7000 | Other nodes | Copying data, gossip |
| 7199 | `nodetool` | Administration, through a Java interface called JMX. By default only from the same machine |

Port 7199 is the reason why you run `nodetool` *inside* the container.

### How it divides the work

A node does many things at once: it answers reads, accepts writes, flushes memtables and merges SSTables. Each
kind of work has its own group of threads, called a *thread pool*, with a limited size. By default, for example, a
node works on at most 32 reads and 32 writes at the same moment.

#### What happens when more work arrives

Think of a shop with 32 checkouts. Customer number 33 has to wait in line:

```text
arriving        waiting in the queue        being worked on
reads  ----->   [ r r r r r r r ]  ----->   32 threads  ----->  answer
                 pending                     active
```

| Situation | What you see | Is it a problem? |
|---|---|---|
| Work arrives more slowly than it is done | `pending` is 0 | No |
| A short peak | `pending` goes up, and back to 0 | No. This is what a queue is for |
| Work arrives faster than it is done | `pending` keeps growing | Yes |

In the last case, waiting makes everything worse. A read that takes 2 milliseconds, but waits for 3 seconds, takes 3
seconds for the application.

A queue cannot grow forever. A request that has waited longer than its timeout is thrown away, because the client has
stopped waiting for it anyway. By default, that is 5 seconds for reads and 2 seconds for writes. Cassandra counts these
as *dropped* messages. A dropped write is not lost for good, because other replicas usually have it, but this replica
is now missing data until a repair or another mechanism brings it back.

#### Which queue tells you what

| Pool with a growing queue | The node cannot keep up with | Typical causes |
|---|---|---|
| `ReadStage` | Reads | Slow disk, too little page cache, very large partitions, rows spread over many SSTables |
| `MutationStage` | Writes | Too many writes for the CPU, or a hot partition |
| `MemtableFlushWriter` | Writing memtables to disk | Slow disk. If memory for memtables runs out, writes have to wait too |
| `CompactionExecutor` | Merging SSTables | More writes than the disk can merge. Reads get slower later, because there are more SSTables |
| `Native-Transport-Requests` | Requests from clients | Usually a result of one of the others |

Often one problem causes several queues. A slow disk can delay flushes, then writes, then client requests. So do not stop
at the first queue you see: look for the one that explains the others.

#### Troubleshooting, step by step

1. **Is it one node or all of them?** Compare the nodes. If only one is slow, suspect a hot partition or a problem with
   that machine. If all are slow, the whole cluster has too much work, or the queries are too expensive.
2. **Which queue grows?** Run `nodetool tpstats` several times, a few seconds apart. One number says little. What counts
   is whether `Pending` keeps going up. At the end, it also lists the dropped messages.
3. **Is it a pause?** If *all* queues grow at the same moment and then empty again, the node was probably pausing. Check
   `nodetool gcstats`.
4. **What is scarce, CPU or disk?** Use the tools of the operating system, such as `top` and `iostat`, or your monitoring.
5. **Which table is it?** `nodetool tablestats` shows latency, number of SSTables and the largest partition for each table.
6. **Fix the cause:**

| Cause | What helps |
|---|---|
| Hot or very large partition | A better partition key, or bucketing, as in Unit 2 |
| Expensive queries, such as `ALLOW FILTERING` | A table made for the query |
| A client that sends too much at once | Limit the number of parallel requests in the application |
| Slow or full disk | Faster local disks, more nodes |
| Generally too much work | More nodes |

**Do not simply raise the number of threads.** If the disk is the bottleneck, 64 threads do not make it faster. They only
compete for the same disk, and use more memory.

### How much can one node handle?

You will find many numbers for this, such as thousands of operations per second and core, or a few terabytes
of data. Treat them as rough hints. The answer depends on your data, your queries and your hardware, and the
only reliable way is to measure. The Operations track covers that.

The amount of data has a practical limit too: when a node breaks, a new one has to copy all of its data from
the others. With several terabytes, that takes many hours.

### Stopping a node

There are two ways for a node to stop:

- **A crash:** the process ends at once. Memtables are lost, and the node rebuilds them from the commit log
  when it starts, as you saw in Unit 1.
- **A clean stop:** the node finishes its work first. The command `nodetool drain` makes it stop accepting
  requests and flush all memtables. After that, there is nothing left to rebuild.

Are writes lost that the node has already confirmed to a client?

| What stops | Confirmed writes on this node | Why |
|---|---|---|
| Cassandra, after `drain` | Safe | Everything is in SSTables |
| Only Cassandra, in a crash | Safe | The memtables are gone, but the commit log entries are in the page cache or on disk. The operating system is still running and keeps them |
| The whole machine, for example in a power cut | The last seconds may be lost | The page cache is gone too. Only what was already synced to the disk is left |

So a crash of Cassandra alone is no danger to your data. The difference to a clean stop is only what the node has to do
at the next start: replay the commit log, or almost nothing. `drain` is the usual step before maintenance and upgrades.

Even in the last case, the data is normally not lost for the cluster, because other replicas on other machines have it.

### `nodetool`

`nodetool` talks to **one** node, the one you run it on. Some commands describe only that node. Others describe
the cluster, but *as this node sees it*.

| Command | Shows |
|---|---|
| `nodetool info` | This node: memory, caches, uptime |
| `nodetool status` | All nodes, as seen by this one |
| `nodetool describecluster` | Name, schema version and settings of the cluster |
| `nodetool tablestats` | Numbers for each table on this node |
| `nodetool tpstats` | Thread pools: what is running and waiting |

## Lab

### 1. Start the cluster

```bash
make cluster
make status
```

Wait for three lines starting with `UN`.

### 2. Find the process

In a container, the main process has the number 1. Look at how it was started:

```bash
docker exec cassandra-1 sh -c "tr '\0' '\n' < /proc/1/cmdline | grep -E '^-Xm|CassandraDaemon'"
```

<details><summary>What does this command do?</summary>

| Part | Meaning |
|---|---|
| `docker exec cassandra-1` | Run something inside the container |
| `sh -c "..."` | Start a shell there. It is needed for `<` and <code>&#124;</code>, which otherwise your own computer would handle |
| `/proc/1/cmdline` | A file in which Linux shows the command that started process 1, with all its options |
| `tr '\0' '\n' <` | In that file, the options are separated by an invisible character, `\0`. `tr` replaces it with a line break, so each option gets its own line |
| `grep -E '...'` | Show only the lines that match. Cassandra has dozens of options, and we need three |
| `^-Xm` | Lines that start with `-Xm`: the heap options |
| `CassandraDaemon` | The line with the name of the Java program |

`/proc` is not a real directory on disk. Linux creates its contents when you read it, much like Cassandra does with
virtual tables. To see all options, leave out the `grep` part.

</details>

You should see `CassandraDaemon`, the Java program that *is* the node, and these two options:

- `-Xms`: the size of the heap at the start
- `-Xmx`: its maximum size

Both come from `MAX_HEAP_SIZE` in `infra/docker/compose.yaml`. The values are the same, so that the heap does not
have to grow while the node is working.

### 3. Ask the node how it is

```bash
docker exec cassandra-1 nodetool info
```

<details><summary>Example output</summary>

```text
ID                     : d61e2901-d6b0-4753-81e3-db6eb2e83cf0
Gossip active          : true
Native Transport active: true
Load                   : 327.02 KiB
Uncompressed load      : 423.31 KiB
Generation No          : 1798636704
Uptime (seconds)       : 705
Heap Memory (MB)       : 98.94 / 512.00
Off Heap Memory (MB)   : 0.00
Data Center            : dc1
Rack                   : rack1
Exceptions             : 0
Key Cache              : entries 22, size 1.82 KiB, capacity 25 MiB, 217 hits, 238 requests, 0.912 recent hit rate, 14400 save period in seconds
Row Cache              : entries 0, size 0 bytes, capacity 0 bytes, 0 hits, 0 requests, NaN recent hit rate, 0 save period in seconds
Counter Cache          : entries 0, size 0 bytes, capacity 12 MiB, 0 hits, 0 requests, NaN recent hit rate, 7200 save period in seconds
Network Cache          : size 8 MiB, overflow size: 0 bytes, capacity 32 MiB
Percent Repaired       : 100.0%
Token                  : (invoke with -T/--tokens to see all 16 tokens)
Bootstrap state        : COMPLETED
Bootstrap failed       : false
Decommissioning        : false
Decommission failed    : false
```

</details>

The most useful lines:

| Line | Meaning |
|---|---|
| `Gossip active` | Whether it talks to other nodes |
| `Native Transport active` | Whether it accepts clients |
| `Load` | Data on disk, as in `nodetool status` |
| `Uncompressed load` | How large that data would be without compression |
| `Generation No` | When the node was started, in seconds since 1970. Other nodes use it to notice a restart |
| `Uptime` | Seconds since the start |
| `Heap Memory (MB)` | Used / maximum |
| `Off Heap Memory (MB)` | Memory used outside the heap |
| `Exceptions` | Unexpected errors since the start. Should be 0 |
| `Key Cache` | Remembers where partitions start in the SSTables. A `recent hit rate` of 0.912 means that 91% of the lookups were answered from memory |
| `Percent Repaired` | How much of the data on disk is marked as repaired. See below |
| `Token` | How many vnodes the node has. `nodetool info -T` lists them |
| `Bootstrap state` | `COMPLETED`: the node has fully joined the cluster |

**Is `Percent Repaired: 100.0%` good news?** Not here. The line counts only data in SSTables, and only in keyspaces with
at least two copies. This node has no such data yet, and then the line says 100%.

There are two kinds of repair. An *incremental* repair marks the data it has compared, so that the next one can skip it.
A *full* repair compares everything. This line is about the marks. So a low number does not mean that data is damaged or
missing. It means that much of it has not been through an incremental repair yet. It is useful only if you use
incremental repairs, and the Operations track covers them.

**Which caches are used?** Only some are on by default:

| Cache | Contents | Default |
|---|---|---|
| Key cache | Positions of partitions in SSTables | On, 5% of the heap, at most 100 MiB |
| Counter cache | Values of counter columns, a special type that you do not use yet | On, 2.5% of the heap, at most 50 MiB |
| Row cache | Whole rows | Off: capacity 0 |
| Chunk cache | Parts of SSTables, already decompressed | Off. In this case `nodetool info` does not list it at all |

Without the chunk cache, Cassandra leaves this job to the operating system: the page cache keeps recently used parts of
the files in memory.

Run it two or three times and watch `Heap Memory`. **Question:** why does it go up *and down*, although you are
not doing anything?

<details><summary>Answer</summary>

The node always has something to do, such as talking to the other nodes, and that uses memory. From time to
time, garbage collection frees what is no longer needed, and the number drops. A heap that goes up and down is
healthy. One that stays close to the maximum is not.

</details>

You can also see the garbage collection itself:

```bash
docker exec cassandra-1 nodetool gcstats
```

`Collections` is how often it ran since you last asked, and `Max GC Elapsed (ms)` is the longest time one of them
took. The first call covers the time since the node started, so run it twice.

### 4. Look at its files

```bash
docker exec cassandra-1 sh -c "du -sh /var/lib/cassandra/*"
```

<details><summary>Example output</summary>

```text
636K	/var/lib/cassandra/commitlog
2.6M	/var/lib/cassandra/data
4.0K	/var/lib/cassandra/hints
4.0K	/var/lib/cassandra/saved_caches
```

</details>

`hints` is empty, because no node has missed any writes. Now look at the commit log in two ways:

```bash
docker exec cassandra-1 sh -c "ls -lh /var/lib/cassandra/commitlog; du -h /var/lib/cassandra/commitlog/*.log"
```

<details><summary>Example output</summary>

```text
total 692K
-rw-r--r-- 1 cassandra cassandra 32M Dec 30 14:03 CommitLog-7-1798636671255.log
-rw-r--r-- 1 cassandra cassandra 32M Dec 30 13:17 CommitLog-7-1798636671256.log
688K	/var/lib/cassandra/commitlog/CommitLog-7-1798636671255.log
4.0K	/var/lib/cassandra/commitlog/CommitLog-7-1798636671256.log
```

</details>

**Question:** `ls` shows files of 32 MB, but `du` much less. How can both be right?

<details><summary>Answer</summary>

`ls` shows the size a file claims to have, and `du` the space it really uses on disk. Cassandra creates each commit log
file with its full size of 32 MB from the start, but Linux uses real disk space only for the parts that have been
written. Such a file is called *sparse*.

</details>

There are two files, because Cassandra prepares the next one in advance. In the example, it writes to the first, and the
second is still empty. When the first is full, it can continue without waiting for a new file to be created.

#### Dropped, but still there

```bash
docker exec cassandra-1 ls /var/lib/cassandra/data
```

If you have done the earlier units on this cluster, you see directories such as `partitions_lab`, although you dropped
those keyspaces.

**Question:** why are they still there?

<details><summary>Answer</summary>

Because of a safety net. Before Cassandra drops or truncates a table, it saves the table's SSTables as a *snapshot*, in a
subdirectory called `snapshots`. If the drop was a mistake, the data can still be recovered from there.

The setting is called `auto_snapshot`. It is on by default, and the documentation strongly advises to leave it on.

</details>

List the snapshots of this node:

```bash
docker exec cassandra-1 nodetool listsnapshots
```

<details><summary>Example output</summary>

```text
Snapshot Details:
Snapshot name                            Keyspace name   Column family name True size Size on disk Creation time            Expiration time
dropped-1798406733308-loans_by_member    clustering_lab  loans_by_member    6.61 KiB  6.61 KiB     2026-12-27T21:25:33.308Z
dropped-1798390687102-books_by_author    partitions_lab  books_by_author    16.21 KiB 16.21 KiB    2026-12-27T16:58:07.102Z
dropped-1798492612983-loans_by_member    drivers_lab     loans_by_member    22.1 KiB  22.1 KiB     2026-12-28T21:16:52.983Z
dropped-1798233230516-books              getting_started books              6.29 KiB  6.29 KiB     2026-12-25T21:13:50.516Z
dropped-1798390686979-books_wrong_key    partitions_lab  books_wrong_key    6.04 KiB  6.04 KiB     2026-12-27T16:58:06.979Z
truncated-1798381270557-books_by_author  partitions_lab  books_by_author    1.14 KiB  1.14 KiB     2026-12-27T14:21:10.558Z
dropped-1798406733412-loans_newest_first clustering_lab  loans_newest_first 6.65 KiB  6.65 KiB     2026-12-27T21:25:33.412Z

Total TrueDiskSpaceUsed: 0 bytes
```

</details>

| Column | Meaning |
|---|---|
| `Snapshot name` | Why it was made (`dropped` or `truncated`), when (in milliseconds), and the table |
| `Column family name` | The table. "Column family" is the old word for it |
| `Size on disk` | The size of all files in the snapshot |
| `True size` | Only the files that the table itself no longer has: about what you get back by deleting the snapshot |
| `Expiration time` | When it is deleted automatically. Empty means never |

The two sizes differ while the table still exists. A snapshot does not copy SSTables, it only adds a second name for the
same file (a *hard link*), so at first it takes almost no extra space. Here the tables are gone, so the sizes are equal.

**Do not trust the total.** It says 0 bytes, although the snapshots add up to about 65 KiB. It is calculated only from
tables that still exist, and these have been dropped. Add up the rows instead.

**Snapshots are never deleted automatically**, unless you configure it. On a real cluster, that is a common reason for a
disk that fills up although tables have been dropped. `Load` in `nodetool status` does not show it, so compare with `du`.

To delete all snapshots, on every node:

```bash
for n in 1 2 3; do
  docker exec cassandra-$n nodetool clearsnapshot --all
done
```

> This removes the safety net. In the lab that is fine. On a real cluster, first make sure that nobody needs the data any
> more. Empty directories may stay behind, and they do no harm.

### 5. Give it something to do

`cassandra-stress` comes with Cassandra and creates test data. This writes 100,000 rows into a table of its own,
`keyspace1.standard1`, with three copies:

```bash
docker exec cassandra-1 /opt/cassandra/tools/bin/cassandra-stress write n=100000 \
  -schema "replication(factor=3)" -rate threads=16 -node cassandra-1
```

<details><summary>Example output (shortened)</summary>

```text
Warming up WRITE with 25000 iterations...
Failed to connect over JMX; not collecting these stats
Running WRITE with 16 threads for 100000 iteration
...
Results:
Op rate                   :   22,539 op/s  [WRITE: 22,539 op/s]
Latency mean              :    0.6 ms [WRITE: 0.6 ms]
Latency median            :    0.4 ms [WRITE: 0.4 ms]
Latency 95th percentile   :    1.1 ms [WRITE: 1.1 ms]
Latency 99th percentile   :    2.8 ms [WRITE: 2.8 ms]
Latency 99.9th percentile :   23.5 ms [WRITE: 23.5 ms]
Latency max               :  134.9 ms [WRITE: 134.9 ms]
Total errors              :          0 [WRITE: 0]
Total GC count            : 0
Total operation time      : 00:00:04
```

</details>

- **Read the percentiles, not only the mean.** Half of the writes took 0.4 ms or less, but the slowest took 134.9 ms.
- **`Total GC count: 0` is not a result.** The tool could not connect over JMX, so it did not measure garbage collection.
  Use `nodetool gcstats` instead.
- **The warm-up counts too.** With it, the cluster gets 125,000 write requests, not 100,000.

While it runs, or straight after, look at the thread pools from another terminal:

```bash
docker exec cassandra-1 cqlsh -e "SELECT name, active_tasks, pending_tasks, completed_tasks FROM system_views.thread_pools"
```

| Pool | Work |
|---|---|
| `MutationStage` | Writes |
| `ReadStage` | Reads |
| `MemtableFlushWriter` | Flushing memtables |
| `CompactionExecutor` | Merging SSTables |
| `Native-Transport-Requests` | Requests from clients |

`MutationStage` should have completed far more tasks than `ReadStage`. If `pending_tasks` stays high for a long
time, the node cannot keep up with that kind of work.

**Is `pending_tasks` 0 everywhere?** That is normal here. The test uses 16 threads, and each sends its next request only
after it has got an answer. So only about 16 writes are on their way at any moment, and by default a node has 32 threads
for writes. There is nearly always a free one. The query also shows only a single moment of a test that lasts a few
seconds. Step 9 has a way to try for a queue.

`nodetool` shows the same pools, and at the end the dropped messages:

```bash
docker exec cassandra-1 nodetool tpstats
```

Run it a few times while `cassandra-stress` is working. **Question:** is it a problem if you see `Pending` at 20 for a
moment?

<details><summary>Answer</summary>

No. Look again a second later. If it is back to 0, it was a short peak, and the queue did its job. It would be a problem
if it were 20, then 200, then 2,000, or if the number of dropped messages went up.

</details>

### 6. Memory or disk?

**Predict:** where are the 100,000 rows now, in memory or in SSTables?

```bash
docker exec cassandra-3 nodetool tablestats keyspace1.standard1 | grep -E 'SSTable count|Space used \(live\)|Memtable data size|Memtable cell count'
```

<details><summary>Answer</summary>

In both. The memtable became too large during the test, so Cassandra flushed it, and more than once. Example:

```text
SSTable count: 2
Old SSTable count: 0
Space used (live): 18903911
Memtable cell count: 22785
Memtable data size: 6812715
```

Two flushes have written two SSTables with about 19 MB. The rows that came after the last flush are still in memory:
22,785 of them. (The name says "cell count", but it counts rows.)

**Why so early?** By default, memtables may use a quarter of the heap, and Cassandra flushes the largest one when about a
third of that is full. With our heap of 512 MB:

```text
512 MB / 4 = 128 MB for memtables       128 MB / 3 = about 43 MB  ->  flush
```

`Memtable data size` shows less than that, because it counts only the data. In memory, every row also needs space for
Java objects around it.

Your numbers will be different, depending on when the last flush was.

</details>

### 7. Break it: a crash

Write down the `Memtable cell count` of node 3 from step 6. Then crash the node while those rows are only in its
memory, and start it again:

```bash
make kill N=3
make start N=3
```

Repeat `make status` until it shows `UN` again. Then look at how much it had to rebuild:

```bash
docker logs cassandra-3 2>&1 | grep 'Log replay complete' | tail -1
```

**Predict:** will it replay all 100,000 rows?

<details><summary>Answer</summary>

No, only those that were not in an SSTable yet. In the example, `Memtable cell count` was 22,785 before the crash:

```text
INFO  [main] 2026-12-30T22:56:36,416 CommitLog.java:210 - Log replay complete, 23432 replayed mutations in 1034 ms
```

That is slightly more than 22,785, because the commit log is shared by all tables. The other 647 probably belong to
Cassandra's own system tables.

The node could not accept clients until the replay was finished. Here that took one second.

</details>

Run the command from step 6 again. **Predict:** what has changed?

<details><summary>Answer</summary>

```text
SSTable count: 3
Old SSTable count: 0
Space used (live): 24426444
Memtable cell count: 0
Memtable data size: 0
```

The memtable is empty, and there is one more SSTable. Cassandra put the rows back into a memtable during the replay, and
flushed it straight after. So the rows that existed only in memory before the crash are now safely on disk.

</details>

**Predict:** what does this line say now? In step 3 it was 100%.

```bash
docker exec cassandra-3 nodetool info | grep 'Percent Repaired'
```

<details><summary>Answer</summary>

Close to 0%. There are now 100,000 rows in SSTables, in a keyspace with three copies, and nobody has repaired them.
Nothing is wrong with the data.

</details>

### 8. Stop it properly

Fill the memtables again, so that the comparison is fair:

```bash
docker exec cassandra-1 /opt/cassandra/tools/bin/cassandra-stress write n=100000 \
  -schema "replication(factor=3)" -rate threads=16 -node cassandra-1
```

This time, drain node 3 first:

```bash
docker exec cassandra-3 nodetool drain
docker exec cassandra-3 nodetool info | grep -E 'Gossip active|Native Transport active'
make status
```

The process is still running, but the node has withdrawn: both lines say `false`, and node 1 sees it as `DN`. It
stays like this until you restart it.

<details><summary>Example output</summary>

```text
Gossip active          : false
Native Transport active: false

--  Address      Load       Tokens  Owns (effective)  Host ID                               Rack
UN  172.28.0.11  33.45 MiB  16      100.0%            d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
DN  172.28.0.13  23.52 MiB  16      100.0%            3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  33.49 MiB  16      100.0%            baa2361e-244d-4c96-ada0-47b517e89c2c  rack1
```

Node 3 seems to have less data than the others, but that is probably an old number. Nodes tell each other their `Load` only
about once a minute, and node 3 has stopped talking. Node 1 shows the last value it has heard.

</details>

```bash
make stop N=3
make start N=3
```

Wait for `UN`. **Predict:** how many mutations does it replay now?

```bash
docker logs cassandra-3 2>&1 | grep -iE 'replay' | tail -3
```

<details><summary>Answer</summary>

None, or only a few, however many rows were in the memtable. `drain` wrote all memtables to SSTables, so the commit log
had nothing left that was needed.

```text
INFO  [main] 2026-12-30T23:07:00,326 CommitLog.java:206 - Replaying /opt/cassandra/data/commitlog/CommitLog-7-1798671394192.log
INFO  [main] 2026-12-30T23:07:00,347 CommitLog.java:210 - Log replay complete, 0 replayed mutations in 20 ms
```

Cassandra still opens the old file and looks into it, but finds nothing to do. (`/opt/cassandra/data` is a link to
`/var/lib/cassandra`, so this is the same directory as in step 4.)

</details>

| | Crash | Drain first |
|---|---|---|
| Confirmed writes lost | No | No |
| Work at the next start | Replay everything that was only in memory | Almost nothing |
| In the example | 23,432 mutations, 1,034 ms | 0 mutations, 20 ms |

With so few small rows, the difference is about a second. On a busy node with gigabytes in its commit log, it
can be minutes, and during that time the node does not answer.

### 9. Optional: try to make a queue

This sends writes for 30 seconds from 400 threads instead of 16. It writes the same 100,000 rows again and again, so the
table does not grow in rows, but the nodes do have to do the work:

```bash
docker exec cassandra-1 /opt/cassandra/tools/bin/cassandra-stress write duration=30s \
  -pop seq=1..100000 -schema "replication(factor=3)" -rate threads=400 -node cassandra-1
```

In another terminal, look several times while it runs:

```bash
for i in 1 2 3 4 5 6 7 8; do
  docker exec cassandra-1 nodetool tpstats | grep -E 'Pool Name|MutationStage|Native-Transport-Requests'
  sleep 1
done
```

**Predict:** compared with step 5, what happens to the operations per second, and what to the latency?

<details><summary>Answer</summary>

The latency should go up clearly. The operations per second go up much less than the number of threads, or not at all.
When all threads of the node are busy, more clients do not get more work done. They only wait longer.

`Pending` depends on your computer. If it goes up and back to 0, those are short peaks. All three nodes and the test
itself share the same processor here, so this is not a measurement of what Cassandra can do.

</details>

### 10. Clean up

```bash
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE keyspace1"
for n in 1 2 3; do
  docker exec cassandra-$n nodetool clearsnapshot --all
done
```

The second part deletes the snapshots that the `DROP` has just created. Otherwise the 100,000 rows would stay on the disk
of every node.

Then keep the cluster running, or stop it with `make down`.

## Questions

**1. A server has 64 GB of memory. Why not give 60 GB of it to Cassandra's heap?**

<details><summary>Answer</summary>

A very large heap can make garbage collection harder, and pauses longer. There would also be almost nothing left for
off-heap memory and the page cache, so many more reads would have to go to the disk.

</details>

**2. All three nodes of a cluster store their data on the same network storage. What is wrong with that?**

<details><summary>Answer</summary>

Every read and write has to cross the network. Worse, if that storage fails, all three nodes fail together. Three
copies do not help if they all depend on the same thing.

</details>

**3. `nodetool status` on node 1 says that node 3 is down. On node 2 it says that node 3 is up. Can both be right?**

<details><summary>Answer</summary>

Yes, both can be right about what *they* know. Each node decides for itself whether another node is up, and the news does
not reach all of them at the same moment. So shortly after node 3 has stopped or started, the answers can differ.

If they still differ after a minute or two, something is wrong, for example with the network between nodes 1 and 3. So when
something looks strange, ask more than one node. Unit 9 explains how nodes exchange this information.

</details>

**4. A node restarts after a crash and takes ten minutes until it accepts clients. What is it probably doing? And why does
a planned restart not have to take that long?**

<details><summary>Answer</summary>

Probably replaying a large commit log. The log of the node shows whether that is true: look for `replay`, as in step 7.

It replays only what was not in an SSTable yet. Before a planned restart, `nodetool drain` writes everything to SSTables,
so there is almost nothing left to replay.

</details>

**5. `pending_tasks` for `MutationStage` keeps growing, while it is 0 for all other pools. What does it tell you, and what
do you check next?**

<details><summary>Answer</summary>

Writes arrive faster than this node can process them. Then check:

- **Is it only this node?** If only some nodes are affected, it may be a hot partition, as in Unit 2. It overloads the nodes
  that hold its copies, while the others have little to do.
- **Is a flush running all the time?** Look at `active_tasks` of `MemtableFlushWriter`, not only at `pending_tasks`. If the
  disk is slow and the memory for memtables is full, writes have to wait for the flush.
- **Are messages being dropped?** `nodetool tpstats` shows it at the end.

</details>

**6. After `nodetool drain`, is the node stopped?**

<details><summary>Answer</summary>

No. The process is still running and `nodetool` still works, but the node no longer accepts clients or talks to other nodes.
It is ready to be stopped. To use it again, you have to restart it.

</details>

**7. The disk of a node is almost full. You drop a large table that nobody needs, but no space becomes free. Why, and what
do you do?**

<details><summary>Answer</summary>

Before the drop, Cassandra saved the table as a snapshot, so its files are still there. Find it with
`nodetool listsnapshots`. When you are sure that nobody needs the data, delete it with `nodetool clearsnapshot`, on every
node, because each one has its own snapshot.

</details>

**8. `Memtable cell count` of your only table is 20,000, and the node has 80,000 more rows in SSTables. Now it crashes.
How many rows are lost, and about how many changes are replayed?**

<details><summary>Answer</summary>

No rows are lost, and about 20,000 changes are replayed. The rows in SSTables are already on disk. The others were only in
memory, but the commit log has them too. The number is usually a little higher, because system tables use the same log.

If the *whole machine* loses power, the last few seconds of writes can be missing on this node. Other replicas normally have
them.

</details>

## Further reading

- `nodetool help` lists all commands, and `nodetool help <command>` explains one of them
- [Production recommendations](https://cassandra.apache.org/doc/5.0/cassandra/getting-started/production.html)
- [Hardware choices](https://cassandra.apache.org/doc/4.1/cassandra/operating/hardware.html), from the documentation of
  version 4.1
- Video: [Node, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=7iG_Q-dPIQU). Made for an older version of
  Cassandra, but the ideas still apply
