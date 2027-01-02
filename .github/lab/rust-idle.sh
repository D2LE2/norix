set -e
sudo ss -Hltnp | grep -E ':(80|443) ' && echo "@@ the machine has its own" || { sudo setsid python3 -c 'import socket,time; s=socket.create_server(("127.0.0.2",443)); time.sleep(9999)' >/dev/null 2>&1 & sleep 1; }
sudo ss -Hltnp | grep ':443 '
(cd control-plane && CGO_ENABLED=0 go build -o ../bin-cp ./cmd/server); (cd agent && cargo build -q); (cd cli && cargo build -q)
export NORIX_CP_BIN=$PWD/bin-cp NORIX_AGENT_BIN=$PWD/agent/target/debug/norix-agent NORIX_CLI_BIN=$PWD/cli/target/debug/norix
time ./test/smoke/idle-apps.sh
