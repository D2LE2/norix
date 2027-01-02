# ADR-013: A live replica of a PostgreSQL database on another node

## Status

**Accepted** (2027-01-02, by the owner; proposed 2026-12-31) · Issue [#738](https://github.com/D2LE2/norix/issues/738) · Related [ADR-004](./ADR-004-agent-auth.md)

## Context

The data of a database is on one node. If that node is lost, only the last backup is left. We want a second copy that is always up to date, and a way to use it when somebody needs it. Two mistakes would be worse than not having it: two main databases that both accept data, and lost data that nobody mentions.

## Decision

**One replica, asynchronous, only for PostgreSQL.** The main database never waits for the replica, so a slow or dead replica does not stop the apps. The price is that the last seconds can be lost if the node of the main one dies.

**A person decides.** With two nodes, nobody can tell a server that is off from one that only lost its network. If Norix changed by itself in the second case, there would be two main databases.

- If the main one answers, Norix stops it first, waits until PostgreSQL has sent everything, and checks that the replica has it. Only then does the replica take its place. Nothing is lost. If something is missing, the main one starts again.
- If its node does not answer, Norix says until which moment the replica has all the data, and asks the person to say that the server is off or lost. The answer is in the audit log.

**The old main one never starts by itself.** While a database has a replica, Docker does not restart its container: the agent starts it, and only when the panel says that it is still the main one. When a lost node returns, its order is to stop. Orders have a number that only grows, so an old one that arrives late does nothing. The data of the old one stays in its volume, and the page says which.

**The two nodes talk through the private network** (WireGuard), and inside it with TLS. The agent of the main one listens only on its private address, and closes any connection that does not start with TLS, for every user. The replica accepts only the certificate that the panel made for it. Its user can only copy. The password and the key are encrypted in the panel.

**A replica that is off costs at most 2 GB of disk** in the main one (`max_slot_wal_keep_size`). After that it cannot continue, and has to be made again.

**The address does not change.** The new main one has the same name, user and password in the network of the environment. The apps that have its address in their variables are deployed on its node.

## Consequences

- If the panel is off when the node of the main one restarts, that database waits for the panel. Only for databases with a replica.
- If a person says that a server is lost and it is only without network, the apps that are still there write in the old one until it hears from the panel. That data stays in its volume, but not in the new one.
- What a replica repeats is everything: also a table deleted by mistake. It is not a backup.
- Both nodes need the private network. A node with a firewall has to let `wg-norix` in.
- Compose apps, and apps with volumes, do not move alone.

## Not chosen

- **Change by itself.** It needs a third vote and a way to cut the old node. The owner left it as an idea for after 1.0.0: an option, with three servers.
- **Stop the main one when it sees neither the panel nor the replica.** It would guarantee one main database also with a cut network. But with two servers, one of them with the panel, losing the server of the replica would also stop the database.
- **Wait for the replica at each write.** Nothing would be lost, but the replica could stop the apps.
- **`pg_rewind` for the old one.** A new copy is slower but has no special cases.
