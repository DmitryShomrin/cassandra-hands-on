# Unit 2: Partitions

**Cluster:** three nodes, `make cluster`

## What you will learn

- What a partition is, and how the partition key decides where data lives
- Read a primary key and say what each part does
- Why a primary key that is not unique enough loses data
- Why Cassandra often needs one table per query
- What happens to a partition when its node goes down

## Theory

### What a partition is

**A partition is a group of rows stored together.** Rows with the same *partition key* are in
the same partition, and a partition is always kept whole on the same nodes.

In Unit 1, `books` had `isbn` as its key, so every book was its own partition with one row. If
the partition key is `author` instead, each author is a partition holding all of their books:

```text
partition 'Okafor'               partition 'Lind'
  b-002  Notes on Rivers           b-001  The Clockwork Harbour
  b-004  Notes on Lakes
```

"All books by Okafor" is now one read from one place.

### How the key decides the location

Cassandra runs the partition key through a hash function. The result is a number called a
*token*. Each node owns some ranges of tokens and stores the partitions whose tokens fall in
its ranges.

A simplified picture, as if tokens went from 0 to 299:

```text
node 1: 0-99      node 2: 100-199      node 3: 200-299

'Okafor'  --hash-->  token 142  -->  node 2
'Lind'    --hash-->  token 17   -->  node 1
```

Real tokens go from about -9 quintillion to +9 quintillion, and each node owns 16 ranges
spread over that space, not one. The principle is the same.

Three things follow:

- **Any node can find any partition.** Every node knows who owns which range, so it only has
  to calculate the token. There is no central directory to ask. The node that receives your
  query and fetches the answer is called the *coordinator*.
- **It stays fast as the cluster grows.** Finding one partition takes the same small
  calculation with 3 nodes or 300.
- **Similar keys end up far apart.** This spreads data evenly, but it means Cassandra cannot
  efficiently find "all authors from A to C".

### Virtual nodes: why 16 ranges and not one

In the simplified picture above, each node had one large range. In a real cluster, each node has
several smaller ones. Here is the same picture with two ranges per node:

```text
0-49     50-99    100-149  150-199  200-249  250-299
node 1   node 2   node 3   node 1   node 2   node 3
```

Each of these ranges is a *virtual node*, or *vnode*. Node 1 has two vnodes: `0-49` and
`150-199`.

Three words are easy to mix up here:

| Word | What it is | In the picture |
|---|---|---|
| Vnode | One range that a node owns | `0-49` is one vnode of node 1 |
| Token, when talking about nodes | The number where a range ends | `49` and `199` are the tokens of node 1 |
| `num_tokens` | The setting for how many of them each node gets | `num_tokens: 2` |

Every token marks the end of one range, so a node always has as many vnodes as tokens. That is
why the setting is called `num_tokens`, although people usually say "16 vnodes".

**Why more than one?** If each node had one large range, a new node could take data only from
its neighbors on the ring, and the rest would stay as full as before. With many small ranges, a
new node takes a little from many nodes. The same helps when a node leaves or fails: its work is
spread over many others.

**Why not hundreds?** Older versions used 256 by default, and many articles and courses still
show that number. Cassandra 4.0 lowered it to 16.

- **Why it was 256.** Tokens were picked at random. A few random ranges can turn out very
  uneven, but with 256 the differences average out.
- **What it cost.** With so many ranges, each node shares data with almost every other node in
  the cluster. If any two nodes are down at once, some data has probably lost two of its
  copies. Repair is also slower, because it works range by range.
- **What made 16 possible.** Newer versions can choose tokens deliberately instead of at
  random, so a few ranges are enough for an even spread. The setting
  `allocate_tokens_for_local_replication_factor` turns this on, and it is on by default.

16 is a compromise, not a perfect number. The documentation suggests fewer for large clusters.
Choose it before a node first starts: it cannot simply be changed on a node that already holds
data.

### Reading a primary key

The primary key does two jobs: it makes each row unique, and it decides where the row lives.

- The **partition key** is the first part. It decides the location.
- The **clustering columns** are the rest. They make rows unique inside the partition and sort
  them.

| Definition | Partition key | Clustering columns |
|---|---|---|
| `PRIMARY KEY (isbn)` | `isbn` | none, so one row per partition |
| `PRIMARY KEY (author, isbn)` | `author` | `isbn` |
| `PRIMARY KEY ((author, year), isbn)` | `author` and `year` together | `isbn` |

Look at the double parentheses in the last row. They make a *composite* partition key: both
values are hashed together into one token.

**The whole primary key must be unique for each row.** Cassandra does not warn you if it is
not. As you saw in Unit 1, writing the same key again changes the existing row.

### One table per query

In a relational database you design tables first and add indexes when a new query needs them.
In Cassandra you start from the query, because a table can be read efficiently only by its
partition key.

So "find a book by ISBN" and "find all books by an author" need two tables, holding the same
books with different partition keys. The application writes each book to both. Storing data
twice feels wrong at first, but it is normal here: disk space is cheap, and searching every
node on every read is not.

### Choosing a partition key

- **It must match the query.** You supply the whole partition key to read efficiently.
- **It must have many different values.** With few values, or one very popular value, a few
  nodes do most of the work. This is called a *hot partition*.
- **Partitions must not grow forever.** The hard limit is 2 billion values in one partition,
  but reads get slow long before that. A common rule of thumb is to stay below about 100 MB. If
  a partition grows with time, add a period such as the year or day to the key. This is called
  *bucketing*.

## Lab

### 1. Start three nodes

```bash
$ make cluster
docker compose -f infra/docker/compose.yaml --profile cluster up -d --wait --wait-timeout 1200
[+] up 6/6
 ✔ Volume cassandra-lab_data-2   Created                                          0.0s
 ✔ Network cassandra-lab_lab     Created                                          0.0s
 ✔ Volume cassandra-lab_data-3   Created                                          0.0s
 ✔ Container cassandra-1         Healthy                                         93.5s
 ✔ Container cassandra-2         Healthy                                         93.4s
 ✔ Container cassandra-3         Healthy                                        168.9s

$ make status
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load        Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  178.42 KiB  16      64.7%             d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  80.88 KiB   16      76.0%             3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  80.87 KiB   16      59.3%             baa2361e-244d-4c96-ada0-47b517e89c2c  rack1
```

Wait for three lines starting with `UN`. The first start takes several minutes, because nodes
join one at a time.

#### Reading `nodetool status`

This is the first command to run when you want to know how a cluster is doing.

The two lines above the table explain the two letters at the start of each row. The first
letter is the **status**, the second is the **state**:

| Letter | Meaning |
|---|---|
| `U` / `D` | Up or down, as seen by the node you asked |
| `N` | Normal: a full member of the cluster |
| `J` | Joining: a new node that is still receiving its data |
| `L` | Leaving: handing its data to other nodes before it goes |
| `M` | Moving: changing its position in the token range |

So `UN` is what you want to see, `UJ` is a new node on its way in, and `DN` is a member that
does not answer.

| Column | Meaning |
|---|---|
| `Datacenter` | A group of nodes. With several datacenters, each gets its own table |
| `Address` | The node's IP address |
| `Load` | How much data the node has on disk. It is *not* CPU load |
| `Tokens` | The number of vnodes, set by `num_tokens` |
| `Owns (effective)` | The share of the data this node *should* hold, counting all copies |
| `Host ID` | A permanent ID for the node. It stays the same if the IP address changes |
| `Rack` | The rack the node is in. All nodes in this lab are in `rack1` |

The order of the rows has no meaning.

**Why does `Owns` add up to 200%?** Because it counts copies. The total is 100% for each
replica: with two copies of everything, the nodes together hold 200% of the data.

But you have not chosen two copies, so where does the number come from? The column always
describes one keyspace. You have not created any yet, so Cassandra uses one of its own,
`system_traces`, which keeps two copies. Once you create a keyspace, the column describes that
one instead. You will see it change in steps 2 and 7.

**Why are the shares not equal?** With only three nodes and 16 vnodes each, some difference is
normal.

**Why does node 1 have more `Load`?** It has been running since Unit 1, so it has collected
more system data. The other two have just joined.

### 2. Lose a row with the wrong key

The query is "all books by an author", so `author` should be the partition key. Try it with
nothing else in the key:

```bash
make cql
```

```cql
CREATE KEYSPACE partitions_lab
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 1};

USE partitions_lab;

CREATE TABLE books_wrong_key (
  author text PRIMARY KEY,
  isbn   text,
  title  text
);

INSERT INTO books_wrong_key (author, isbn, title)
  VALUES ('Okafor', 'b-002', 'Notes on Rivers');
INSERT INTO books_wrong_key (author, isbn, title)
  VALUES ('Okafor', 'b-004', 'Notes on Lakes');
```

**Predict:** how many rows does this return?

```cql
SELECT * FROM books_wrong_key;
```

One. The second book replaced the first, and there was no error.

> This keyspace has **one** replica, so every partition lives on exactly one node. That makes
> the rest of the lab easy to see. Never do this with data you care about.

Now look at the cluster again. Leave `cqlsh` with `EXIT` and name your keyspace this time:

```bash
$ docker exec cassandra-1 nodetool status partitions_lab
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load        Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  181.15 KiB  16      32.7%             d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  108.95 KiB  16      35.7%             3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  108.94 KiB  16      31.6%             baa2361e-244d-4c96-ada0-47b517e89c2c  rack1
```

`Owns` now adds up to 100%, because `partitions_lab` keeps one copy. Each node is responsible
for about a third of the token range.

### 3. Fix the key

Add `isbn` as a clustering column. Rows are still grouped by author, but each book is unique.
Open `cqlsh` again with `make cql`:

```cql
cqlsh> DESCRIBE KEYSPACES;

partitions_lab  system_auth         system_schema  system_views         
system          system_distributed  system_traces  system_virtual_schema

USE partitions_lab;

CREATE TABLE books_by_author (
  author text,
  isbn   text,
  title  text,
  PRIMARY KEY (author, isbn)
);

cqlsh:partitions_lab> describe tables;

books_by_author  books_wrong_key

INSERT INTO books_by_author (author, isbn, title) VALUES ('Lind', 'b-001', 'The Clockwork Harbour');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Okafor', 'b-002', 'Notes on Rivers');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Okafor', 'b-004', 'Notes on Lakes');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Haddad', 'b-005', 'Letters from a Lighthouse');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Moreau', 'b-006', 'Bread and Weather');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Tanaka', 'b-007', 'The Patient Gardener');

SELECT * FROM books_by_author WHERE author = 'Okafor';

 author    | isbn  | title
-----------+-------+-----------------
 Okafor | b-002 | Notes on Rivers
 Okafor | b-004 |  Notes on Lakes

(2 rows)
```

Both books come back, from one partition.

`PRIMARY KEY (author, isbn)` is one key with two parts, and the order matters:

- `author` comes first, so it is the **partition key**. It decides which node stores the row, and
  all books by one author are stored together.
- `isbn` comes second, so it is a **clustering column**. It tells the books of one author apart
  and sorts them.

A row is replaced only if **both** values are the same. In `books_wrong_key`, the author alone
was enough to replace it.

Now ask for something that is not the partition key:

```cql
SELECT * FROM books_by_author WHERE title = 'Bread and Weather';

InvalidRequest: Error from server: code=2200 [Invalid query] message="Cannot execute this query
as it might involve data filtering and thus may have unpredictable performance. If you want to
execute this query despite the performance unpredictability, use ALLOW FILTERING"
```

Cassandra refuses, as in Unit 1. If the application needs this query, it needs another table
with `title` as the partition key.

### 4. See the tokens

`token()` is a built-in CQL function that runs the same hash Cassandra uses to place data. Give it
the partition key, and you get the partition's token. It is not a column in the table:

```cql
SELECT author, token(author), title FROM books_by_author;
```

You didn't create a token column, and `DESCRIBE TABLE books_by_author;` won't show one. In your
output the column is headed `system.token(author)` because built-in functions belong to the
`system` keyspace.

You should see exactly the same tokens. They depend only on the key, not on your cluster.

```text
 author | system.token(author) | title
--------+----------------------+---------------------------
 Moreau | -8528376193399504439 |         Bread and Weather
 Tanaka | -4869588709153699132 |      The Patient Gardener
 Haddad |  -167506720916906719 | Letters from a Lighthouse
   Lind |  2480888771401209115 |     The Clockwork Harbour
 Okafor |  7651738503528397327 |           Notes on Rivers
 Okafor |  7651738503528397327 |            Notes on Lakes
```

- `Okafor` appears twice with the same token. Both books are in one partition. This is the PRIMARY KEY (author, isbn) at work: the token comes from author only, and isbn doesn't affect it.
- The rows are sorted by token, from lowest to highest, not alphabetically. Without a WHERE, Cassandra walks through the token range from start to end and returns partitions as it meets them.
- The rows are sorted by token, not by name.
- `token(title)` works too, because `title` is also text, but the result means nothing here. Only
  the token of the partition key decides where a row is stored.
- Within Okafor, Rivers comes before Lakes. That's the clustering column: b-002 sorts before b-004.
- Five tokens mean five partitions, although there are six rows.

Similar keys get unrelated tokens. For comparison:

| Key | Token |
|---|---|
| `Lind` | `2480888771401209115` |
| `Lund` | `1868211562652783710` |

### 5. Find the owner

Leave `cqlsh` with `EXIT`. `nodetool getendpoints` takes a keyspace, a table and a partition
key, and tells you which node holds that partition:

```bash
for author in Okafor Lind Haddad Moreau Tanaka; do
  echo "$author: $(docker exec cassandra-1 nodetool getendpoints partitions_lab books_by_author $author)"
done

Okafor: 172.28.0.12
Lind: 172.28.0.13
Haddad: 172.28.0.13
Moreau: 172.28.0.13
Tanaka: 172.28.0.11
```

> The authors here have last names only, because `nodetool` cannot handle spaces in a key. Its
> start script splits every argument at the spaces, even if you use quotes. Cassandra itself has
> no problem with such keys.

| Address | Node |
|---|---|
| `172.28.0.11` | cassandra-1 |
| `172.28.0.12` | cassandra-2 |
| `172.28.0.13` | cassandra-3 |

Your owners will differ from other people's, because each new cluster divides the token ranges
in its own way. Here node 3 has three of the five partitions, although each node owns about a
third of the token range. With so few partitions, that is normal. With thousands, the spread
would be close to even.

### 6. Break it

Pick one author stored on node 2 or 3, and one stored on another node. If all five are on node
1, insert a few more authors first.

The commands below follow the example output: `Haddad` is on node 3 and `Okafor` is on node 2.
**Replace the names and the node number with your own.**

**Predict:** which of the queries works when that node is down?

```bash
make stop N=3
sleep 20
make status
make cql
```

The stopped node now shows `DN`: **D**own and **N**ormal.

```cql
SELECT * FROM partitions_lab.books_by_author WHERE author = 'Haddad';
SELECT * FROM partitions_lab.books_by_author WHERE author = 'Okafor';
SELECT * FROM partitions_lab.books_by_author;
```

<details><summary>Output</summary>

```cql
cqlsh> SELECT * FROM partitions_lab.books_by_author WHERE author = 'Haddad';
NoHostAvailable: ('Unable to complete the operation against any hosts', {<Host: 127.0.0.1:9042 dc1>: Unavailable('Error from server: code=1000 [Unavailable exception] message="Cannot achieve consistency level ONE" info={\'consistency\': \'ONE\', \'required_replicas\': 1, \'alive_replicas\': 0}')})

cqlsh> SELECT * FROM partitions_lab.books_by_author WHERE author = 'Okafor';

 author | isbn  | title
--------+-------+-----------------
 Okafor | b-002 | Notes on Rivers
 Okafor | b-004 |  Notes on Lakes

(2 rows)

cqlsh> SELECT * FROM partitions_lab.books_by_author;
NoHostAvailable: ('Unable to complete the operation against any hosts', {<Host: 127.0.0.1:9042 dc1>: Unavailable('Error from server: code=1000 [Unavailable exception] message="Cannot achieve consistency level ONE" info={\'consistency\': \'ONE\', \'required_replicas\': 1, \'alive_replicas\': 0}')})
```

</details>

**`Okafor` works, `Haddad` fails.** `NoHostAvailable` sounds as if the whole cluster is down, but
it is not. The useful part is at the end of the message:

- `required_replicas: 1`: the query needs an answer from one node that has this partition.
- `alive_replicas: 0`: no such node is up.

Node 1 received the query and knew exactly where the data was, but could not reach it.

**Reading the whole table fails too**, although two of the three nodes are up. A full read needs
every token range, and one part is missing. Cassandra returns an error rather than an incomplete
answer that looks complete.

With one replica, losing a node makes *part* of your data unavailable. Queries for other
partitions keep working.

### 7. Fix it with more replicas

Bring the node back. Repeat `make status` until all three show `UN`:

```bash
make start N=3
make status
```

Ask for three copies instead of one:

```bash
make cql
```

Before changing we can check:

```cql
cqlsh> DESCRIBE KEYSPACE partitions_lab;

CREATE KEYSPACE partitions_lab WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': '1'}  AND durable_writes = true;

CREATE TABLE partitions_lab.books_by_author (
    author text,
    isbn text,
    title text,
    PRIMARY KEY (author, isbn)
) WITH CLUSTERING ORDER BY (isbn ASC)
    ...

CREATE TABLE partitions_lab.books_wrong_key (
    author text PRIMARY KEY,
    isbn text,
    title text
) WITH additional_write_policy = '99p'
    ...

```

The first lines of the output show the replication setting, followed by your tables.

```cql
ALTER KEYSPACE partitions_lab
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 3};
EXIT
```

**Do not repair yet.** Look at the cluster first:

```bash
$ make status
...
--  Address      Load        Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  292.48 KiB  16      100.0%            d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  188.53 KiB  16      100.0%            3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  235.45 KiB  16      100.0%            baa2361e-244d-4c96-ada0-47b517e89c2c  rack1
```

Every node owns 100%, because three copies on three nodes means that each node should have
everything. The loop from step 5 also lists three addresses for every author.

**But does each node really have the data?** Ask all three for a partition that was only on
node 3:

```bash
for n in 1 2 3; do
  echo "== cassandra-$n"
  docker exec cassandra-$n cqlsh -e "SELECT * FROM partitions_lab.books_by_author WHERE author = 'Haddad'"
done
```

```bash
== cassandra-1

 author | isbn | title
--------+------+-------


(0 rows)
== cassandra-2

 author | isbn | title
--------+------+-------


(0 rows)
== cassandra-3

 author | isbn  | title
--------+-------+---------------------------
 Haddad | b-005 | Letters from a Lighthouse

(1 rows)
```

Only node 3 has the book. Nodes 1 and 2 return no rows, and no error either.

**Why does each node answer from its own data?**

1. `docker exec cassandra-1 cqlsh` connects to node 1, so node 1 is the coordinator.
2. By default, `cqlsh` needs an answer from one replica (`ONE`).
3. After the `ALTER`, node 1 is itself a replica for this partition. It prefers the closest
   replica, and nothing is closer than itself.
4. It finds nothing and returns that. With `ONE`, it does not ask anyone else, so it cannot know
   that node 3 has the book.

Before the `ALTER`, node 1 was not a replica, so it had to ask node 3 and you got the right
answer.

**Why this is worse than an error:**

| | Step 6: one copy, node 3 down | Now: three copies, no repair |
|---|---|---|
| You ask for Haddad | A clear error | An empty answer |
| What an application concludes | Something is wrong, try again | Haddad has no books |

The second is more dangerous. An application would conclude that Haddad has no books. That's why,
on a real cluster, you run the repair right after raising the number of copies.

**Why did `status` not show it?** `ALTER KEYSPACE` changes the rule, but does not copy existing
data. `Owns` and `getendpoints` are calculated from the rule, so they show where data *should*
be, not where it is. `Load` does not help either: it is the size of all data on disk, including
system tables, and does not say what is missing.

#### How to check whether replicas differ

`nodetool repair` can compare the replicas without changing anything:

```bash
docker exec cassandra-1 nodetool repair --full --preview partitions_lab
```

If the replicas differ, the report says how much data a repair would copy. If they match, it
says `Previewed data was in sync`. The comparison reads all the data, so on a large cluster it
is slow and heavy. It is not something to run every minute.

That is why, in practice, you do not wait for a sign that something is wrong:

- **Repair regularly.** Nodes can also miss writes while they are down. The documentation
  recommends repairing every node at least once every 7 days.
- **Repair fully after raising the number of replicas**, as here. `ALTER KEYSPACE` prints a
  warning to remind you.

The Operations track covers repair in detail.

#### Repair

A *repair* compares the replicas and copies what is missing:

```bash
docker exec cassandra-1 nodetool repair --full partitions_lab
```

Run the loop that asks all three nodes again. Now all of them return the book. Run the preview
again too: the data should be in sync.

Now repeat step 6: stop the same node and run the three queries again.

```bash
make stop N=3
sleep 20
make cql
```

This time all three work, including the one that reads the whole table. One node is down, but the
other two have a copy of everything.

### 8. Clean up

Leave `cqlsh` with `EXIT` and bring the stopped node back. Repeat `make status` until all three
nodes show `UN`:

```bash
make start N=3
make status
```

Then delete the keyspace with both tables:

```bash
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE partitions_lab"
```

Choose what to do with the cluster:

| Command | What happens | When to use it |
|---|---|---|
| Nothing | The three nodes keep running | You continue with the next unit now |
| `make down` | Removes the containers, keeps the data | You take a break. `make cluster` brings the same cluster back |
| `make reset` | Removes the containers **and all data** | You want to start again with an empty cluster |

## Questions

**1. In `PRIMARY KEY ((country, city), street)`, can you query by `country` alone?**

<details><summary>Answer</summary>

No, Cassandra refuses the query. The token is computed from `country` and `city` together, so
without both it cannot tell which node to ask. `ALLOW FILTERING` would make the query run, but by
reading the whole table. If you need this query, create another table partitioned by `country`, as
long as those partitions stay a reasonable size.

</details>

**2. You store sensor readings with `PRIMARY KEY (sensor_id, reading_time)`. What goes wrong
after a few years?**

<details><summary>Answer</summary>

Each sensor's partition grows without limit, and reads from it get slower. Add a time bucket, for
example `PRIMARY KEY ((sensor_id, day), reading_time)`. The price is that a week of readings is now
spread over several partitions, one for each day. How long the period should be depends on how often
the sensor reports: for one reading per hour, a month or a year is enough.

</details>

**3. Why is `status`, with the values `active` and `inactive`, a poor partition key?**

<details><summary>Answer</summary>

There can be only two partitions, however many nodes you have, and they keep growing. With 100 nodes
and three copies, at most six nodes hold all the data and do all the work.

There is a second problem: you cannot update a primary key column. To change a row from `active` to
`inactive`, you would have to delete it and insert it again.

</details>

**4. Why was a repair needed after raising the number of replicas?**

<details><summary>Answer</summary>

`ALTER KEYSPACE` only changes which nodes *should* hold each partition. Existing rows are
not copied automatically. Until the repair, a new replica may answer that a row does not
exist, without any error.

</details>

**5. Your table has `PRIMARY KEY (author, title)`. An author publishes a second edition with
the same title. What happens?**

<details><summary>Answer</summary>

You still have one row, and no error. Both editions have the same primary key, so the new values
replace the old ones. If you leave a column out of the second `INSERT`, it keeps the value from the
first edition, so you can even end up with a mix of both. Add something that tells the editions
apart, such as `isbn`.

</details>

**6. You have three nodes and one copy of the data. One node goes down. Why do some queries work and
others fail?**

<details><summary>Answer</summary>

Each partition is on exactly one node. Queries for partitions on the two running nodes work. Queries
for partitions on the stopped node fail, because no other node has a copy. Reading the whole table
fails too, because it needs every partition.

</details>

**7. `nodetool status` shows that each node owns 100%. Does that prove that each node has all the
data?**

<details><summary>Answer</summary>

No. `Owns` is calculated from the replication setting and the token ranges. It shows what each node
*should* have. To compare what the replicas really have, use `nodetool repair --full --preview`.

</details>

## Further reading

- [Primary key, partition key and clustering columns](https://cassandra.apache.org/doc/5.0/cassandra/developing/cql/ddl.html)

- [Data modeling in the Cassandra documentation](https://cassandra.apache.org/doc/5.0/cassandra/developing/data-modeling/index.html)
- Video: [Partitions, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=Np5RJpCiCzM). Made for an older version of
  Cassandra, but the ideas still apply
