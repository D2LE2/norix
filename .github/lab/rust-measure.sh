set -e
(cd cli && cargo build -q --release); (cd agent && cargo build -q --release)
export NORIX_CLI_BIN=$PWD/cli/target/release/norix NORIX_AGENT_BIN=$PWD/agent/target/release/norix-agent
MEASURE=20 ./test/smoke/idle-apps.sh
