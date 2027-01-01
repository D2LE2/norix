set -e
grep -m1 'model name' /proc/cpuinfo; nproc; free -m | head -2
cd control-plane; go run ./internal/loadtest -duration 1h -check
