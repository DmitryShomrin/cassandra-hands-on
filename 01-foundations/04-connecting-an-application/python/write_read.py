"""Write some loans with a prepared statement, then read a slice back."""

from datetime import date

from cassandra.cluster import Cluster

LOANS = [
    ("Ada", date(2026, 1, 20), "b-001", "The Clockwork Harbour"),
    ("Ada", date(2026, 3, 2), "b-002", "Notes on Rivers"),
    ("Ada", date(2026, 3, 14), "b-004", "Notes on Lakes"),
    ("Ben", date(2026, 2, 27), "b-007", "The Patient Gardener"),
    ("Cleo", date(2026, 2, 3), "b-005", "Letters from a Lighthouse"),
    ("Dan", date(2026, 1, 9), "b-006", "Bread and Weather"),
    ("Eva", date(2026, 3, 30), "b-010", "Small Engines"),
]

cluster = Cluster(["cassandra-1", "cassandra-2"])
session = cluster.connect("drivers_lab")

# Prepare once, run many times. The values are sent separately from the CQL text.
insert = session.prepare(
    "INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)"
)
for loan in LOANS:
    session.execute(insert, loan)
print(f"Wrote {len(LOANS)} loans")

select = session.prepare(
    "SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?"
)
print("Ada's loans since 1 March:")
for row in session.execute(select, ("Ada", date(2026, 3, 1))):
    print(f"  {row.loaned_on}  {row.isbn}  {row.title}")

cluster.shutdown()
