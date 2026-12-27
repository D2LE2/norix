# Mesh connectivity (#48)

```bash
./test/mesh/connectivity.sh
```

Validates the workload-to-workload overlay contract (FQDN → overlay IP → peer `AllowedIPs`) and that WireGuard apply defaults on with a dry-run opt-out. The real connection between agents is in `test/multinode/smoke.sh`, which CI runs.
