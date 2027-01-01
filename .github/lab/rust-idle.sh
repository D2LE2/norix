set -e
(cd cli && cargo build -q)
export NORIX_CLI_BIN=$PWD/cli/target/debug/norix
./test/smoke/idle-apps.sh
