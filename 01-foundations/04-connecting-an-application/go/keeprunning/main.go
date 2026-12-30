// Read the same partition every second, so you can stop nodes and watch.
package main

import (
	"fmt"
	"log"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

func main() {
	cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
	cluster.Keyspace = "drivers_lab"
	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	fmt.Println("Reading once a second. Stop with Ctrl+C.")
	for {
		now := time.Now().Format("15:04:05")
		iter := session.Query("SELECT title FROM loans_by_member WHERE member = ?", "Ada").Iter()

		rows := 0
		var title string
		for iter.Scan(&title) {
			rows++
		}
		host := iter.Host()
		if err := iter.Close(); err != nil {
			fmt.Printf("%s  ERROR  %v\n", now, err)
		} else {
			fmt.Printf("%s  ok     %d rows from %s\n", now, rows, host.ConnectAddress())
		}
		time.Sleep(time.Second)
	}
}
