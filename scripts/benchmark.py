#!/usr/bin/env python3
"""Measures a real Norix on this machine: size, memory, CPU, deploy time, API latency, and the
requests that an app loses while Norix itself is killed and started again.

  scripts/benchmark.py                            # builds release binaries, prints Markdown
  scripts/benchmark.py --json out.json --check    # also fails if the app lost a request

Uses a disposable PostgreSQL and its own ports, and removes only what it created. The agent and the
control plane keep their default intervals. Needs Docker. It takes about a minute and a half.

Env: NORIX_CP_BIN, NORIX_AGENT_BIN (release builds, made when unset)
"""
import argparse
import datetime
import hashlib
import hmac
import http.client
import json
import os
import pathlib
import platform
import secrets
import shutil
import signal
import statistics
import subprocess
import tempfile
import threading
import time

ROOT = pathlib.Path(__file__).resolve().parent.parent
MIB = 1024 * 1024
PG_PORT, CP_PORT = 55434, 18319
# The goal of the project: control plane, agent and PostgreSQL fit in a small VPS.
MEMORY_GOAL_MIB = 500
PG = f"norix-bench-{os.getpid()}"


def run(*command, **kwargs):
    return subprocess.run(command, check=True, capture_output=True, text=True, **kwargs).stdout.strip()


def wait_for(what, check, timeout=90, every=0.1):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            value = check()
            if value:
                return value
        except (OSError, http.client.HTTPException, subprocess.CalledProcessError):
            pass
        time.sleep(every)
    raise SystemExit(f"error: timed out waiting for {what}")


def percentile(values, wanted):
    values = sorted(values)
    return values[min(len(values) - 1, int(len(values) * wanted / 100))]


def http_ok(port, path="/", timeout=2.0):
    """One request on a new connection."""
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=timeout)
    try:
        connection.request("GET", path)
        response = connection.getresponse()
        response.read()
        return response.status == 200
    except (OSError, http.client.HTTPException):
        return False
    finally:
        connection.close()


class Norix:
    def __init__(self, cp_bin, agent_bin, work):
        self.bins = {"control-plane": cp_bin, "agent": agent_bin}
        self.work = work
        self.key = secrets.token_hex(32)
        self.token = self.join = None
        self.process = {}
        self.projects, self.workloads = [], []
        self.wrong_port = set()

    def sql(self, query):
        return run("docker", "exec", PG, "psql", "-h", "127.0.0.1", "-U", "norix", "-d", "norix", "-Atqc", query)

    def rpc(self, method, body, connection=None):
        own = connection is None
        connection = connection or http.client.HTTPConnection("127.0.0.1", CP_PORT, timeout=60)
        headers = {"Content-Type": "application/json", "Connect-Protocol-Version": "1"}
        if self.token:
            headers["Authorization"] = f"Bearer {self.token}"
        connection.request("POST", f"/api/v1.{method}", json.dumps(body), headers)
        response = connection.getresponse()
        data = response.read()
        if own:
            connection.close()
        if response.status != 200:
            raise SystemExit(f"error: {method}: HTTP {response.status} {data[:300]!r}")
        return json.loads(data)

    def start(self, name):
        env = {
            "PATH": os.environ["PATH"],
            "HOME": os.environ.get("HOME", "/"),
        }
        if name == "control-plane":
            env |= {
                "DATABASE_URL": f"postgres://norix_app:bench@127.0.0.1:{PG_PORT}/norix?sslmode=disable",
                "MIGRATION_DATABASE_URL": f"postgres://norix:bench@127.0.0.1:{PG_PORT}/norix?sslmode=disable",
                "HTTP_ADDR": f"127.0.0.1:{CP_PORT}",
                "NORIX_BUILD_SECRETS_KEY": self.key,
                "NORIX_BACKUP_DIR": str(self.work / "backups"),
                # Leave the network and the proxy of this machine alone.
                "NORIX_REGISTRY": "none",
                "NORIX_APPLY_WIREGUARD": "0",
                "NORIX_CADDY_ADMIN_URL": "http://127.0.0.1:1",
                "NORIX_SANDBOX_WARM_POOL_SIZE": "0",
            }
        else:
            env |= {
                "NORIX_CONTROL_PLANE_URL": f"http://127.0.0.1:{CP_PORT}",
                "NORIX_JOIN_TOKEN": self.join,
                "NORIX_NODE_NAME": "bench",
                "NORIX_AGENT_WORKDIR": str(self.work / "agent"),
            }
        # From an empty directory: the control plane reads the .env of the current one.
        with open(self.work / f"{name}.log", "ab") as log:
            self.process[name] = subprocess.Popen(
                [self.bins[name]], env=env, cwd=self.work, stdout=log, stderr=log)

    def kill(self, name):
        """SIGKILL: a crash, not a clean stop."""
        process = self.process.pop(name, None)
        if process:
            process.send_signal(signal.SIGKILL)
            process.wait()

    def boot(self):
        return self.sql("select inventory_boot_id from nodes where status='online' and docker_socket")

    def up(self):
        run("docker", "run", "-d", "--name", PG, "-e", "POSTGRES_DB=norix", "-e", "POSTGRES_USER=norix",
            "-e", "POSTGRES_PASSWORD=bench", "-p", f"127.0.0.1:{PG_PORT}:5432", "postgres:16-alpine")
        wait_for("PostgreSQL", lambda: self.sql("select 1"))
        self.sql("CREATE ROLE norix_app LOGIN PASSWORD 'bench'")
        self.start("control-plane")
        wait_for("the control plane", lambda: http_ok(CP_PORT, "/healthz"))
        bootstrap = hmac.new(bytes.fromhex(self.key), b"norix first admin", hashlib.sha256).hexdigest()[:32]
        self.token = self.rpc("AuthService/CreateInitialAdmin", {
            "organizationName": "bench", "adminName": "Bench", "adminEmail": "bench@norix.test",
            "adminPassword": "BenchmarkRun1!", "bootstrapToken": bootstrap})["token"]
        self.join = self.rpc("AgentService/CreateJoinToken", {"nodeName": "bench", "ttlSeconds": 3600})["token"]
        self.start("agent")
        wait_for("the agent", self.boot)
        self.projects.append(self.rpc("ProjectService/CreateProject", {"name": "bench"})["project"]["id"])

    def down(self):
        self.kill("agent")
        self.kill("control-plane")
        for workload in self.workloads:
            ids = run("docker", "ps", "-aq", "--filter", f"label=norix.workload_id={workload}").split()
            if ids:
                subprocess.run(["docker", "rm", "-fv", *ids], capture_output=True)
        for project in self.projects:
            subprocess.run(["docker", "network", "rm", "norix-p-" + project.replace("-", "")], capture_output=True)
        subprocess.run(["docker", "rm", "-fv", PG], capture_output=True)

    def deploy(self, name, image):
        """Seconds from the Deploy call to the first HTTP 200 of the app, and its port."""
        workload = {"projectId": self.projects[0], "name": name, "imageOrSource": image,
                    "runtime": "RUNTIME_TYPE_CONTAINER", "memoryLimitMb": 128, "containerPort": 80}
        workload["id"] = self.rpc("WorkloadService/CreateWorkload", {"workload": workload})["workload"]["id"]
        self.workloads.append(workload["id"])
        begin = time.monotonic()
        port = self.rpc("WorkloadService/Deploy", {"workload": workload, "containerPort": 80})["hostPort"]

        def ready():
            if not http_ok(port):
                return False
            # Norix can give the port of another app: do not take the answer of that one.
            if run("docker", "ps", "-q", "--filter", f"label=norix.workload_id={workload['id']}",
                   "--filter", f"publish={port}"):
                return True
            self.wrong_port.add(name)
            return False

        wait_for(f"{name} on port {port}", ready, every=0.02)
        return time.monotonic() - begin, port

    def usage(self, settle, seconds):
        """Median memory and mean CPU of each process, and the memory of PostgreSQL."""
        time.sleep(settle)

        def cpu(pid):
            fields = pathlib.Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
            return (int(fields[11]) + int(fields[12])) / os.sysconf("SC_CLK_TCK")

        def rss(pid):
            for line in pathlib.Path(f"/proc/{pid}/status").read_text().splitlines():
                if line.startswith("VmRSS:"):
                    return int(line.split()[1]) / 1024

        pids = {name: process.pid for name, process in self.process.items()}
        before, begin = {name: cpu(pid) for name, pid in pids.items()}, time.monotonic()
        samples = {name: [] for name in pids}
        for _ in range(seconds):
            time.sleep(1)
            for name, pid in pids.items():
                samples[name].append(rss(pid))
        spent = time.monotonic() - begin
        result = {name: {"rss_mib": round(statistics.median(samples[name]), 1),
                         "cpu_percent": round((cpu(pid) - before[name]) / spent * 100, 2)}
                  for name, pid in pids.items()}
        # Without the page cache, which the kernel gives back when something needs it.
        stat = dict(line.split() for line in run("docker", "exec", PG, "cat", "/sys/fs/cgroup/memory.stat").splitlines())
        result["postgresql"] = {"rss_mib": round((int(stat["anon"]) + int(stat["shmem"])) / MIB, 1)}
        return result

    def api_latency(self, requests):
        """One client, one connection, one request after another."""
        connection = http.client.HTTPConnection("127.0.0.1", CP_PORT, timeout=30)
        times = []
        for _ in range(requests):
            begin = time.perf_counter()
            answer = self.rpc("WorkloadService/ListWorkloads", {"projectId": self.projects[0]}, connection)
            times.append((time.perf_counter() - begin) * 1000)
        connection.close()
        assert len(answer["workloads"]) == len(self.workloads)
        return {"requests": requests, "p50_ms": round(percentile(times, 50), 2),
                "p95_ms": round(percentile(times, 95), 2), "p99_ms": round(percentile(times, 99), 2)}

    def restarts(self, rounds, ports):
        """Kills Norix again and again while clients keep asking the apps."""
        stop, lock = threading.Event(), threading.Lock()
        sent = failed = 0

        def client(offset):
            nonlocal sent, failed
            turn = offset
            while not stop.is_set():
                good = http_ok(ports[turn % len(ports)])
                turn += 1
                with lock:
                    sent += 1
                    failed += not good
                time.sleep(0.01)

        containers = lambda: sorted(run("docker", "ps", "-q", "--no-trunc", "--filter", "label=norix.workload_id").split())
        before = containers()
        clients = [threading.Thread(target=client, args=(n,)) for n in range(2)]
        for thread in clients:
            thread.start()
        back = {"control-plane": [], "agent": []}
        try:
            for _ in range(rounds):
                for name in back:
                    boot = self.boot() if name == "agent" else None
                    self.kill(name)
                    begin = time.monotonic()
                    self.start(name)
                    if name == "agent":
                        wait_for("the agent to report again", lambda: self.boot() not in ("", boot))
                    else:
                        wait_for("the control plane", lambda: http_ok(CP_PORT, "/healthz"), every=0.02)
                    back[name].append(time.monotonic() - begin)
            time.sleep(3)  # The last restart also needs time to do damage.
        finally:
            stop.set()
            for thread in clients:
                thread.join()
        return {"kills_control_plane": rounds, "kills_agent": rounds, "requests": sent, "failed": failed,
                "containers_replaced": len(set(before) ^ set(containers())),
                "control_plane_back_s": round(statistics.median(back["control-plane"]), 2),
                "agent_back_s": round(statistics.median(back["agent"]), 2)}


def build(work):
    cp = os.environ.get("NORIX_CP_BIN")
    if not cp:
        cp = str(work / "norix-control-plane")
        run("go", "build", "-trimpath", "-ldflags=-s -w", "-o", cp, "./cmd/server",
            cwd=ROOT / "control-plane", env=os.environ | {"CGO_ENABLED": "0"})
    agent = os.environ.get("NORIX_AGENT_BIN")
    if not agent:
        lines = run("cargo", "build", "--release", "--message-format=json", cwd=ROOT / "agent").splitlines()
        agent = [item["executable"] for item in map(json.loads, lines) if item.get("executable")][-1]
    return os.path.abspath(cp), os.path.abspath(agent)


def machine():
    info = pathlib.Path("/proc/cpuinfo").read_text()
    model = next((line.split(":", 1)[1].strip() for line in info.splitlines() if line.startswith("model name")),
                 platform.machine())
    memory = os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES") / 1024 ** 3
    return {"cpu": model, "cores": os.cpu_count(), "memory_gib": round(memory, 1), "arch": platform.machine(),
            "kernel": platform.release(), "docker": run("docker", "version", "-f", "{{.Server.Version}}")}


def total_memory(usage):
    return round(sum(item["rss_mib"] for item in usage.values()), 1)


def markdown(r):
    m, idle, loaded, deploy, api, kills = (r[k] for k in ("machine", "idle", "loaded", "deploy", "api", "restarts"))
    rows = [
        ("Binary size, control plane (includes the web panel)", f"{r['binary_mib']['control-plane']} MiB"),
        ("Binary size, agent", f"{r['binary_mib']['agent']} MiB"),
    ]
    for label, usage in (("no apps", idle), (f"{r['apps']} apps", loaded)):
        for name, title in (("control-plane", "control plane"), ("agent", "agent")):
            rows.append((f"Memory / CPU, {title}, {label}",
                         f"{usage[name]['rss_mib']} MiB / {usage[name]['cpu_percent']} % of a core"))
        rows.append((f"Memory, PostgreSQL, {label}", f"{usage['postgresql']['rss_mib']} MiB"))
        rows.append((f"**Memory, all of Norix, {label}** (goal: under {MEMORY_GOAL_MIB} MiB)", f"**{total_memory(usage)} MiB**"))
    rows += [
        (f"Deploy to first HTTP 200, median of {r['apps']} (min–max)",
         f"{deploy['median_s']} s ({deploy['min_s']}–{deploy['max_s']})"),
        (f"API, list {r['apps']} apps, p50 / p95 / p99", f"{api['p50_ms']} / {api['p95_ms']} / {api['p99_ms']} ms"),
        (f"Failed app requests while the control plane and the agent are killed {kills['kills_agent']} times each",
         f"{kills['failed']} of {kills['requests']}"),
        ("Control plane answers again after a kill, median", f"{kills['control_plane_back_s']} s"),
        ("Agent reports again after a kill, median", f"{kills['agent_back_s']} s"),
    ]
    return "\n".join([
        "| Measure | Result |", "|---|---|", *(f"| {name} | {value} |" for name, value in rows), "",
        f"{m['cpu']}, {m['cores']} cores, {m['memory_gib']} GiB, Linux {m['kernel']} {m['arch']}, "
        f"Docker {m['docker']}. Commit `{r['commit']}`, {r['date']}."])


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--apps", type=int, default=10)
    parser.add_argument("--kills", type=int, default=3, help="times that each process is killed")
    parser.add_argument("--image", default="nginx:alpine")
    parser.add_argument("--json", help="also write the results to this file")
    parser.add_argument("--check", action="store_true", help="fail if a request failed, a container changed or the memory goal is missed")
    args = parser.parse_args()
    if args.apps < 1 or args.kills < 1:
        parser.error("--apps and --kills must be at least 1")

    work = pathlib.Path(tempfile.mkdtemp(prefix="norix-bench-"))
    signal.signal(signal.SIGTERM, lambda *_: exit(143))
    cp_bin, agent_bin = build(work)
    # Download before measuring: the time of a pull depends on the network, not on Norix.
    for image in (args.image, "postgres:16-alpine"):
        if subprocess.run(["docker", "image", "inspect", image], capture_output=True).returncode:
            run("docker", "pull", "-q", image)

    norix = Norix(cp_bin, agent_bin, work)
    try:
        norix.up()
        idle = norix.usage(settle=5, seconds=10)
        deploys = [norix.deploy(f"app-{n}", args.image) for n in range(args.apps)]
        seconds, ports = [d[0] for d in deploys], [d[1] for d in deploys]
        loaded = norix.usage(settle=5, seconds=10)
        result = {
            "date": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d"),
            "commit": run("git", "-C", str(ROOT), "rev-parse", "--short=12", "HEAD"),
            "machine": machine(), "apps": args.apps, "image": args.image,
            "binary_mib": {name: round(os.path.getsize(path) / MIB, 1) for name, path in norix.bins.items()},
            "idle": idle, "loaded": loaded,
            "deploy": {"median_s": round(statistics.median(seconds), 2), "min_s": round(min(seconds), 2),
                       "max_s": round(max(seconds), 2), "all_s": [round(x, 2) for x in seconds],
                       "answered_by_another_app": sorted(norix.wrong_port)},
            "api": norix.api_latency(500),
            "restarts": norix.restarts(args.kills, ports),
        }
    except BaseException:
        for name in ("control-plane", "agent"):
            log = work / f"{name}.log"
            if log.exists():
                print(f"--- {name} log", *log.read_text(errors="replace").splitlines()[-20:], sep="\n", flush=True)
        raise
    finally:
        norix.down()
        shutil.rmtree(work, ignore_errors=True)

    if args.json:
        pathlib.Path(args.json).write_text(json.dumps(result, indent=2) + "\n")
    print(markdown(result))
    lost = result["restarts"]
    if args.check and total_memory(result["loaded"]) >= MEMORY_GOAL_MIB:
        raise SystemExit(f"error: Norix uses {total_memory(result['loaded'])} MiB, the goal is under {MEMORY_GOAL_MIB}")
    if args.check and (lost["failed"] or lost["containers_replaced"]):
        raise SystemExit(f"error: {lost['failed']} failed requests, {lost['containers_replaced']} containers changed")


if __name__ == "__main__":
    main()
