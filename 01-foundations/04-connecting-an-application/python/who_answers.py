"""Show which node receives each query, with and without token awareness."""

from cassandra.cluster import EXEC_PROFILE_DEFAULT, Cluster, ExecutionProfile
from cassandra.policies import DCAwareRoundRobinPolicy, RoundRobinPolicy, TokenAwarePolicy

MEMBERS = ["Ada", "Ben", "Cleo", "Dan", "Eva"]


def show(title, policy):
    profile = ExecutionProfile(load_balancing_policy=policy)
    cluster = Cluster(
        ["cassandra-1", "cassandra-2"],
        execution_profiles={EXEC_PROFILE_DEFAULT: profile},
    )
    session = cluster.connect("drivers_lab")
    select = session.prepare("SELECT title FROM loans_by_member WHERE member = ?")

    print(title)
    for member in MEMBERS:
        nodes = []
        for _ in range(4):
            result = session.execute(select, (member,))
            nodes.append(result.response_future.coordinator_host.address)
        print(f"  {member:<5} {'  '.join(nodes)}")
    cluster.shutdown()


show("Round robin:", RoundRobinPolicy())
show("Token aware:", TokenAwarePolicy(DCAwareRoundRobinPolicy(local_dc="dc1")))
