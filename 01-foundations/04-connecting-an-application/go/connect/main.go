// Connect to the cluster and list the nodes the driver found.
package main

import (
	"fmt"
	"log"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

func main() {
	// Two contact points. The driver finds the rest of the cluster by itself.
	cluster := gocql.NewCluster("cassandra-1", "cassandra-2")
	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	var name, version string
	err = session.Query("SELECT cluster_name, release_version FROM system.local").Scan(&name, &version)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Connected to %s, Cassandra %s\n", name, version)

	fmt.Println("Nodes the driver knows:")
	for _, host := range session.GetHosts() {
		fmt.Printf("  %s  %s  %s\n", host.ConnectAddress(), host.DataCenter(), host.Rack())
	}
}
