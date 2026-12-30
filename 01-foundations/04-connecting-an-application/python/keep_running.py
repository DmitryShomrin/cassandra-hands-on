"""Read the same partition every second, so you can stop nodes and watch."""

import time

from cassandra.cluster import Cluster

cluster = Cluster(["cassandra-1", "cassandra-2"])
session = cluster.connect("drivers_lab")
select = session.prepare("SELECT title FROM loans_by_member WHERE member = ?")

print("Reading once a second. Stop with Ctrl+C.")
try:
    while True:
        now = time.strftime("%H:%M:%S")
        try:
            result = session.execute(select, ("Ada",))
            node = result.response_future.coordinator_host.address
            print(f"{now}  ok     {len(result.all())} rows from {node}")
        except Exception as error:  # A real application would handle specific errors.
            print(f"{now}  ERROR  {error}")
        time.sleep(1)
except KeyboardInterrupt:
    pass
finally:
    cluster.shutdown()
