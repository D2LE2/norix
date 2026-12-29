#!/usr/bin/env python3
"""How fast the sandboxes are, and what they cost to the panel and the agent (#399). It uses the Python SDK.

    NORIX_API=… NORIX_TOKEN=… PYTHONPATH=sdk/python/src python3 test/load/sandboxes.py <project-id> [sandboxes]

With the panel and the agent on this computer, it also measures their memory: give their process ids in PANEL_PID
and AGENT_PID.
"""
import os
import statistics
import sys
import time
from concurrent.futures import ThreadPoolExecutor

from norix import NorixClient, Output

client, project = NorixClient(), sys.argv[1]
count = int(sys.argv[2]) if len(sys.argv) > 2 else 20


def memory() -> str:
    parts = []
    for name in ("PANEL_PID", "AGENT_PID"):
        if pid := os.environ.get(name):
            with open(f"/proc/{pid}/smaps_rollup") as file:
                kib = next(int(line.split()[1]) for line in file if line.startswith("Pss:"))
            parts.append(f"{name[:-4].lower()} {kib / 1024:.1f} MiB")
    return ", ".join(parts)


def times(label: str, values: list) -> None:
    values = sorted(value * 1000 for value in values)
    print(f"{label}: p50 {statistics.median(values):.0f} ms, p95 {values[int(len(values) * 0.95) - 1]:.0f} ms ({len(values)} times)")


def timed(function, *args) -> tuple:
    started = time.monotonic()
    result = function(*args)
    return time.monotonic() - started, result


def run(box) -> None:
    # Not ExecSandbox, which has a limit of requests in a minute for each token.
    assert box.run(["true"]).exit_code == 0


print("before:", memory())
created = [timed(lambda: client.sandbox(project, memory_mb=64)) for _ in range(count)]
boxes = [box for _, box in created]
try:
    print("isolation:", boxes[0].tier)
    times("create, one after another", [seconds for seconds, _ in created])
    print(f"with {count} sandboxes that do nothing:", memory())
    times("a command, one after another", [timed(run, boxes[i % count])[0] for i in range(100)])
    with ThreadPoolExecutor(count) as pool:
        started = time.monotonic()
        every = list(pool.map(lambda i: timed(run, boxes[i % count])[0], range(count * 20)))
        times(f"a command, {count} at the same time", every)
        print(f"  {len(every) / (time.monotonic() - started):.0f} commands in a second")

    data, box = os.urandom(200 << 20), boxes[0]
    seconds, _ = timed(box.write, "/root/big", data)
    print(f"write 200 MiB: {200 / seconds:.0f} MiB/s")
    seconds, back = timed(box.read, "/root/big")
    assert back == data
    print(f"read 200 MiB: {200 / seconds:.0f} MiB/s")

    # Each one keeps a command that writes a line in a second.
    streams = [box.stream("while :; do echo x; sleep 1; done") for box in boxes for _ in range(5)]
    for stream in streams:
        assert isinstance(next(stream), Output)
    print(f"with {len(streams)} commands open:", memory())
    for stream in streams:
        stream.close()
finally:
    with ThreadPoolExecutor(8) as pool:
        list(pool.map(lambda box: box.destroy(), boxes))
time.sleep(5)
print("after:", memory())
