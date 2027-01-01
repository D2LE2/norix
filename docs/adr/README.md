# Architecture decisions

Each one is in one language, the one of who wrote it. **Proposed** means that the owner has not confirmed it yet: the code can follow it, and it can still change.

| ADR | Decision | State |
|---|---|---|
| [ADR-001](./ADR-001-stack.md) | The stack: Go, Rust, PostgreSQL, React | Accepted |
| [ADR-002](./ADR-002-postgres-only-v1.md) | Only PostgreSQL | Accepted |
| [ADR-003](./ADR-003-build-secrets.md) | Encryption of the secrets | Accepted |
| [ADR-004](./ADR-004-agent-auth.md) | How a node proves who it is | Accepted |
| [ADR-005](./ADR-005-rust-cli.md) | The CLI in Rust | Accepted |
| [ADR-006](./ADR-006-node-web-shell.md) | Web terminal through the agent | Accepted |
| [ADR-007](./ADR-007-scoped-variable-stores.md) | Shared and private variables | Accepted |
| [ADR-008](./ADR-008-idle-apps.md) | Apps that stop without visits, and wake up with the next one | Proposed |
| [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) | Sandboxes: what they are, and in which version | Proposed |
| [ADR-010](./ADR-010-sandbox-isolation-tiers.md) | Isolation of the sandboxes, without lowering it in silence | Proposed |
| [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md) | Channel, proxy, guest, snapshots and network of the sandboxes | Proposed |
| [ADR-012](./ADR-012-git-providers.md) | Accounts of GitHub, GitLab and Gitea | Accepted |
| [ADR-013](./ADR-013-postgres-replica.md) | A live replica of PostgreSQL on another node | Proposed |
