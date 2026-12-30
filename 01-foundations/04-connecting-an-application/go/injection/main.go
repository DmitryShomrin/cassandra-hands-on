// Delete one loan in an unsafe and in a safe way, with a manipulated name.
package main

import (
	"fmt"
	"log"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

type loan struct {
	loanedOn time.Time
	isbn     string
	title    string
}

var loans = []loan{
	{time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC), "b-001", "The Clockwork Harbour"},
	{time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), "b-002", "Notes on Rivers"},
	{time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC), "b-004", "Notes on Lakes"},
}

var day = time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)

func restoreLoans(session *gocql.Session) {
	for _, l := range loans {
		err := session.Query(
			"INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES ('Ada', ?, ?, ?)",
			l.loanedOn, l.isbn, l.title,
		).Exec()
		if err != nil {
			log.Fatal(err)
		}
	}
}

func deleteUnsafe(session *gocql.Session, member string) error {
	// Never do this. The name becomes part of the query.
	return session.Query(fmt.Sprintf(`
		DELETE FROM loans_by_member
		WHERE member = '%s' AND loaned_on = '%s'
	`, member, day.Format("2006-01-02"))).Exec()
}

func deleteSafe(session *gocql.Session, member string) error {
	return session.Query(
		"DELETE FROM loans_by_member WHERE member = ? AND loaned_on = ?", member, day,
	).Exec()
}

func show(session *gocql.Session, title string, deleteLoans func(*gocql.Session, string) error, member string) {
	restoreLoans(session)
	if err := deleteLoans(session, member); err != nil {
		log.Fatal(err)
	}

	left := 0
	var isbn string
	iter := session.Query("SELECT isbn FROM loans_by_member WHERE member = 'Ada'").Iter()
	for iter.Scan(&isbn) {
		left++
	}
	if err := iter.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%-8s member = %-8s Ada has %d of %d loans left\n", title, member, left, len(loans))
}

func main() {
	cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
	cluster.Keyspace = "drivers_lab"
	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	show(session, "Unsafe:", deleteUnsafe, "Ada")
	show(session, "Unsafe:", deleteUnsafe, "Ada' --")
	show(session, "Safe:", deleteSafe, "Ada' --")

	restoreLoans(session)
}
