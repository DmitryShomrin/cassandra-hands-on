# Unit 6: Ring

**Cluster:** three nodes, `make cluster`. Later in the lab you add a fourth.

## What you will learn

- What the ring is, and how to find the owner of any row by hand
- Why a cluster can grow without moving most of its data
- Add a node to a running cluster, and remove it again
- Why the old nodes keep data they no longer own

## Theory

### What the ring is

Unit 2 showed that each partition key becomes a number, its *token*, and that each node owns some ranges of tokens.
**The ring is the map of all these ranges:** which node owns which part.

It is called a ring because it has no end. After the highest token, it continues with the lowest.

Here is a small one with three nodes, as if tokens went from 0 to 299. The six numbers on it are the tokens *of the nodes*.
Each one marks the end of a range:

```text
          40 node 1

                       90 node 2
280 node 3                            clockwise: the numbers go up,
                                      and after 299 comes 0
                      140 node 3
230 node 2

            190 node 1
```

| Node | Its tokens | The ranges it owns |
|---|---|---|
| Node 1 | 40 and 190 | 281 to 40 (across the end of the ring), and 141 to 190 |
| Node 2 | 90 and 230 | 41 to 90, and 191 to 230 |
| Node 3 | 140 and 280 | 91 to 140, and 231 to 280 |

**Why does each node appear twice?** Because in this example, each node has two ranges, as if `num_tokens` were 2. These are
the vnodes from Unit 2. The number two is only chosen to keep the picture small: in our lab, each node has 16 tokens, so the
real ring has 48.

One token per node would work too. But then each node would have a single large range, and a new node could take data from
only one of them. With several small ranges, it takes a little from many nodes.

**Two things are called "token".** Do not mix them up:

| Token of | Where it comes from | How many |
|---|---|---|
| A partition | The hash of its partition key | One for each partition |
| A node | Chosen when the node joins the cluster | `num_tokens` for each node, 16 by default |

The first is a position on the ring, and the second is a border. The next section puts them together.

The ring is not a network. The nodes are not connected in a circle, and each one can talk directly to every other. It is
only a way to say who owns what.

### Finding the owner

There is one rule: **start at the token of the partition and go up until you meet the first token of a node. That node is
the owner.**

| Token of the partition | The next token on the ring | Owner |
|---|---|---|
| 142 | 190 | Node 1 |
| 90 | 90, because the token itself counts too | Node 2 |
| 91 | 140 | Node 3 |
| 290 | None, so start again from the bottom: 40 | Node 1 |

So a token of a node is the **end** of a range. Node 3 has the token 140, and the one before it is 90, so node 3 owns
91 to 140. In the documentation you will see this as `(90, 140]`: without 90, with 140.

**With more than one copy,** keep going. The next *different* node gets the second copy, and so on. For token 142 and two
copies, that is node 1 (190) and then node 2 (230). Unit 11 covers replication and its rules for racks and datacenters.

### Who knows the ring?

Every node has the complete map, and the nodes keep each other up to date. So any node can take your query, calculate the
token, look up the owner and forward the query to it. That node is the *coordinator*, as in Unit 2. There is no main node
and no central directory that could fail.

The drivers from Unit 4 have a copy of the map too. With a prepared statement, they can send the query directly to a node
that has the data. That node is then coordinator and owner at the same time, which saves one trip over the network.

**Without a prepared statement,** the query gives the same result, usually with one more step. The driver sees only text. It
does not know which value in it is the partition key, so it cannot calculate the token. It sends the query to any node,
normally each time to the next one:

```text
prepared:       driver --> owner
not prepared:   driver --> any node (coordinator) --> owner
```

The coordinator can always find the owner, because it knows the table and reads the query. So a query never fails because
it reached the "wrong" node. With three nodes and three copies, there is no wrong node anyway: each one has the data. The
difference grows with the cluster. With 30 nodes and three copies, a random node has the data in only 10% of the cases.

A prepared statement alone is not enough: the driver must also be set up to use the map. The Python driver does this by
default, and in Go you have to turn it on, as you saw in [Unit 4](../04-connecting-an-application/README.md).

#### Why is there a coordinator at all?

The request does not *have* to go to another node first. With a token-aware driver, it goes directly to an owner. But some
node always has to play the part of the coordinator, because there is more to do than forwarding:

- **There are usually several owners.** With three copies, somebody has to send the write to all three, wait for as many
  answers as the consistency level asks for, and then tell the client that it worked.
- **An owner can be down.** Then the coordinator keeps the write for it as a *hint*, and delivers it later. Unit 13 is about
  that.
- **The client may not know the owner.** `cqlsh` simply uses the node it is connected to, and so does a driver without a
  prepared statement.

Since any node can do this, a client needs to reach only one of them, and it does not matter which.

### The hash must be the same everywhere

The part of Cassandra that turns a key into a token is called the *partitioner*. The default is `Murmur3Partitioner`. Its
tokens go from -2^63 to 2^63-1, and it spreads keys very evenly, even if they look alike.

For example, these keys differ in only one character:

| Key | Token | Position on the ring, from 0% (lowest) to 100% (highest) |
|---|---|---|
| `member-1` | -2353410789929008197 | 37% |
| `member-2` | -4732686256977927764 | 24% |
| `member-3` | 8212901196498587688 | 95% |
| `member-4` | 7475812168450877088 | 91% |
| `member-5` | 6035216609159609758 | 83% |
| `member-6` | 1843908263567672317 | 60% |

The tokens have nothing to do with the order of the keys. So members who joined one after another do not all end up on the
same node.

Now divide the ring into four equal parts, and count how many keys fall into each:

| Keys | Part 1 | Part 2 | Part 3 | Part 4 |
|---|---|---|---|---|
| `member-1` to `member-6` | 1 | 1 | 1 | 3 |
| `member-1` to `member-100` | 25 | 26 | 28 | 21 |
| `member-1` to `member-100000` | 25,113 | 25,156 | 24,746 | 24,985 |

With a few keys, the result is uneven, like a few throws of a die. With many, the parts become almost equal. Nobody has to
plan this: it follows from the hash.

**It spreads partitions, not rows.** If one partition is much larger or more popular than the others, the hash cannot help,
because a partition is never split.

All nodes must use the same one, and **you cannot change it once the cluster has data**. With another partitioner, every
key would get a different token, and nothing would be where Cassandra looks for it. In practice, leave the default.

### Growing

A simpler idea would be to calculate `hash % number of nodes`. With three nodes, the result is 0, 1 or 2, and that is the
node. But what happens when you add a fourth?

| Method | What moves when you go from 3 to 4 nodes |
|---|---|
| `hash % number of nodes` | About 75% of the data, because most results change |
| Ring | About 25%, only what the new node takes over |

On the ring, a new node puts its tokens between the existing ones, and nobody else's tokens change. Suppose node 4 joins
with the tokens 65 and 165:

```text
before:   41 ........ 90            141 ........ 190
             node 2                     node 1

after:    41 .. 65 | 66 .. 90       141 .. 165 | 166 .. 190
          node 4     node 2         node 4       node 1
```

Node 4 takes a part of node 2 and a part of node 1. The data of node 3 stays where it is.

#### Is that still even?

No, not in this example. Nodes 1 and 2 still have two *tokens* each, but their *ranges* are smaller now. Node 3 has given
nothing away. Count how many of the 300 possible tokens each node owns:

| | Node 1 | Node 2 | Node 3 | Node 4 |
|---|---|---|---|---|
| Before | 110 | 90 | 100 | – |
| After, with 65 and 165 | 85 | 65 | 100 | 50 |
| Perfectly even | 75 | 75 | 75 | 75 |

So it matters a lot **where** the new node puts its tokens. With 10 and 255 instead, it would take from nodes 1 and 3, and
the result would be better: 80, 90, 75 and 55.

#### How a new node chooses its tokens

Not at random, if you keep the default settings:

1. The possible places are the middle points of all existing ranges.
2. For each one, Cassandra calculates how much more even the ring would become if the new token were there.
3. It takes the best place, and repeats this until the node has all its tokens, 16 by default.

Two tokens, as in our example, cannot repair much. With 16, the new node can take a small part in 16 places, mostly where
the ranges are too large, so the result is much closer to even. It is not perfect, and it does not have to be.

The setting behind this is `allocate_tokens_for_local_replication_factor: 3`. As the name says, it plans for **three** copies
of the data. In a keyspace with one copy, like in this lab, the shares can be less even. Without this setting, the tokens are
random. Older versions worked like that, and it is why they needed 256 of them.

#### Why not shift all the borders a little?

It would be perfectly even, but much more data would have to move. Take the simplest case, with one range per node:

```text
3 nodes:   node 1: 0-99    node 2: 100-199    node 3: 200-299
4 nodes:   node 1: 0-74    node 2: 75-149     node 3: 150-224    node 4: 225-299
```

| Node | Must receive | From |
|---|---|---|
| Node 2 | 75-99 | Node 1 |
| Node 3 | 150-199 | Node 2 |
| Node 4 | 225-299 | Node 3 |

That is 150 of 300 tokens: **half of all data moves**, and half of it between nodes that were there before. On the
ring, data moves only to the new node, about a quarter. Cassandra accepts a small unevenness and saves a lot of copying.

### What happens when a node joins

1. The new node contacts a *seed*: a node whose address is in its configuration. From it, the new node learns about the
   others. In our lab, `cassandra-1` is the seed.
2. It chooses its tokens.
3. It copies the data for its new ranges from the nodes that have it. This is called *streaming*. In `nodetool status` it
   is `UJ`: up and joining.
4. Meanwhile, **the old owners keep answering all reads**. New writes go to the old owners *and* to the new node, so it
   misses nothing.
5. When it has everything, it becomes `UN` and answers for its ranges.

The cluster works the whole time. That is what people mean by *scaling without downtime*.

Two things to know before you do this for real:

- **Add one node at a time.** Wait until it is `UN` before you start the next.
- **The old nodes do not delete what they have given away.** They no longer use it, but it stays on their disks until you
  run `nodetool cleanup`. This is on purpose: if something goes wrong with the new node, the data is still there.

### Leaving

`nodetool decommission` does the same in the other direction. The node gives its ranges back, streams its data to the new
owners, and then leaves the ring. Run it on the node that should go.

It works only while the node is alive. For a dead node, there are other ways, and the Operations track covers them.

### Does twice as many nodes mean twice as fast?

For queries with a partition key, nearly. Each one needs only the few nodes that hold the data, so with more nodes, each
has fewer queries to answer.

More nodes do **not** help with:

- **A hot partition.** It stays on the same number of nodes, however many there are.
- **Queries without a partition key.** They have to ask the whole ring, and a larger ring means asking more nodes.

The other way to grow is a bigger machine. That helps up to a point, but it has a limit, and that one machine can still
fail.

## Lab

### 1. Start the cluster and create a table

```bash
make cluster
make status
```

When all three show `UN`:

```bash
make cql
```

```cql
CREATE KEYSPACE ring_lab
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 1};

USE ring_lab;

CREATE TABLE books_by_author (
  author text,
  isbn   text,
  title  text,
  PRIMARY KEY (author, isbn)
);

INSERT INTO books_by_author (author, isbn, title) VALUES ('Lind', 'b-001', 'The Clockwork Harbour');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Okafor', 'b-002', 'Notes on Rivers');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Haddad', 'b-005', 'Letters from a Lighthouse');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Moreau', 'b-006', 'Bread and Weather');
INSERT INTO books_by_author (author, isbn, title) VALUES ('Tanaka', 'b-007', 'The Patient Gardener');
EXIT
```

This keyspace keeps only **one copy** of the data (`'dc1': 1`), as in Unit 2. So each partition is on exactly one node, and
it is easy to see which one.

> Use one copy only for experiments like this. If that node fails, its data is unavailable, and if its disk breaks, the data
> is lost.

### 2. Print the ring

```bash
docker exec cassandra-1 nodetool ring ring_lab
```

There is one line for each token. **Question:** how many lines should there be?

<details><summary>Answer</summary>

48: three nodes with 16 tokens each. The extra line at the top, with only a token in it, repeats the last token of the
list. It shows that the ring is closed: this is where the range of the first token begins.

`nodetool` also warns you that this command prints all tokens, and that `nodetool status` is the better one for a quick
look.

</details>

<details><summary>Example output (shortened)</summary>

```text
Address           Rack        Status State   Load            Owns                Token
                                                                                 9203664076559177169
172.28.0.12       rack1       Up     Normal  242.61 KiB      31.64%              -9009464061288410914
172.28.0.11       rack1       Up     Normal  261.02 KiB      32.65%              -8629782299729035664
172.28.0.13       rack1       Up     Normal  258.19 KiB      35.71%              -8265189140756885780
172.28.0.12       rack1       Up     Normal  242.61 KiB      31.64%              -7975163414613006546
172.28.0.12       rack1       Up     Normal  242.61 KiB      31.64%              -7548876913331877156
...
172.28.0.13       rack1       Up     Normal  258.19 KiB      35.71%              9203664076559177169
```

</details>

How to read it:

- **Only the token is about this one line.** `Load` and `Owns` describe the whole node, so they are the same in all of its 16
  lines.
- **Each line is a range that ends at its token.** In the example, the second line belongs to node 1. It owns everything above
  -9009464061288410914, up to and including -8629782299729035664.
- **The first line is the range across the end of the ring.** It begins after the highest token, 9203664076559177169, and
  ends at the lowest, -9009464061288410914.
- **The nodes are mixed.** Sometimes two lines in a row belong to the same node. Together, they are then just one longer range.
- **The ranges are not equally large.** In the example, they are between 1.3% and 3.2% of the ring. Added up over 16 ranges,
  the differences become smaller: 31.64%, 32.65% and 35.71%.

We need only the tokens and their owners, sorted. Save them in a file, because you will compare it later:

```bash
docker exec cassandra-1 nodetool ring ring_lab | awk '$3 == "Up" {print $NF, $1}' | sort -n > /tmp/ring-before.txt
cat /tmp/ring-before.txt
```

Now each line is the end of a range, followed by its owner.

### 3. Find an owner by hand

Get the tokens of the partitions:

```bash
docker exec cassandra-1 cqlsh -e "SELECT author, token(author) FROM ring_lab.books_by_author"
```

```text
 author | system.token(author)
--------+----------------------
 Moreau | -8528376193399504439
 Tanaka | -4869588709153699132
 Haddad |  -167506720916906719
   Lind |  2480888771401209115
 Okafor |  7651738503528397327
```

**Predict:** look at your list from step 2. Which node owns `Okafor`? Apply the rule: the first token that is equal or
higher. Then check your answer:

```bash
docker exec cassandra-1 nodetool getendpoints ring_lab books_by_author Okafor
```

Do the same for `Tanaka`. With negative numbers, be careful with the direction: -4 is higher than -5.

<details><summary>Let the computer do it</summary>

```bash
for t in -8528376193399504439 -4869588709153699132 -167506720916906719 2480888771401209115 7651738503528397327; do
  echo "$t -> $(awk -v t=$t '$1 >= t {print; exit}' /tmp/ring-before.txt)"
done
```

If one line shows no owner, the token is higher than the last one on the ring. Then the owner is the one in the first line
of the file.

</details>

You have just done what every coordinator does for every query.

### 4. Read a part of the ring

You can also ask for a range of tokens:

```bash
docker exec cassandra-1 cqlsh -e "SELECT author, token(author) FROM ring_lab.books_by_author WHERE token(author) >= 0"
```

**Predict:** which authors come back?

<details><summary>Answer</summary>

`Lind` and `Okafor`, because only their tokens are not negative.

Cassandra does not complain about `ALLOW FILTERING` here, because this is not a search. It reads one continuous part of the
ring. Tools that have to read a whole table, for example for an export, use this: they split the ring into many ranges and
read them one by one, or in parallel.

</details>

### 5. Is the data really spread evenly?

Five partitions are too few to see it. Write 100,000, with one copy each:

```bash
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE IF EXISTS keyspace1"
docker exec cassandra-1 /opt/cassandra/tools/bin/cassandra-stress write n=100000 \
  -schema "replication(factor=1)" -rate threads=16 -node cassandra-1
```

You will count the partitions on each node several times, so define a small function in your terminal:

```bash
count() {
  for n in "$@"; do
    docker exec cassandra-$n nodetool flush keyspace1
    echo "cassandra-$n: $(docker exec cassandra-$n nodetool tablestats keyspace1.standard1 | grep 'Number of partitions')"
  done
}
```

Look at the cluster with `make status`. This time, `Owns` shows only question marks:

```text
--  Address      Load        Tokens  Owns  Host ID                               Rack
UN  172.28.0.11  241.16 KiB  16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  258.19 KiB  16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  242.61 KiB  16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless
```

**Nothing is broken.** How much a node owns depends on the keyspace, because each keyspace has its own replication settings.
There are now two: `ring_lab` uses `NetworkTopologyStrategy`, and `cassandra-stress` has created `keyspace1` with
`SimpleStrategy`. Both keep one copy, but the settings are not the same, so Cassandra does not know which one you mean. Name
the keyspace, and the percentages are back.

**Why is `Load` still so small?** It counts only what is on disk, and the new rows are probably still in the memtables.

**Predict:** how many partitions does each node have? Look at `Owns` first, this time for `keyspace1`:

```bash
docker exec cassandra-1 nodetool status keyspace1
count 1 2 3
```
<details><summary>Output</summary>

```bash
docker exec cassandra-1 nodetool status keyspace1
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load        Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  241.16 KiB  16      32.7%             d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  230.55 KiB  16      35.7%             3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  277.46 KiB  16      31.6%             baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

count 1 2 3
cassandra-1: 		Number of partitions (estimate): 33258
cassandra-2: 		Number of partitions (estimate): 31974
cassandra-3: 		Number of partitions (estimate): 35598
```

</details>

<details><summary>Answer</summary>

About 33,000 each, close to the percentage in `Owns`. Together they have about 100,000, because there is only one copy. The
numbers are estimates, so they do not add up exactly.

Example:

| | `Owns` | Expected, of 100,000 | `count` |
|---|---|---|---|
| Node 1 | 32.7% | 32,700 | 33,258 |
| Node 2 | 31.6% | 31,600 | 31,974 |
| Node 3 | 35.7% | 35,700 | 35,598 |
| Together | 100% | 100,000 | 100,830 |

`Owns` is a share of the *tokens*. It is also close to the share of the *data*, because the hash spreads the keys evenly and
there are many of them.

</details>

Write these three numbers down.

### 6. Add a node while the cluster is working

> **Four nodes need more memory.** Give Docker about 8 GB. If a node stops with exit code 137, there was not enough.

Open a second terminal and let it read all five books again and again:

```bash
while true; do
  result=$(docker exec cassandra-1 cqlsh -e "SELECT title FROM ring_lab.books_by_author" 2>&1)
  if echo "$result" | grep -q '(5 rows)'
  then echo "$(date +%T) ok"
  else echo "$(date +%T) FAILED: $result"
  fi
  sleep 1
done
```

It checks that all five books come back. It is not enough to check that the query ran without an error: if a book were missing,
Cassandra would simply return fewer rows, and that is a normal answer. You saw this in Unit 2, step 7.

It reads all books and not only one, because you do not know yet which of them will move to the new node.

**Predict:** how many reads will fail while the new node joins?

In the first terminal, start node 4:

```bash
docker compose -f infra/docker/compose.yaml up -d cassandra-4
```

Repeat these until node 4 is `UN`. It takes one or two minutes:

```bash
make status
docker exec cassandra-4 nodetool netstats | head -20
```

<details><summary>Output</summary>

```bash
$ docker ps
CONTAINER ID   IMAGE             COMMAND                  CREATED          STATUS                             PORTS                                         NAMES
ed5acc283a41   cassandra:5.0.9   "docker-entrypoint.s…"   11 seconds ago   Up 11 seconds (health: starting)   7000-7001/tcp, 7199/tcp, 9042/tcp, 9160/tcp   cassandra-4
83732db6e014   cassandra:5.0.9   "docker-entrypoint.s…"   37 minutes ago   Up 36 minutes (healthy)            7000-7001/tcp, 7199/tcp, 9042/tcp, 9160/tcp   cassandra-3
0f05d6eeb15c   cassandra:5.0.9   "docker-entrypoint.s…"   37 minutes ago   Up 36 minutes (healthy)            7000-7001/tcp, 7199/tcp, 9042/tcp, 9160/tcp   cassandra-2
19acdf902b3e   cassandra:5.0.9   "docker-entrypoint.s…"   37 minutes ago   Up 37 minutes (healthy)            127.0.0.1:9042->9042/tcp                      cassandra-1

$ make status
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load      Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.91 MiB  16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  8.64 MiB  16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB  16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: JOINING
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              0         0
Small messages                  n/a         0              2         0
Gossip messages                 n/a         0             62         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load      Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.91 MiB  16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.13  8.64 MiB  16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB  16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: JOINING
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              0         0
Small messages                  n/a         0              2         0
Gossip messages                 n/a         0             99         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load       Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.91 MiB   16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UJ  172.28.0.14  30.89 KiB  16      ?     83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.64 MiB   16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB   16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: JOINING
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              0         0
Small messages                  n/a         0              2         0
Gossip messages                 n/a         0            124         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load       Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.91 MiB   16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UJ  172.28.0.14  30.89 KiB  16      ?     83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.64 MiB   16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB   16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: JOINING
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              0         0
Small messages                  n/a         0              2         0
Gossip messages                 n/a         0            176         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load       Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.92 MiB   16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.14  30.89 KiB  16      ?     83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.64 MiB   16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB   16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: NORMAL
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              0         0
Small messages                  n/a         0              2         0
Gossip messages                 n/a         0            217         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load      Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.92 MiB  16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.14  4.66 MiB  16      ?     83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.64 MiB  16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.78 MiB  16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: NORMAL
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              3         0
Small messages                  n/a         0              5         0
Gossip messages                 n/a         0            250         0

$ make status                                         
docker exec cassandra-1 nodetool status
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load      Tokens  Owns  Host ID                               Rack 
UN  172.28.0.11  7.92 MiB  16      ?     d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.14  4.66 MiB  16      ?     83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.64 MiB  16      ?     3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.79 MiB  16      ?     baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

Note: Non-system keyspaces don't have the same replication settings, effective ownership information is meaningless

$ docker exec cassandra-4 nodetool netstats | head -20
Mode: NORMAL
Not sending any streams.
Read Repair Statistics:
Attempted: 0
Mismatch (Blocking): 0
Mismatch (Background): 0
Pool Name                    Active   Pending      Completed   Dropped
Large messages                  n/a         0              3         0
Small messages                  n/a         0              6         0
Gossip messages                 n/a         0            312         0
```

</details>

In `status`, node 4 goes through these phases:

```text
                                            (not in the list yet)
UJ  172.28.0.14  30.89 KiB  16      ?       joining
UN  172.28.0.14  30.89 KiB  16      ?       finished, but Load is still the old number
UN  172.28.0.14  4.66 MiB   16      ?       about a minute later
```

- **Not in the list:** node 4 has started and is still learning about the cluster. Its own `netstats` already says
  `Mode: JOINING`, but the others do not know yet that it wants to join.
- **`UJ`:** it has chosen its tokens and announced them. Most of this time it only waits, so that all nodes hear about it
  before any data moves.
- **`UN`:** it has its data and answers for its ranges. `Load` follows later, because nodes tell each other this number only
  about once a minute. So at first it looks as if node 4 were empty.

`netstats` would also show which files are being copied, and from which nodes. With so little data, this takes only a moment,
and you will probably see `Not sending any streams` every time. At the very beginning, the command may fail, because the node
is not ready for `nodetool` yet.

The log of node 4 has recorded all of it, so you can look at it afterwards:

```bash
docker logs cassandra-4 2>&1 | grep -E 'JOINING|Selected tokens|for keyspace keyspace1|All sessions completed'
```

<details><summary>Example output (shortened)</summary>

```text
17:28:05,224 JOINING: waiting for ring information
17:28:16,230 JOINING: schema complete, ready to bootstrap
17:28:16,236 JOINING: getting bootstrap token
17:28:32,269 Selected tokens [-43393084667160789, 7500664734947171700, 825511027590457256, ...]
17:28:32,292 JOINING: sleeping 30000 ms for pending range setup
17:29:02,293 JOINING: Starting to bootstrap...
17:29:02,299 Bootstrap: range Full(/172.28.0.14:7000,(1603615724335837170,1819278686729345719])
             exists on Full(/172.28.0.13:7000,(1603615724335837170,2034941649122854268]) for keyspace keyspace1
...          (15 more ranges)
17:29:02,687 All sessions completed
17:29:02,696 JOINING: Finish joining ring
```

</details>

| Time | What node 4 does |
|---|---|
| 17:28:05 | Learns about the other nodes and the tables |
| 17:28:32 | Has chosen its 16 tokens, and announces them. From now on it is `UJ` |
| until 17:29:02 | Waits for 30 seconds, so that every node knows, and sends it the new writes too |
| 17:29:02 | Copies the data, in 0.4 seconds |
| 17:29:02 | Is a full member, `UN` |

The long `Bootstrap: range` line says which part of the ring is copied from where. Here, node 3 had the range that ends at
2034941649122854268. Node 4 takes the first part of it, up to 1819278686729345719. That is exactly the middle, as described in
"How a new node chooses its tokens".

Now look at the loop in your second terminal. How many reads have failed?

<details><summary>Answer</summary>

None should fail. Until node 4 is ready, the old owner answers.

Each book has only one copy, so this is not because of another replica. It works because an old owner hands over only when the
new one has everything.

</details>

Stop the loop with `Ctrl+C`.

### 7. What has changed on the ring?

Save the ring again, and compare:

```bash
docker exec cassandra-1 nodetool ring ring_lab | awk '$3 == "Up" {print $NF, $1}' | sort -n > /tmp/ring-after.txt
diff /tmp/ring-before.txt /tmp/ring-after.txt
```

**Predict:** how many lines are new, and how many have changed or disappeared?

<details><summary>Answer</summary>

16 new lines, all starting with `>` and ending with `172.28.0.14`. No line starts with `<`, so no old token has changed.
Node 4 has put its tokens between the others.

</details>

#### Is the new ring even?

In the example cluster, all 16 new tokens are exactly in the middle of an old range. Calculated from the ring, this is what each
node owns:

| Copies | | Node 1 | Node 2 | Node 3 | Node 4 | Perfectly even |
|---|---|---|---|---|---|---|
| One | Before | 32.7% | 31.6% | 35.7% | – | 33.3% |
| One | After | 27.1% | 24.0% | 29.8% | 19.0% | 25% |
| Three | Before | 100% | 100% | 100% | – | 100% |
| Three | After | 74.7% | 74.7% | 77.4% | 73.2% | 75% |

With one copy, node 4 got clearly less than a quarter. With three copies, the result is almost perfect. This is what the setting
`allocate_tokens_for_local_replication_factor: 3` is for: real clusters usually keep three copies, so Cassandra plans for that.

Check who owns the authors now. Did any of them move?

```bash
for author in Okafor Lind Haddad Moreau Tanaka; do
  echo "$author: $(docker exec cassandra-1 nodetool getendpoints ring_lab books_by_author $author)"
done
```

An author either has the same owner as before or has moved to node 4. None can move between the old nodes.

### 8. The data that stayed behind

**Predict:** there are still 100,000 partitions with one copy each. What do you get when you add up these four numbers?

```bash
docker exec cassandra-1 nodetool status keyspace1
count 1 2 3 4
```

<details><summary>Output</summary>

```bash
$ docker exec cassandra-1 nodetool status keyspace1
Datacenter: dc1
===============
Status=Up/Down
|/ State=Normal/Leaving/Joining/Moving
--  Address      Load      Tokens  Owns (effective)  Host ID                               Rack 
UN  172.28.0.11  7.99 MiB  16      27.1%             d61e2901-d6b0-4753-81e3-db6eb2e83cf0  rack1
UN  172.28.0.14  4.63 MiB  16      19.0%             83579080-a32e-4704-8c23-4cc766f5f264  rack1
UN  172.28.0.13  8.67 MiB  16      29.8%             3a89ba2f-209d-4c7a-86a1-b866af1d4fb9  rack1
UN  172.28.0.12  7.81 MiB  16      24.0%             baa2361e-244d-4c96-ada0-47b517e89c2c  rack1

$ count 1 2 3 4
cassandra-1: 		Number of partitions (estimate): 33258
cassandra-2: 		Number of partitions (estimate): 31974
cassandra-3: 		Number of partitions (estimate): 35598
cassandra-4: 		Number of partitions (estimate): 19032
```

</details>

<details><summary>Answer</summary>

More than 100,000. In the example cluster, node 4 owns about 19% of the ring, so the sum should be about 119,000. Nodes 1 to 3 have as many as before. They have
given away a part of their ranges, but the data is still on their disks.

`Owns` has already changed, because it is calculated from the ring, not from the files. It adds up to 100% again. The four
shares may not be equal: Cassandra chose the tokens for three copies, and this keyspace has only one.

Queries are not affected. Cassandra asks only the owner, so nobody sees the old copies.

Example:

| | `Owns` now | Before node 4 joined | `count` now | It needs only about |
|---|---|---|---|---|
| Node 1 | 27.1% | 33,258 | 33,258 | 27,000 |
| Node 2 | 24.0% | 31,974 | 31,974 | 24,000 |
| Node 3 | 29.8% | 35,598 | 35,598 | 30,000 |
| Node 4 | 19.0% | – | 19,032 | 19,000 |
| Together | 100% | 100,830 | 119,862 | 100,000 |

</details>

Now that node 4 works, delete them:

```bash
for n in 1 2 3; do
  docker exec cassandra-$n nodetool cleanup keyspace1
  docker exec cassandra-$n nodetool cleanup ring_lab
done
count 1 2 3 4
```

<details><summary>Output</summary>

```bash
count 1 2 3 4
cassandra-1: 		Number of partitions (estimate): 27376
cassandra-2: 		Number of partitions (estimate): 24176
cassandra-3: 		Number of partitions (estimate): 29733
cassandra-4: 		Number of partitions (estimate): 19032
```

</details>

**Predict:** which node loses the most, and what is the new sum?

<details><summary>Answer</summary>

The sum is about 100,000 again. The node that gave the largest part of the ring to node 4 loses the most. In the example, that
is node 2, which went from 31.6% to 24.0%:

| | Before the cleanup | After | Deleted |
|---|---|---|---|
| Node 1 | 33,258 | 27,376 | 5,882 |
| Node 2 | 31,974 | 24,176 | 7,798 |
| Node 3 | 35,598 | 29,733 | 5,865 |
| Node 4 | 19,032 | 19,032 | – |
| Together | 119,862 | 100,317 | 19,545 |

The three nodes have deleted about as many partitions as node 4 has received.

</details>

Node 4 needs no cleanup, because it has never owned anything else.

On a real cluster, run `cleanup` on one node after another. It rewrites SSTables, and that is a lot of work for the disk.

### 9. Remove the node again

**Predict:** node 4 has the only copy of all its partitions. What happens to them when it leaves?

Start the loop from step 6 again in the second terminal, to see whether any read fails. Then:

```bash
docker exec cassandra-4 nodetool decommission
```

The command ends when the node has left. From another terminal, `make status` shows it as `UL`, up and leaving, while it is
still streaming.

```bash
make status
count 1 2 3
docker exec cassandra-1 nodetool ring ring_lab | awk '$3 == "Up" {print $NF, $1}' | sort -n | diff /tmp/ring-before.txt -
```

<details><summary>Output</summary>

```bash
count 1 2 3
cassandra-1: 		Number of partitions (estimate): 33258
cassandra-2: 		Number of partitions (estimate): 31974
cassandra-3: 		Number of partitions (estimate): 35598
```

</details>

<details><summary>Answer</summary>

Nothing is lost. Before it left, node 4 sent its data to the new owners. Each of the three nodes has about 33,000 partitions
again. `diff` prints nothing: without the tokens of node 4, the ring is the same as in step 2.

In the example, even the estimates are the same as in step 5, and no read failed:

| | Step 5, three nodes | With node 4, after the cleanup | After node 4 has left |
|---|---|---|---|
| Node 1 | 33,258 | 27,376 | 33,258 |
| Node 2 | 31,974 | 24,176 | 31,974 |
| Node 3 | 35,598 | 29,733 | 35,598 |
| Node 4 | – | 19,032 | – |

In `make status`, node 4 is not shown as `DN`. It is not in the list at all, because it is no longer a member.

</details>

**What if you had used `make kill` instead?** With one copy, the partitions of node 4 would have been unavailable. Going down
is not the same as leaving: a node that is down is still on the ring and still owns its ranges, because Cassandra expects it
to come back.

### 10. Clean up

Remove the container of node 4 together with its data. A decommissioned node cannot simply be started again:

```bash
docker compose -f infra/docker/compose.yaml rm -sfv cassandra-4
```

Then delete the keyspaces and their snapshots:

```bash
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE ring_lab"
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE keyspace1"
for n in 1 2 3; do
  docker exec cassandra-$n nodetool clearsnapshot --all
done
```

Keep the cluster running, or stop it with `make down`.

> If you stop in the middle of this lab, do steps 9 and 10 first. Otherwise nodes 1 to 3 wait for a node 4 that no longer
> exists.

## Questions

**1. A ring goes from 0 to 299. The tokens are 40 (node 1), 90 (node 2), 140 (node 3), 190 (node 1), 230 (node 2) and 280
(node 3). Who owns tokens 190, 191 and 285?**

<details><summary>Answer</summary>

- 190: node 1, because the token itself belongs to the range.
- 191: node 2, because the next token is 230.
- 285: node 1. There is no higher token, so you start again from the bottom, at 40.

</details>

**2. The same ring, with two copies. Which nodes hold token 285, and which hold token 200?**

<details><summary>Answer</summary>

- 285: node 1 (40), then node 2 (90).
- 200: node 2 (230), then node 3 (280).

</details>

**3. You add a fourth node to a full cluster of three, and it becomes `UN`. The disks of the old nodes are as full as
before. Why, and what do you do?**

<details><summary>Answer</summary>

They still have the data that now belongs to the new node. Run `nodetool cleanup` on each of the old nodes, one after
another.

Do not wait until the disks are completely full before you add a node: `cleanup` writes new files before it deletes the old
ones, so it needs some free space itself.

</details>

**4. One popular author gets so many reads that its node is overloaded. Does it help to add three nodes?**

<details><summary>Answer</summary>

Only a little. A partition is never split, so all these reads still go to the same node, or the same few nodes if there are
more copies. The new nodes can only take over *other* partitions from it.

What helps is a partition key that divides the author's books into several partitions, more copies for the reads, or a cache in
the application.

</details>

**5. A node is down for an hour. Does the ring change? Do the other nodes take over its ranges?**

<details><summary>Answer</summary>

No. The node keeps its tokens and is still the owner. Queries for its data need another copy. The ring changes only when
somebody adds or removes a node on purpose.

That makes sense: if the cluster moved all the data at every restart, it would be busy with copying most of the time.

</details>

**6. A cluster grows from four nodes to five. About how much data has to move on the ring? And how much would have to move with
`hash % number of nodes`?**

<details><summary>Answer</summary>

On the ring, about 20%: the new node takes over about one fifth, and nothing else moves.

With `hash % number of nodes`, about 80%. A key stays only if `hash % 4` and `hash % 5` are the same. That is true for 4 of every
20 numbers: 0, 1, 2 and 3.

</details>

**7. A new node is `UJ`. An application writes a row whose token is in one of its new ranges, and reads it straight after. Which
node gets the write, and which one answers the read?**

<details><summary>Answer</summary>

With one copy, the write goes to **both**: to the old owner, and to the new node. The read is answered by the old owner only.

The new node cannot answer reads yet, because it may not have received all the older data. But it must not miss new writes,
because otherwise it would be out of date when it takes over.

</details>

**8. You have added a fourth node. `nodetool status` shows 27%, 24%, 30% and 19% for a keyspace with one copy. Is something
wrong? Would you expect the same for a keyspace with three copies?**

<details><summary>Answer</summary>

Nothing is wrong. By default, Cassandra chooses the tokens so that they are even for **three** copies. With one copy, the shares
can be quite different.

With three copies, all four should be close to 75%. Together they make 300%, because each copy counts.

</details>

## Further reading

- [Dynamo: consistent hashing and the token ring](https://cassandra.apache.org/doc/5.0/cassandra/architecture/dynamo.html)
- [Adding, replacing, moving and removing nodes](https://cassandra.apache.org/doc/5.0/cassandra/managing/operating/topo_changes.html).
  Its advice to use 256 tokens is older than the current default of 16
- Video: [Ring, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=mfJHFyFvs2M). Made for an older version of
  Cassandra, but the ideas still apply
