"""Delete one loan in an unsafe and in a safe way, with a manipulated name."""

from datetime import date

from cassandra.cluster import Cluster

LOANS = [
    (date(2026, 1, 20), "b-001", "The Clockwork Harbour"),
    (date(2026, 3, 2), "b-002", "Notes on Rivers"),
    (date(2026, 3, 14), "b-004", "Notes on Lakes"),
]
DAY = date(2026, 3, 14)

cluster = Cluster(["cassandra-1", "cassandra-2"])
session = cluster.connect("drivers_lab")

insert = session.prepare(
    "INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', ?, ?, ?)"
)
select = session.prepare("SELECT isbn FROM loans_by_member WHERE member = 'Ada'")
delete = session.prepare("DELETE FROM loans_by_member WHERE member = ? AND loaned_on = ?")


def restore_loans():
    for loan in LOANS:
        session.execute(insert, loan)


def delete_unsafe(member):
    # Never do this. The name becomes part of the query.
    session.execute(f"""
        DELETE FROM loans_by_member
        WHERE member = '{member}' AND loaned_on = '{DAY}'
    """)


def delete_safe(member):
    session.execute(delete, (member, DAY))


def show(title, delete_loans, member):
    restore_loans()
    delete_loans(member)
    left = len(session.execute(select).all())
    print(f"{title:<8} member = {member:<8} Ada has {left} of {len(LOANS)} loans left")


show("Unsafe:", delete_unsafe, "Ada")
show("Unsafe:", delete_unsafe, "Ada' --")
show("Safe:", delete_safe, "Ada' --")

restore_loans()
cluster.shutdown()
