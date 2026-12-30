// Show which node receives each query, with and without token awareness.
package main

import (
	"fmt"
	"log"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

var members = []string{"Ada", "Ben", "Cleo", "Dan", "Eva"}

func show(title string, policy gocql.HostSelectionPolicy) {
	cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
	cluster.Keyspace = "drivers_lab"
	cluster.PoolConfig.HostSelectionPolicy = policy
	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	fmt.Println(title)
	for _, member := range members {
		fmt.Printf("  %-5s", member)
		for i := 0; i < 4; i++ {
			iter := session.Query("SELECT title FROM loans_by_member WHERE member = ?", member).
				Consistency(gocql.LocalOne).
				Iter()
			host := iter.Host()
			if err := iter.Close(); err != nil {
				log.Fatal(err)
			}
			fmt.Printf(" %s ", host.ConnectAddress())
		}
		fmt.Println()
	}
}

func main() {
	show("Round robin:", gocql.RoundRobinHostPolicy())
	show("Token aware:", gocql.TokenAwareHostPolicy(
		gocql.DCAwareRoundRobinPolicy("dc1"), gocql.ShuffleReplicas(),
	))
}
