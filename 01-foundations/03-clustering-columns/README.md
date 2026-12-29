# Unit 3: Clustering columns

**Cluster:** three nodes, `make cluster`

## What you will learn

- What clustering columns do: make rows unique and keep them sorted
- Read a slice of a partition, such as "everything since March"
- Why the order of the columns in the key decides which queries work
- Store rows newest first, and why that is worth deciding early
- See the order in the data file on disk

## Theory

### The second half of the primary key

Unit 2 was about the first half of the key: the partition key decides *which node* stores a row.
The clustering columns are the second half. They decide *where the row goes inside its partition*.

In this unit, a library stores which books its members have borrowed:

```text
PRIMARY KEY (member, loaned_on, isbn)
              |       |          |
              |      clustering columns
              |
             partition key
```

```text
partition 'Ada'
  ...
  2026-02-11  b-005  Letters from a Lighthouse
  2026-02-11  b-009  A History of Salt
  2026-03-02  b-002  Notes on Rivers
  2026-03-02  b-006  Bread and Weather
  2026-03-02  b-010  Small Engines
  2026-03-14  b-004  Notes on Lakes
  ...
```

Rows are sorted by the first clustering column, `loaned_on`. Rows with the same date are sorted by
the next one, `isbn`. It works like a phone book: by last name, then by first name.

Clustering columns do two jobs:

- **They make rows unique.** Ada borrowed three books on 2 March. Without `isbn` in the key,
  only the last one would be left, as you saw in Unit 2.
- **They sort the rows.** Cassandra keeps them in this order in the memtable and in every SSTable.
  It does not have to sort them when you read.

### How a new row gets into its place

You can insert rows in any order, and they still come back sorted. Nothing on disk is moved to make
that happen. The sorting is done in memory. On each replica:

1. **The write is added to the end of the commit log.** The commit log is *not* sorted. It keeps
   writes in the order they arrive, because it is only read after a crash.
2. **The row goes into the memtable, at the right position.** Cassandra finds the partition by its
   token, then compares the clustering columns with the rows already there. The memtable is a sorted,
   tree-like structure, so this takes only a few comparisons, and no other rows have to move.
3. **Later, the memtable is flushed.** It is already sorted, so Cassandra writes it from start to
   end into a new SSTable.

What if a row arrives after the flush, and belongs in the middle?

```text
SSTable 1 (on disk)      memtable (in memory)      what a query returns
  2026-02-11                                         2026-02-11
                           2026-03-02                2026-03-02
  2026-03-14                                         2026-03-14
```

The old file is not touched, because SSTables never change. The new row goes into the current
memtable, and later into another SSTable. Each of them is sorted, so when you read, Cassandra only
has to *merge* them: it looks at the next row from each and takes the one that comes first.

The more SSTables a partition is spread over, the more there is to merge. *Compaction* deals with
that: in the background, it merges several SSTables into one. It has its own unit later.

### Why sorted rows are useful

Because the rows are in order, Cassandra can find the start of what you want and read from there
until the end. This is called a *slice*: one continuous piece of a partition.

"Everything Ada borrowed since 1 March" is a slice. Cassandra does not look at the older rows.

### The left-to-right rule

You can use clustering columns in `WHERE`, but only in the order they have in the key, and without
skipping any. For `PRIMARY KEY (member, loaned_on, isbn)`:

| `WHERE` | Works? | Why |
|---|---|---|
| `member = ...` | Yes | The whole partition |
| `member = ... AND loaned_on = ...` | Yes | A slice: one day |
| `member = ... AND loaned_on >= ...` | Yes | A slice: from a date to the end |
| `member = ... AND loaned_on = ... AND isbn = ...` | Yes | One row |
| `member = ... AND isbn = ...` | No | Skips `loaned_on` |
| `member = ... AND loaned_on >= ... AND isbn = ...` | No | After a range, nothing more is allowed |

The phone book explains it. Finding everyone called "Smith" is easy, and so is "Smith, Anna".
Finding everyone called "Anna" means reading the whole book, because the Annas are spread all over
it.

**Why is nothing allowed after a range?** Because `isbn` is sorted only *within one day*. Here are
Ada's rows since 1 March, and the ones where `isbn` is `b-006` or higher:

```text
2026-03-02  b-002
2026-03-02  b-006   <-- match
2026-03-02  b-010   <-- match
2026-03-14  b-004
2026-04-06  b-011   <-- match
```

On 2 March alone, the matches are next to each other: one slice. Over several days, `isbn` starts
again from the beginning on each new date, so the matches have gaps between them. Cassandra would
have to read every row and throw some away. That is filtering, not reading a slice, so it refuses.

With `=` on the date you stay within one day, where `isbn` is sorted. That is why `=` can be followed
by another column and a range cannot.

So: use `=` from left to right, and a range (`>`, `>=`, `<`, `<=`) only on the last column you use.

### Choosing the order: `ASC` and `DESC`

| Word | Short for | Numbers | Dates | Text |
|---|---|---|---|---|
| `ASC` | Ascending, going up | 1, 2, 3 | Oldest first | A to Z |
| `DESC` | Descending, going down | 3, 2, 1 | Newest first | Z to A |

`ASC` is the default. If you write neither, you get `ASC`. You can use both words in two places.

**1. In the table: how the rows are stored**

```cql
CREATE TABLE ... WITH CLUSTERING ORDER BY (loaned_on DESC, isbn ASC);
```

Each clustering column has its own direction. Here the newest day comes first, and within one day
the books go from low to high `isbn`. Queries without `ORDER BY` return rows in this order.

The syntax, piece by piece:

| Piece | Meaning |
|---|---|
| `WITH` | Starts the table options. It comes after the closing `)` of the column list |
| `CLUSTERING ORDER BY` | The option that sets the order of rows inside each partition |
| `(loaned_on DESC, isbn ASC)` | The clustering columns, each with its direction |

- List the columns in the same order as in the primary key, starting with the first. You can leave
  out the last ones, and they get `ASC`. So `(loaned_on DESC)` means the same here.
- Only clustering columns are allowed, not the partition key and not other columns.
- Further options follow after `AND`, for example `AND comment = 'Loans, newest first'`.

Newest first fits many real questions: the latest messages, the last ten orders, the most recent
reading of a sensor.

**2. In a query: how the rows are read**

```cql
SELECT * FROM ... WHERE member = 'Ada' ORDER BY loaned_on DESC;
```

`ORDER BY` does not sort anything. Cassandra can read a partition in only two ways: forwards, in the
stored order, or backwards, in exactly the opposite order. For a table stored with the default,
`(loaned_on ASC, isbn ASC)`:

| `ORDER BY` | Works? | Why |
|---|---|---|
| `loaned_on ASC` | Yes | Forwards. The same as no `ORDER BY` |
| `loaned_on DESC` | Yes | Backwards. `isbn` is reversed too |
| `loaned_on DESC, isbn DESC` | Yes | The same as the line above, written in full |
| `loaned_on DESC, isbn ASC` | No | One column backwards and the other forwards is neither of the two |
| `isbn ASC` | No | Skips `loaned_on`. It works only if `WHERE` fixes the day with `loaned_on = ...` |

`ORDER BY` also needs the partition key in `WHERE`, because rows are sorted only within a partition.

Reading backwards is slower than reading forwards, so store the rows in the order you need most
often.

**You cannot change this later.** The primary key and the clustering order are fixed when the table
is created. To change them, you create a new table and copy the data. That is one more reason to
start from the queries.

## Lab

### 1. Start the cluster

```bash
make cluster
make status
```

Wait for three lines starting with `UN`.

### 2. Insert rows out of order

```bash
make cql
```

The keyspace keeps three copies this time, as you would on a real cluster:

```cql
CREATE KEYSPACE clustering_lab
  WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 3};

USE clustering_lab;

CREATE TABLE loans_by_member (
  member    text,
  loaned_on date,
  isbn      text,
  title     text,
  PRIMARY KEY (member, loaned_on, isbn)
);
```

Look at the dates: the rows are not inserted in order.

```cql
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-14', 'b-004', 'Notes on Lakes');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-01-20', 'b-001', 'The Clockwork Harbour');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-006', 'Bread and Weather');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2025-11-08', 'b-008', 'Maps of Nowhere');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-002', 'Notes on Rivers');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-02-11', 'b-005', 'Letters from a Lighthouse');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-04-06', 'b-011', 'Rain on Tuesday');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2025-12-19', 'b-003', 'Winter Signals');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-010', 'Small Engines');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', '2026-02-11', 'b-009', 'A History of Salt');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ben', '2026-02-27', 'b-007', 'The Patient Gardener');
INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ben', '2026-01-08', 'b-002', 'Notes on Rivers');
```

**Predict:** in which order do Ada's rows come back?

```cql
SELECT * FROM loans_by_member WHERE member = 'Ada';
```

<details><summary>Expected output</summary>

```text
 member | loaned_on  | isbn  | title
--------+------------+-------+--------------------------
    Ada | 2025-11-08 | b-008 |           Maps of Nowhere
    Ada | 2025-12-19 | b-003 |            Winter Signals
    Ada | 2026-01-20 | b-001 |     The Clockwork Harbour
    Ada | 2026-02-11 | b-005 | Letters from a Lighthouse
    Ada | 2026-02-11 | b-009 |         A History of Salt
    Ada | 2026-03-02 | b-002 |           Notes on Rivers
    Ada | 2026-03-02 | b-006 |         Bread and Weather
    Ada | 2026-03-02 | b-010 |             Small Engines
    Ada | 2026-03-14 | b-004 |            Notes on Lakes
    Ada | 2026-04-06 | b-011 |           Rain on Tuesday

(10 rows)
```

</details>

They are sorted by date, and books from the same day by `isbn`. The order in which you inserted
them does not matter. Cassandra put each row in its place in the
memtable when you wrote it.

### 3. Read a slice

Everything Ada borrowed since 1 March:

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada' AND loaned_on >= '2026-03-01';
```

Everything in February:

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada' AND loaned_on >= '2026-02-01' AND loaned_on < '2026-03-01';
```

One exact loan:

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada' AND loaned_on = '2026-03-02' AND isbn = 'b-006';
```

You should get five rows, two rows and one row.

### 4. Break the left-to-right rule

"When did Ada borrow `b-006`?" sounds like a simple question. **Predict:** does it work?

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada' AND isbn = 'b-006';
```

<details><summary>Answer</summary>

```cql
cqlsh:clustering_lab> SELECT * FROM loans_by_member
                  ... WHERE member = 'Ada' AND isbn = 'b-006';
InvalidRequest: Error from server: code=2200 [Invalid query] message="PRIMARY KEY column "isbn"
cannot be restricted as preceding column "loaned_on" is not restricted"
```

No. The message says that `isbn` cannot be restricted, because the column before it, `loaned_on`,
is not. The rows are sorted by date first, so `b-006` could be anywhere in the partition.

</details>

Now give both columns, but with a range on the first:

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada' AND loaned_on >= '2026-03-01' AND isbn = 'b-006';
```

<details><summary>Answer</summary>

```cql
cqlsh:clustering_lab> SELECT * FROM loans_by_member
                  ... WHERE member = 'Ada' AND loaned_on >= '2026-03-01' AND isbn = 'b-006';
InvalidRequest: Error from server: code=2200 [Invalid query] message="Clustering column "isbn"
cannot be restricted (preceding column "loaned_on" is restricted by a non-EQ relation)"
```

Refused too. This time the message says that the column before `isbn` is restricted by a "non-EQ
relation", which means a range instead of `=`. Within a single day the rows are sorted by `isbn`,
but across several days they are not.

</details>

If the application needs this question, it needs another table, for example with
`PRIMARY KEY (member, isbn, loaned_on)`.

### 5. Change the order when reading

Ada's three latest loans:

```cql
SELECT * FROM loans_by_member
WHERE member = 'Ada'
ORDER BY loaned_on DESC
LIMIT 3;
```

**Predict:** the first two rows are from 6 April and 14 March. Which of the three books from 2 March
comes third?

<details><summary>Answer</summary>

```cql
cqlsh:clustering_lab> SELECT * FROM loans_by_member
                  ... WHERE member = 'Ada'
                  ... ORDER BY loaned_on DESC
                  ... LIMIT 3;

 member | loaned_on  | isbn  | title
--------+------------+-------+-----------------
    Ada | 2026-04-06 | b-011 | Rain on Tuesday
    Ada | 2026-03-14 | b-004 |  Notes on Lakes
    Ada | 2026-03-02 | b-010 |   Small Engines

(3 rows)
```

`b-010`, Small Engines. Cassandra reads the whole partition backwards, so `isbn` is reversed
too.

</details>

Compare the two directions. The first query gives the same result as no `ORDER BY` at all:

```cql
SELECT * FROM loans_by_member WHERE member = 'Ada' ORDER BY loaned_on ASC;
SELECT * FROM loans_by_member WHERE member = 'Ada' ORDER BY loaned_on DESC;
```

**Predict:** can you have the newest day first, but `isbn` from low to high within each day?

```cql
SELECT * FROM loans_by_member WHERE member = 'Ada' ORDER BY loaned_on DESC, isbn ASC;
```

<details><summary>Answer</summary>

```cql
cqlsh:clustering_lab> SELECT * FROM loans_by_member WHERE member = 'Ada' ORDER BY loaned_on DESC ORDER BY isbn ASC;
SyntaxException: line 1:75 mismatched input 'ORDER' expecting EOF (...'Ada' ORDER BY loaned_on DESC [ORDER]...)
```

Not with this table. It is stored as `ASC, ASC`, so it can be read as `ASC, ASC` or backwards as
`DESC, DESC`, but not as a mix. Step 6 creates a table that stores exactly this order.

</details>

Now try to sort by a column that is not in the key:

```cql
SELECT * FROM loans_by_member WHERE member = 'Ada' ORDER BY title;
```

This is refused. Cassandra does not sort results. It can only read the stored order, forwards or
backwards.

### 6. Store the newest first

If most queries ask for the latest loans, store them that way:

```cql
CREATE TABLE loans_newest_first (
  member    text,
  loaned_on date,
  isbn      text,
  title     text,
  PRIMARY KEY (member, loaned_on, isbn)
) WITH CLUSTERING ORDER BY (loaned_on DESC, isbn ASC);

INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-14', 'b-004', 'Notes on Lakes');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-01-20', 'b-001', 'The Clockwork Harbour');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-006', 'Bread and Weather');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2025-11-08', 'b-008', 'Maps of Nowhere');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-002', 'Notes on Rivers');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-02-11', 'b-005', 'Letters from a Lighthouse');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-04-06', 'b-011', 'Rain on Tuesday');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2025-12-19', 'b-003', 'Winter Signals');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-03-02', 'b-010', 'Small Engines');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ada', '2026-02-11', 'b-009', 'A History of Salt');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ben', '2026-02-27', 'b-007', 'The Patient Gardener');
INSERT INTO loans_newest_first (member, loaned_on, isbn, title) VALUES ('Ben', '2026-01-08', 'b-002', 'Notes on Rivers');

SELECT * FROM loans_newest_first WHERE member = 'Ada';
```

<details><summary>Expected output</summary>

```text
 member | loaned_on  | isbn  | title
--------+------------+-------+--------------------------
    Ada | 2026-04-06 | b-011 |           Rain on Tuesday
    Ada | 2026-03-14 | b-004 |            Notes on Lakes
    Ada | 2026-03-02 | b-002 |           Notes on Rivers
    Ada | 2026-03-02 | b-006 |         Bread and Weather
    Ada | 2026-03-02 | b-010 |             Small Engines
    Ada | 2026-02-11 | b-005 | Letters from a Lighthouse
    Ada | 2026-02-11 | b-009 |         A History of Salt
    Ada | 2026-01-20 | b-001 |     The Clockwork Harbour
    Ada | 2025-12-19 | b-003 |            Winter Signals
    Ada | 2025-11-08 | b-008 |           Maps of Nowhere

(10 rows)
```

</details>

The newest loan comes first without `ORDER BY`. The three books from 2 March are still in `isbn`
order, because only `loaned_on` is `DESC`.

This makes a useful query very simple. What is the latest loan of *every* member?

```cql
SELECT * FROM loans_newest_first PER PARTITION LIMIT 1;
```

`PER PARTITION LIMIT 1` returns only the first row of each partition, and the first row is the
newest one.

<details><summary>Expected output</summary>

```text
 member | loaned_on  | isbn  | title
--------+------------+-------+---------------------
    Ada | 2026-04-06 | b-011 |      Rain on Tuesday
    Ben | 2026-02-27 | b-007 | The Patient Gardener

(2 rows)
```

</details>

> There is no `WHERE` here, so Cassandra reads from every partition. That is fine with two members,
> but not something to run often with millions.

Can you change the order of the first table instead of creating a second one?

```cql
ALTER TABLE loans_by_member WITH CLUSTERING ORDER BY (loaned_on DESC);
```

No. The order is part of how the data is stored, so it is fixed when the table is created.

### 7. See the order on disk

Unit 1 explained that rows go from the memtable to an SSTable file. Now you can look inside one.
Leave `cqlsh` with `EXIT`, and write the memtable to disk:

```bash
docker exec cassandra-1 nodetool flush clustering_lab loans_newest_first
```

Look at the files. Each table has its own directory:

```bash
docker exec cassandra-1 sh -c 'ls /var/lib/cassandra/data/clustering_lab/*'
```

```text
/var/lib/cassandra/data/clustering_lab/loans_by_member-14a3df00023611f2817d236d7b571585:

/var/lib/cassandra/data/clustering_lab/loans_newest_first-7f4e03b0023811f2817d236d7b571585:
nb-1-big-CompressionInfo.db
nb-1-big-Data.db
nb-1-big-Digest.crc32
nb-1-big-Filter.db
nb-1-big-Index.db
nb-1-big-Statistics.db
nb-1-big-Summary.db
nb-1-big-TOC.txt
```

**Predict:** why is `loans_by_member` empty, although you can still query its rows?

<details><summary>Answer</summary>

You flushed only `loans_newest_first`. The rows of `loans_by_member` are still in the memtable, and
queries read them from there. They are also in the commit log, so they would survive a crash.

Flush that table too, and its files appear:

```bash
docker exec cassandra-1 nodetool flush clustering_lab loans_by_member
```

</details>

One SSTable is not one file but a set of files with the same prefix. The rows are in `Data.db`. The
others help to find rows quickly and to check that the data is not damaged:

| File | Contents |
|---|---|
| `Data.db` | The rows |
| `Index.db`, `Summary.db` | Where each partition starts in `Data.db` |
| `Filter.db` | A quick test for "this partition is certainly not in here" |
| `Statistics.db` | Information about the SSTable, such as the range of timestamps |
| `CompressionInfo.db` | Where the compressed blocks of `Data.db` start |
| `Digest.crc32` | A checksum of `Data.db` |
| `TOC.txt` | A list of these files |

In `nb-1-big`, `nb` is the version of the file format, `1` is the number of the SSTable, and `big` is
the format.

`sstabledump` is a tool that comes with Cassandra. It prints the contents of an SSTable as JSON:

```bash
docker exec cassandra-1 sh -c '/opt/cassandra/tools/bin/sstabledump /var/lib/cassandra/data/clustering_lab/loans_newest_first-*/*-Data.db'
```

<details><summary>JSON</summary>

```json
[
  {
    "table kind" : "REGULAR",
    "partition" : {
      "key" : [ "Ada" ],
      "position" : 17
    },
    "rows" : [
      {
        "type" : "row",
        "position" : 17,
        "clustering" : [ "2026-04-06", "b-011" ],
        "liveness_info" : { "tstamp" : "2026-12-27T21:00:35.614508Z" },
        "cells" : [
          { "name" : "title", "value" : "Rain on Tuesday" }
        ]
      },
      {
        "type" : "row",
        "position" : 52,
        "clustering" : [ "2026-03-14", "b-004" ],
        "liveness_info" : { "tstamp" : "2026-12-27T21:00:35.593825Z" },
        "cells" : [
          { "name" : "title", "value" : "Notes on Lakes" }
        ]
      },

      ...

    ]
  },
  {
    "table kind" : "REGULAR",
    "partition" : {
      "key" : [ "Ben" ],
      "position" : 395
    },
    "rows" : [
      {
        "type" : "row",
        "position" : 395,
        "clustering" : [ "2026-02-27", "b-007" ],
        "liveness_info" : { "tstamp" : "2026-12-27T21:00:35.694858Z" },
        "cells" : [
          { "name" : "title", "value" : "The Patient Gardener" }
        ]
      },
      {
        "type" : "row",
        "position" : 435,
        "clustering" : [ "2026-01-08", "b-002" ],
        "liveness_info" : { "tstamp" : "2026-12-27T21:00:36.393818Z" },
        "cells" : [
          { "name" : "title", "value" : "Notes on Rivers" }
        ]
      }
    ]
  }
]
```

</details>

Look for these parts:

- `"partition"` with `"key" : [ "Ada" ]`: the partition key is stored once for the whole partition,
  not once per row.
- `"clustering"` in each row: the values of `loaned_on` and `isbn`.
- The order of the rows: newest first, exactly as in your query.
- `"tstamp"` in each row: when the row was written. Compare the first two rows. *Notes on Lakes* was
  written first (`35.593`), but *Rain on Tuesday* (`35.614`) comes before it in the file. Rows are
  stored by their clustering columns, not in the order you insert them.

This is why reading a slice is fast. The rows you want are next to each other in the file.

### 8. Clean up

```bash
docker exec cassandra-1 cqlsh -e "DROP KEYSPACE clustering_lab"
```

Then keep the cluster running, or stop it with `make down`.

## Questions

**1. A table has `PRIMARY KEY (sensor_id, day, hour)`. Can you read one hour of the day, such as
08:00, for *all* days of a sensor? And for the days since 1 March?**

<details><summary>Answer</summary>

No, Cassandra refuses both. The first needs `hour` without `day`, which skips a column. The second has
a range on `day`, and nothing is allowed after a range. In both cases the rows for 08:00 are not next
to each other, because there is one in each day.

With `PRIMARY KEY (sensor_id, hour, day)`, both work: all rows for 08:00 are together, sorted by day.

</details>

**2. The library uses `PRIMARY KEY (member, loaned_on)`. What goes wrong?**

<details><summary>Answer</summary>

If a member borrows two books on the same day, both rows have the same primary key. Only the last one
is left, and there is no error. `isbn` has to be in the key too.

</details>

**3. Ada returns *Notes on Lakes* in the morning and borrows it again the same afternoon. What
happens in our table?**

<details><summary>Answer</summary>

The member, the date and the ISBN are all the same, so there is still only one row. The table no longer
shows that she borrowed the book twice. Whether that matters depends on the library. If it does, use a `timestamp` instead of a `date`, or add a
loan number to the key. A key that looks unique may not be, so think about what can really happen.

</details>

**4. You store chat messages and almost always show the latest 50. Which clustering order do you
choose, and why?**

<details><summary>Answer</summary>

By time, `DESC`. The latest 50 messages are then the first 50 rows of the partition, and Cassandra
stops after reading them. With `ASC` it would have to read the partition backwards, which is slower.

Add a message ID after the time, or two messages sent at the same moment would become one. And
remember Unit 2: a busy chat grows forever, so the partition key also needs a period, such as the
month.

</details>

**5. Why does Cassandra refuse `ORDER BY title`, when any SQL database can do it?**

<details><summary>Answer</summary>

Without a suitable index, a SQL database collects the rows and sorts them for you. With many rows, that
is slow and needs a lot of memory. Cassandra avoids work like that and only returns rows in the order they are stored. If you need another order, store the data
in that order in another table, or sort a small result in the application.

</details>

**6. A table is stored with `CLUSTERING ORDER BY (loaned_on DESC, isbn ASC)`. Which of these work:
`ORDER BY loaned_on DESC, isbn ASC`, `ORDER BY loaned_on ASC, isbn DESC` and
`ORDER BY loaned_on ASC, isbn ASC`?**

<details><summary>Answer</summary>

The first two. The first is the stored order, read forwards. The second is the exact opposite, read
backwards. The third turns only one of the columns around, so it is neither, and Cassandra refuses it.

</details>

**7. You flush a table, and then insert a loan with a date in the middle of the existing ones. Does
Cassandra insert it into the middle of the file?**

<details><summary>Answer</summary>

No. SSTables never change. The new row goes into the memtable, and with the next flush into a second
SSTable. When you read, Cassandra merges both, so the row still appears in the right place.

</details>

## Further reading

- [Primary key and clustering columns](https://cassandra.apache.org/doc/5.0/cassandra/developing/cql/ddl.html)
- [SELECT, WHERE and ORDER BY](https://cassandra.apache.org/doc/5.0/cassandra/developing/cql/dml.html)
- Video: [Clustering Columns, from the DataStax Academy course DS201](https://www.youtube.com/watch?v=OCakxrzwuU4). Made for an older version of
  Cassandra, but the ideas still apply
