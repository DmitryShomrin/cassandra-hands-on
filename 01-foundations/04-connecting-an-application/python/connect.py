"""Connect to the cluster and list the nodes the driver found."""

from cassandra.cluster import Cluster

# Two contact points. The driver finds the rest of the cluster by itself.
cluster = Cluster(["cassandra-1", "cassandra-2"])
session = cluster.connect()

row = session.execute("SELECT cluster_name, release_version FROM system.local").one()
print(f"Connected to {row.cluster_name}, Cassandra {row.release_version}")

print("Nodes the driver knows:")
for host in sorted(cluster.metadata.all_hosts(), key=lambda h: h.address):
    print(f"  {host.address}  {host.datacenter}  {host.rack}")

cluster.shutdown()
