// Write some loans, then read a slice back.
package main

import (
	"fmt"
	"log"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

type loan struct {
	member   string
	loanedOn time.Time
	isbn     string
	title    string
}

func day(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

var loans = []loan{
	{"Ada", day(2026, 1, 20), "b-001", "The Clockwork Harbour"},
	{"Ada", day(2026, 3, 2), "b-002", "Notes on Rivers"},
	{"Ada", day(2026, 3, 14), "b-004", "Notes on Lakes"},
	{"Ben", day(2026, 2, 27), "b-007", "The Patient Gardener"},
	{"Cleo", day(2026, 2, 3), "b-005", "Letters from a Lighthouse"},
	{"Dan", day(2026, 1, 9), "b-006", "Bread and Weather"},
	{"Eva", day(2026, 3, 30), "b-010", "Small Engines"},
}

func main() {
	cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
	cluster.Keyspace = "drivers_lab"
	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	// gocql prepares this the first time it runs, and reuses it for the other loans.
	for _, l := range loans {
		err := session.Query(
			"INSERT INTO loans_by_member (member, loaned_on, isbn, title) VALUES (?, ?, ?, ?)",
			l.member, l.loanedOn, l.isbn, l.title,
		).Exec()
		if err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("Wrote %d loans\n", len(loans))

	iter := session.Query(
		"SELECT loaned_on, isbn, title FROM loans_by_member WHERE member = ? AND loaned_on >= ?",
		"Ada", day(2026, 3, 1),
	).Iter()

	fmt.Println("Ada's loans since 1 March:")
	var loanedOn time.Time
	var isbn, title string
	for iter.Scan(&loanedOn, &isbn, &title) {
		fmt.Printf("  %s  %s  %s\n", loanedOn.Format("2006-01-02"), isbn, title)
	}
	// Scan returns false at the end and also on an error. Close tells you which it was.
	if err := iter.Close(); err != nil {
		log.Fatal(err)
	}
}
