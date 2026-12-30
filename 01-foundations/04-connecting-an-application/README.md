# Unit 4: Connecting an application

**Cluster:** three nodes, `make cluster`

**Languages:** Python and Go. Choose one, or do both and compare them.

## What you will learn

- What a driver does for you, beyond sending queries
- Connect, write and read from Python or Go
- Why to use prepared statements
- How the driver chooses which node to ask
- What your application sees when nodes go down

## Theory

### What a driver is

Applications talk to Cassandra through a *driver*, a library for your programming language. `cqlsh`
is an application like any other, and it uses the Python driver itself.

| | Python | Go |
|---|---|---|
| Driver | `cassandra-driver` | `gocql` |
| Project | [apache/cassandra-python-driver](https://github.com/apache/cassandra-python-driver) | [apache/cassandra-gocql-driver](https://github.com/apache/cassandra-gocql-driver) |
| Version in this unit | 3.30.1 | 2.2.0 |

Both are official Apache projects. Older tutorials use other names for them: the Python driver used
to belong to DataStax, and the Go driver was imported as `github.com/gocql/gocql`.

### Contact points and discovery

You give the driver one or more addresses, the *contact points*. It connects to one of them, asks
which other nodes exist, and then opens connections to the nodes it needs.

```text
your application                       cluster
  contact point: cassandra-1  ------>  cassandra-1   "the others are .12 and .13"
                              ------>  cassandra-2
                              ------>  cassandra-3
```

So you do not have to list every node. Give at least two, so that your application can start even if
one of them is down.

#### How discovery works, step by step

1. **Find a first node.** The driver looks up the address of each contact point and tries them until one
   answers.
2. **Open the control connection.** This is one special connection, used only for information about the
   cluster. Your own queries use other connections.
3. **Ask the node about itself.** The driver reads `system.local`: its datacenter, rack and tokens.
4. **Ask about the others.** It reads `system.peers_v2` (or the older `system.peers`). This table has one row
   for every *other* node, with its address, datacenter, rack and tokens.
5. **Build a map.** The driver now knows all nodes and which token ranges they own. Token awareness uses this
   map.
6. **Connect to the nodes.** It opens connections for your queries. The policy decides which nodes to use, for
   example only those in your own datacenter.

These are ordinary CQL queries on ordinary system tables. You can run them yourself in step 2 of the lab.

**How does one node know about all the others?** The nodes constantly tell each other what they know. This is
called *gossip*, and it has its own unit later. Each node saves the result in its own `system.peers_v2`.

**What if the cluster changes later?** On the control connection, the driver also asks to be told about three
kinds of events:

| Event | Example |
|---|---|
| Topology | A node was added or removed |
| Status | A node went down or came back |
| Schema | A table was created or changed |

So the driver does not have to ask again and again. If the node with the control connection goes down, the
driver opens a new control connection to another node it knows. That is why contact points matter most when your
application starts.

> The nodes give the driver their own addresses, `172.28.0.11` to `.13`. Those exist only inside
> Docker's network, and on macOS and Windows your computer cannot reach them. That is why the
> programs in this unit run in containers in the same network.

### Cluster and session

- The **cluster** object holds the configuration: contact points, keyspace, timeouts and so on.
- The **session** holds the open connections. You use it to run queries.

Creating a session is slow, because it opens connections to several nodes. **Create one when your
application starts, and use it everywhere until it stops.** Creating one for each request is a common
and expensive mistake.

### Simple and prepared statements

There are two ways to send a query. The difference is what travels over the network, and how much work
the node repeats.

**A simple statement** is not prepared. The driver sends the complete text, with the values in it,
every time:

```text
application                                                           node
  SELECT title FROM loans_by_member WHERE member = 'Ada'   -------->   read, check, run
  SELECT title FROM loans_by_member WHERE member = 'Ben'   -------->   read, check, run
```

For the node, these are two different texts. It has to read and check each one from the beginning: is
this valid CQL, does the table exist, is `member` a text column?

**A prepared statement** splits this into two steps. The text has a `?` where each value belongs:

```text
application                                                           node
  prepare: SELECT title FROM loans_by_member WHERE member = ? ----->   read, check, remember
                                                           <--------   ID 7f3a..., 1 value, type text
  run 7f3a... with 'Ada'                                   -------->   run
  run 7f3a... with 'Ben'                                   -------->   run
```

The first step happens once. After that, only the ID and the values are sent.

#### What it looks like in code

Python:

```python
# Simple. The driver puts the value into the text and sends the text.
session.execute("SELECT title FROM loans_by_member WHERE member = %s", ("Ada",))

# Prepared. Prepare once, run many times.
select = session.prepare("SELECT title FROM loans_by_member WHERE member = ?")
session.execute(select, ("Ada",))
session.execute(select, ("Ben",))
```

In the Python driver, `%s` belongs to simple statements and `?` to prepared ones. That is a convention of
this driver, not a rule of Cassandra. Other drivers do it differently, as you can see in Go.

Using `%s` like this is safe. The driver turns the value into correct CQL text before it sends it, so
`O'Brien` becomes `'O''Brien'`. It is just not prepared.

Go:

```go
// Prepared automatically the first time, and reused after that.
session.Query("SELECT title FROM loans_by_member WHERE member = ?", "Ada").Iter()
session.Query("SELECT title FROM loans_by_member WHERE member = ?", "Ben").Iter()
```

There is no separate step in Go. `gocql` prepares every `SELECT`, `INSERT`, `UPDATE` and `DELETE` by
itself, and remembers the ID for each text. Other statements, such as `CREATE TABLE`, are sent as simple
ones.

How does `gocql` know that a statement is already prepared? It does not ask Cassandra. It keeps its own list
in your program's memory: *for this node, this keyspace and this exact text, the ID is 7f3a...*

- **In the list:** it sends the ID and the values straight away.
- **Not in the list:** it prepares the statement first, and adds the ID to the list.
- **In the list, but the node has forgotten it:** the node answers that it does not know the ID. The driver
  removes the entry, prepares the statement again and repeats the query. Your program does not notice.

The text has to be *exactly* the same. One extra space makes it a different statement.

#### Why it matters

| | Simple | Prepared |
|---|---|---|
| Work for the node | Reads and checks the text every time | Only once |
| Sent each time | The whole text | An ID and the values |
| Token awareness | Usually not: the driver does not know which value is the partition key | Possible: the node says which `?` is the partition key |
| Values | Part of the text, for example `'Ada'` | Sent separately, in the format of the column's type |

#### Never build a query from pieces of text

There is a third way, and it is the wrong one: putting the values into the text yourself.

| | Example | Safe? |
|---|---|---|
| Your own text | `f"... member = '{member}'"` | **No** |
| Simple with parameters | `"... member = %s", (member,)` | Yes, the driver escapes the value |
| Prepared | `"... member = ?", (member,)` | Yes, the value is not part of the text |

This program should delete Ada's loans from one day:

```python
session.execute(f"""
    DELETE FROM loans_by_member
    WHERE member = '{member}' AND loaned_on = '{day}'
""")
```

It works until someone called `O'Brien` joins the library, because the `'` ends the text too early. It is
also dangerous. In CQL, everything from `--` to the end of the line is a comment. If someone enters
`Ada' --` as the member, the node receives this:

```cql
DELETE FROM loans_by_member
WHERE member = 'Ada' --' AND loaned_on = '2026-03-14'
```

The date is now part of a comment, so the query deletes *all* of Ada's loans. This is called *injection*:
the query is still valid CQL, but it no longer means what you intended. With a parameter, `Ada' --` is just
the name of a member who does not exist.

Whether an attack like this works depends on details. If the date were on its own line, the comment would
end before it. Do not rely on such luck: always pass values as parameters.

In Go there is a second problem. `gocql` would prepare every one of these texts, because each is
different. Cassandra keeps prepared statements in a cache of limited size, so useful ones get pushed out and
have to be prepared again.

#### Using prepared statements well

- **Prepare once**, when the application starts, and keep the statement next to the session. Preparing
  inside a loop costs an extra trip to the node each time, and is slower than not preparing at all.
- **Use `?` only for values.** Names of keyspaces, tables and columns have to be in the text, so
  `SELECT * FROM ?` is not possible. If a name has to come from outside your program, compare it with a fixed
  list of allowed names first.
- **Name the columns instead of using `SELECT *`.** This is a good habit for any query. With prepared
  statements there is one more reason: if someone adds or removes a column later, the Python driver can
  misread the results of a statement that was prepared before.
- **You do not have to care which node knows a statement.** Each node remembers its own prepared statements.
  The Python driver prepares them on all nodes from the start, and `gocql` on each node when it is first
  needed. If a node does not know an ID, for example because it dropped it from its cache, the statement is
  prepared again.

**When is a simple statement fine?** For something you run once, such as creating a table or a quick check
in a script. For anything your application runs repeatedly, prepare it.

### Which node to ask: token awareness

Any node can be the coordinator, as you saw in Unit 2. If it does not have the data, it asks a node
that does. That works, but costs an extra trip through the network.

The driver can avoid it. It knows the token ranges and can calculate the token of the partition key,
so it can send the query straight to a node that has the data. This is called *token awareness*:

```text
Without:  application --> node 1 --> node 3 (has the data) --> node 1 --> application
With:     application --> node 3 (has the data) --> application
```

It is the driver that does this, not Cassandra, and a prepared statement alone is not enough. Three things
are needed:

1. **The driver uses a token-aware policy.** This is the default in Python. In Go you have to turn it on, and
   the program `whoanswers` in the lab shows how.
2. **The driver knows which value is the partition key.** With a prepared statement, the node tells it.
3. **The query contains the whole partition key.** Without it, there is no token to calculate.

### The two drivers have different defaults

This is what you get if you configure nothing. It is true for the versions used here, `cassandra-driver`
3.30.1 and `gocql` 2.2.0:

| | Python | Go |
|---|---|---|
| Which node to ask | Token aware, within one datacenter | Round robin: each node in turn, even with prepared statements |
| How many replicas must answer | One (`LOCAL_ONE`) | More than half (`QUORUM`) |
| Prepared statements | You call `prepare()` | Automatic for `SELECT`, `INSERT`, `UPDATE` and `DELETE` |

The second row is called the *consistency level*. Unit 12 is about it. For now: with three copies,
`LOCAL_ONE` needs one replica to answer, and `QUORUM` needs two. You will see the difference in
step 6.

Neither column is what Cassandra itself decides. They are choices made by the authors of each driver, and
they can change in a new version. In a real application, set the policy and the consistency level yourself:

```python
profile = ExecutionProfile(
    load_balancing_policy=TokenAwarePolicy(DCAwareRoundRobinPolicy(local_dc="dc1")),
    consistency_level=ConsistencyLevel.LOCAL_QUORUM,
)
cluster = Cluster(["cassandra-1", "cassandra-2"], execution_profiles={EXEC_PROFILE_DEFAULT: profile})
```

```go
cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
cluster.Consistency = gocql.LocalQuorum
cluster.PoolConfig.HostSelectionPolicy = gocql.TokenAwareHostPolicy(
	gocql.DCAwareRoundRobinPolicy("dc1"), gocql.ShuffleReplicas(),
)
```

Now both programs behave the same, whatever the defaults are. `LOCAL_QUORUM` means more than half of the
replicas in your own datacenter.

## Lab

The programs are in [`python/`](python/) and [`go/`](go/). They do the same things and have almost the
same names:

| Step | Python | Go |
|---|---|---|
| 2 | `connect.py` | `connect` |
| 3 | `write_read.py` | `writeread` |
| 3, extra | `injection.py` | `injection` |
| 4 | `who_answers.py` | `whoanswers` |
| 6 | `keep_running.py` | `keeprunning` |

Read each program before you run it. They are short.

### 1. Prepare the cluster and your language

```bash
make cluster
make status
make cql
```

This table is the one from Unit 3. The keyspace has **one** replica, so that you can see in step 4
who owns what:

```cql
CREATE KEYSPACE drivers_lab
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 1};

CREATE TABLE drivers_lab.loans_by_member (
  member    text,
  loaned_on date,
  isbn      text,
  title     text,
  PRIMARY KEY (member, loaned_on, isbn)
);

EXIT
```

Now open a shell in a container for your language, from the root of the repo.

**Python**

```bash
docker compose -f infra/docker/compose.yaml run --rm python
cd 01-foundations/04-connecting-an-application/python
```

**Go**

```bash
docker compose -f infra/docker/compose.yaml run --rm go
cd 01-foundations/04-connecting-an-application/go
go mod tidy
```

The first start takes a while, because Docker downloads what it needs. `go mod tidy` downloads the
driver and creates `go.sum`, a list of checksums.

You are now in a new container in the same network as the nodes. The files are the ones in your repo,
so you can edit them with your usual editor and run them here. Keep this shell open.

### 2. Connect

| Python | Go |
|---|---|
| `python connect.py` | `go run ./connect` |

You should see the cluster name, the version, and **three** nodes.

**Question:** the program names only `cassandra-1` and `cassandra-2`. Where does the third one come
from?

<details><summary>Answer</summary>

From discovery. The driver connected to one of the two contact points and read two tables there:
`system.local`, which describes that node, and `system.peers_v2`, which has one row for each of the others. The
address of `cassandra-3` was in the second table.

</details>

**Do it yourself.** Ask node 1 the same two questions, from another terminal:

```bash
docker exec cassandra-1 cqlsh -e "SELECT listen_address, data_center, rack FROM system.local"
docker exec cassandra-1 cqlsh -e "SELECT peer, data_center, rack FROM system.peers_v2"
```

The first returns `172.28.0.11`, the second returns the other two nodes. **Predict:** what do you get if you ask
node 3 instead?

<details><summary>Answer</summary>

The same three nodes, divided differently: `.13` is in `system.local`, and `.11` and `.12` are in
`system.peers_v2`. Each node describes itself in one table and the others in the other table, so the driver can
start from any of them.

</details>

### 3. Write and read

| Python | Go |
|---|---|
| `python write_read.py` | `go run ./writeread` |

<details><summary>Expected output</summary>

```text
Wrote 7 loans
Ada's loans since 1 March:
  2026-03-02  b-002  Notes on Rivers
  2026-03-14  b-004  Notes on Lakes
```

</details>

The second query is a slice, as in Unit 3. Compare how the languages handle the same things:

| | Python | Go |
|---|---|---|
| A CQL `date` becomes | A `Date` object | `time.Time` |
| Reading rows | A loop over objects: `row.title` | `iter.Scan(&title)` into variables |
| Errors | Exceptions | Return values that you check |

In Go, `Scan` returns `false` both at the end and after an error, so always check `iter.Close()`. If you
forget, a failed query looks like an empty result.

Now look at what the nodes remember. Run this from another terminal:

```bash
docker exec cassandra-1 cqlsh -e "SELECT query_string FROM system.prepared_statements"
```

<details><summary>Output</summary>

```text
 query_string
----------------------------------------------------------------------------------------
 SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?
 SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?
       INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)
       INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)

(4 rows)
```

</details>

These are the texts from your program, with `?` in place of the values. You wrote seven loans, but there are
not seven `INSERT` statements.

**Why is each text there twice?** The ID is a hash of the text. Our queries say `loans_by_member`, not
`drivers_lab.loans_by_member`, so the text alone does not say which keyspace is meant. In that case, Cassandra
stores the statement under two IDs: one calculated from the keyspace and the text, and one from the text alone.
It does this to stay compatible with drivers and clusters from before version 4.0.2. You can see the difference
like this:

```bash
docker exec cassandra-1 cqlsh -e "SELECT prepared_id, logged_keyspace, query_string FROM system.prepared_statements"
```

<details><summary>Output</summary>

```text
 prepared_id                        | logged_keyspace | query_string
------------------------------------+-----------------+----------------------------------------------------------------------------------------
 0x1751403aa210597bb1f300c639a1bf29 | drivers_lab | SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?
 0xcdea5d894f6b2cb36ca35f0e75e9699c |        null | SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?
 0xa64ad34e094a02c378329d4912dd8d0b | drivers_lab |       INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)
 0xf9a264a1821962e37326e3e31ec3bcaa |        null |       INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)

(4 rows)
```

</details>

If you run both the Python and the Go program, you do not get more rows. Their texts are identical, so they get
the same IDs and share the statements.

**Are they being used?** The virtual table `cql_metrics` counts it, for each node since it started:

```bash
for n in 1 2 3; do
  echo "== cassandra-$n"
  docker exec cassandra-$n cqlsh -e "SELECT * FROM system_views.cql_metrics"
done
```

| Name | Meaning |
|---|---|
| `prepared_statements_count` | Prepared statements in the cache right now |
| `prepared_statements_executed` | How often prepared statements were run |
| `regular_statements_executed` | How often simple statements were run. Your own `cqlsh` queries count here |
| `prepared_statements_ratio` | The share of prepared ones, from 0 to 1 |
| `prepared_statements_evicted` | Statements pushed out of the cache because it was full |

On a real cluster, two of them deserve attention. A ratio far below 1 means that applications send many
simple statements. If `evicted` keeps growing, some program is probably building its queries from pieces of
text. Fix the program first, before you make the cache larger.

**Other ways to check:**

| What you want to know | Where to look |
|---|---|
| Which statements a node remembers | `system.prepared_statements`, as above |
| How large the cache may get | The setting `prepared_statements_cache_size`. The default is 1/256 of the heap, but at least 10 MiB |
| Whether the cache is too small | The node's log: `prepared statements discarded in the last minute because cache limit reached` |
| How it develops over time | The same metrics are available through JMX, so a monitoring system can collect them. The Operations track covers this |

Read the setting, and search the log for the warning:

```bash
docker exec cassandra-1 cqlsh -e "SELECT name, value FROM system_views.settings WHERE name = 'prepared_statements_cache_size'"
docker logs cassandra-1 2>&1 | grep 'prepared statements discarded'
```

The second command should print nothing. A few prepared statements are far from filling the cache.

#### Extra: delete more than you meant to

The theory shows how a manipulated name can change a query. This program does it for real. Three times, it
restores Ada's three loans and then deletes the one from 14 March:

| | Query | Name |
|---|---|---|
| 1 | Unsafe: the name is put into the text | `Ada` |
| 2 | Unsafe: the name is put into the text | `Ada' --` |
| 3 | Safe: the name is passed as a value | `Ada' --` |

| Python | Go |
|---|---|
| `python injection.py` | `go run ./injection` |

**Predict:** how many of her three loans are left each time?

<details><summary>Answer</summary>

```text
Unsafe:  member = Ada      Ada has 2 of 3 loans left
Unsafe:  member = Ada' --  Ada has 0 of 3 loans left
Safe:    member = Ada' --  Ada has 3 of 3 loans left
```

1. With a normal name, the unsafe query does what it should. That is why such mistakes often go unnoticed.
2. The `--` turns the date into a comment, and the query deletes the whole partition. There is no error.
3. Cassandra looks for a member who is really called `Ada' --`, finds nobody, and deletes nothing.

</details>

The program restores the loans at the end, so you can continue with the next step.

### 4. Who answers?

This program reads each member four times and prints which node received the query. First the driver
takes the nodes in turn, then it is token aware.

| Python | Go |
|---|---|
| `python who_answers.py` | `go run ./whoanswers` |

**Predict:** what will be different in the second half?

<details><summary>Answer</summary>

With round robin, the addresses change from query to query. With token awareness, each member always
gets the same node, because with one replica only that node has the data.

</details>

<details><summary>Example output</summary>

```text
Round robin:
  Ada   172.28.0.12  172.28.0.11  172.28.0.13  172.28.0.12
  Ben   172.28.0.11  172.28.0.13  172.28.0.12  172.28.0.11
  Cleo  172.28.0.13  172.28.0.12  172.28.0.11  172.28.0.13
  Dan   172.28.0.12  172.28.0.11  172.28.0.13  172.28.0.12
  Eva   172.28.0.11  172.28.0.13  172.28.0.12  172.28.0.11
Token aware:
  Ada   172.28.0.12  172.28.0.12  172.28.0.12  172.28.0.12
  Ben   172.28.0.11  172.28.0.11  172.28.0.11  172.28.0.11
  Cleo  172.28.0.11  172.28.0.11  172.28.0.11  172.28.0.11
  Dan   172.28.0.11  172.28.0.11  172.28.0.11  172.28.0.11
  Eva   172.28.0.12  172.28.0.12  172.28.0.12  172.28.0.12
```

</details>

Check it from another terminal. For every member, this should be the node from the second half:

```bash
for member in Ada Ben Cleo Dan Eva; do
  echo "$member: $(docker exec cassandra-1 nodetool getendpoints drivers_lab loans_by_member $member)"
done
```

<details><summary>Example output</summary>

```text
Ada: 172.28.0.12
Ben: 172.28.0.11
Cleo: 172.28.0.11
Dan: 172.28.0.11
Eva: 172.28.0.12
```

</details>

The driver and `nodetool` come to the same answer independently: the same key, the same hash, the same
token ranges.

**What did round robin cost?** In the example, only 7 of the 20 queries went to the node that has the data. The
other 13 worked too, but the node that received them had to ask another one first. With token awareness, all 20
went straight to the right node.

Node 3 received no token-aware queries at all, because it happens to own none of these five members. With one
replica and so few partitions, that is chance. With many partitions, the queries would be spread over all nodes.

### 5. Add replicas

With one replica, Ada's data is on a single node. When that node goes down, the data is *unavailable*: it is
still on the node's disk, but nobody can read it until the node comes back. It would be *lost* only if the disk
itself were lost, because there is no other copy.

You saw this in step 6 of Unit 2. Before you stop anything here, keep three copies:

```bash
docker exec cassandra-1 cqlsh -e "ALTER KEYSPACE drivers_lab WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 3}"
docker exec cassandra-1 nodetool repair --full drivers_lab
```

### 6. Break it

This program reads Ada's loans once a second:

| Python | Go |
|---|---|
| `python keep_running.py` | `go run ./keeprunning` |

Leave it running. If you do both languages, open a second shell and run them side by side. This is where
they differ.

**First, look at your application from the other side.** Ask the nodes who is connected, from another
terminal:

```bash
for n in 1 2 3; do
  echo "== cassandra-$n"
  docker exec cassandra-$n cqlsh -e "SELECT address, driver_name, driver_version FROM system_views.clients"
done
```

<details><summary>Example output (Python)</summary>

```text
== cassandra-1

 address    | driver_name                    | driver_version
------------+--------------------------------+----------------
  127.0.0.1 |         DataStax Python Driver |         3.29.0
  127.0.0.1 |         DataStax Python Driver |         3.29.0
 172.28.0.2 | Apache Cassandra Python Driver |         3.30.1

(3 rows)
== cassandra-2

 address    | driver_name                    | driver_version
------------+--------------------------------+----------------
  127.0.0.1 |         DataStax Python Driver |         3.29.0
  127.0.0.1 |         DataStax Python Driver |         3.29.0
 172.28.0.2 | Apache Cassandra Python Driver |         3.30.1
 172.28.0.2 | Apache Cassandra Python Driver |         3.30.1

(4 rows)
== cassandra-3

 address    | driver_name                    | driver_version
------------+--------------------------------+----------------
  127.0.0.1 |         DataStax Python Driver |         3.29.0
  127.0.0.1 |         DataStax Python Driver |         3.29.0
 172.28.0.2 | Apache Cassandra Python Driver |         3.30.1

(3 rows)
```

</details>

<details><summary>Example output (Go)</summary>

```text
== cassandra-1

 address    | driver_name                              | driver_version
------------+------------------------------------------+----------------
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0

(5 rows)
== cassandra-2

 address    | driver_name                              | driver_version
------------+------------------------------------------+----------------
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0

(4 rows)
== cassandra-3

 address    | driver_name                              | driver_version
------------+------------------------------------------+----------------
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
  127.0.0.1 |                   DataStax Python Driver |         3.29.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0
 172.28.0.2 | github.com/apache/cassandra-gocql-driver |         v2.2.0

(4 rows)
```

</details>

This is the virtual table from Unit 1. Each node shows only its own clients, and each row is one connection:

- **`172.28.0.2` is your program.** It has connections for queries to every node, although it reads only one
  partition.
- **`127.0.0.1` is `cqlsh`**, which you started inside each container to ask the question. It comes with its own,
  older copy of the Python driver.

**Question:** why does your program have one connection *more* to one of the nodes?

<details><summary>Answer</summary>

That is the control connection from the theory. The driver keeps one for the whole cluster, and here it happens
to be on that node. `cqlsh` has two connections for the same reason: one for queries and one control connection.

| | For queries, per node | Control connection | Total with three nodes |
|---|---|---|---|
| Python | 1 | 1 | 4 |
| Go | 2 | 1 | 7 |

</details>

**Stop one node.** **Predict:** will the program stop working?

```bash
make stop N=3
```

<details><summary>Answer</summary>

No. You may see one error or a short pause, and then it continues with the other two nodes. Nobody had to
restart or reconfigure anything.

</details>

**Stop a second one.** **Predict:** what happens now? Remember the different defaults.

```bash
make stop N=2
```

<details><summary>Answer</summary>

**Python continues.** It needs one replica, and node 1 is still there.

**Go fails**, with a message containing `Cannot achieve consistency level QUORUM`. It needs two of the
three replicas, and only one is left.

Neither is wrong. Python prefers to answer, even if the one replica it asks has missed a recent write. Go
prefers an error to an answer from only one replica. It is a decision for you to make, not one to leave to the
default of a driver.

</details>

**Bring the nodes back** and keep watching:

```bash
make start N=2
make start N=3
```

The Go program recovers by itself, and after a while both programs use all three nodes again. Stop them
with `Ctrl+C`.

### 7. Make both behave the same

Change your program so that it behaves like the other language, and repeat step 6.

<details><summary>Python: use QUORUM</summary>

```python
from cassandra import ConsistencyLevel

select = session.prepare("SELECT title FROM loans_by_member WHERE member = ?")
select.consistency_level = ConsistencyLevel.QUORUM
```

</details>

<details><summary>Go: use LOCAL_ONE</summary>

```go
cluster.Consistency = gocql.LocalOne
```

Put it before `cluster.CreateSession()`.

</details>

### 8. Clean up

Leave the language container with `exit`. It is deleted automatically, and your files stay in the repo.

```bash
make status
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE drivers_lab"
```

Then keep the cluster running, or stop it with `make down`.

## Questions

**1. Your web application creates a new session for every request. It works, but it is slow. Why?**

<details><summary>Answer</summary>

Each session finds the nodes again, opens new connections and prepares its statements again. That takes far
longer than the query itself, and it also puts load on the cluster. Create one session at the start and share
it.

</details>

**2. You list only one contact point. When is that a problem?**

<details><summary>Answer</summary>

When your application starts while that node is down. It cannot reach the cluster, although the other
nodes work. An application that is already running continues, because the driver has found the other nodes by
then. But it will not come back if it restarts at the wrong moment, so list at least two.

</details>

**3. Give two reasons to use a prepared statement instead of building the query text yourself.**

<details><summary>Answer</summary>

Any two of these: the node does not have to read and check the same text every time, values cannot change
the meaning of the query, and the driver learns which value is the partition key, which it needs for token
awareness.

</details>

**4. Why does token awareness not help with `SELECT * FROM loans_by_member`?**

<details><summary>Answer</summary>

There is no partition key in the query, so there is no token to calculate. The query needs the whole token
range, not one partition. No single node is the right one to ask, and in a larger cluster the coordinator has
to collect the rows from many nodes.

</details>

**5. The same query works from Python and fails from Go, on the same cluster at the same time. What do
you check first?**

<details><summary>Answer</summary>

The consistency level. The drivers have different defaults: `LOCAL_ONE` in Python and `QUORUM` in Go. With
too few nodes up, only the second one fails. Set it explicitly in your code, so that it does not depend on
the driver.

</details>

**6. Your Go program uses prepared statements. Does it send each query straight to a node that has the data?**

<details><summary>Answer</summary>

Not by default. A prepared statement tells the driver which value is the partition key, but the driver also
needs a token-aware policy. The default in `gocql` is round robin, so you have to set `TokenAwareHostPolicy`
yourself. In Python, token awareness is the default.

</details>

**7. You add a fourth node to the cluster. Do you have to restart your application, or add the node to the
contact points?**

<details><summary>Answer</summary>

Neither. The driver is told about the new node through its control connection, and starts to use it. The contact
points are only for finding the cluster at the start, and the ones you have still work.

</details>

**8. A Go program runs `session.Query("SELECT title FROM loans_by_member WHERE member = '" + name + "'")`. Name
two problems.**

<details><summary>Answer</summary>

It is unsafe, because a name can contain a `'` and break the query or change its meaning. It is also wasteful:
`gocql` prepares every `SELECT`, so each new name creates another prepared statement, and useful ones get pushed
out of the cache. Use `?` and pass the name as a value.

</details>

## Further reading

- [Python driver](https://github.com/apache/cassandra-python-driver)
- [Go driver documentation](https://pkg.go.dev/github.com/apache/cassandra-gocql-driver/v2)
- Video: [Application Connectivity, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=_H3Bbths0bo). Made for an older version of
  Cassandra, but the ideas still apply
