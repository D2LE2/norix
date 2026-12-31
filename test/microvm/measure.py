#!/usr/bin/env python3
"""What the versions of the hypervisor can do, measured on this machine (#461). Needs /dev/kvm and Docker.

    sudo test/microvm/measure.py <folder with cloud-hypervisor-vNN files> <vmlinux> [firecracker] [its kernel]

It prints Markdown tables. The guest writes one line each 5 ms, so a restored one is alive when a new line comes.
"""

import json
import os
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROUNDS = 25
WORK = Path(tempfile.mkdtemp(prefix="norix-measure-"))
INIT = """#!/bin/busybox sh
/bin/busybox mount -t proc proc /proc
/bin/busybox mount -t devtmpfs dev /dev 2>/dev/null
<<<<<<< HEAD
=======
exec >/dev/console 2>&1
>>>>>>> feat/391-microvm-sandboxes
echo NORIX-UP
/bin/busybox dd if=/dev/zero of=/fill bs=1M count=40 2>/dev/null
echo NORIX-FULL
while :; do echo "tick $(/bin/busybox cut -d' ' -f1 /proc/uptime)"; /bin/busybox usleep 5000; done
"""


def initramfs():
    root = WORK / "root"
    for name in ("bin", "proc", "dev"):
        (root / name).mkdir(parents=True)
    box = subprocess.run(["docker", "create", "busybox:1.37-musl"], check=True, capture_output=True, text=True).stdout.strip()
    subprocess.run(["docker", "cp", f"{box}:/bin/busybox", root / "bin/busybox"], check=True, capture_output=True)
    subprocess.run(["docker", "rm", box], check=True, capture_output=True)
    (root / "init").write_text(INIT)
    (root / "init").chmod(0o755)
    out = WORK / "initramfs"
    subprocess.run("find . | cpio -o -H newc --quiet > " + str(out), shell=True, cwd=root, check=True)
    return out


def wait_for(path, text, start, limit=20, process=None):
    while time.monotonic() - start < limit:
        if path.exists() and text in path.read_bytes():
            return (time.monotonic() - start) * 1000
        if process is not None and process.poll() is not None:
            break
        time.sleep(0.001)
    return None


def memory(pid):
    rollup = Path(f"/proc/{pid}/smaps_rollup").read_text()
    return int(re.search(r"^Pss:\s+(\d+)", rollup, re.M)[1]) / 1024


def end(process):
    process.kill()
    process.wait()


def cloud(binary, folder, kernel, disk):
    folder.mkdir(parents=True)
    serial = folder / "serial"
    start = time.monotonic()
    process = subprocess.Popen(
        [binary, "--api-socket", folder / "api", "--kernel", kernel, "--initramfs", disk, "--cpus", "boot=1",
         "--memory", "size=256M", "--cmdline", "console=ttyS0 quiet panic=1 rdinit=/init", "--console", "off",
         "--serial", f"file={serial}"],
        stdout=open(folder / "log", "wb"), stderr=subprocess.STDOUT)
    return process, wait_for(serial, b"NORIX-UP", start, process=process), serial, start


def call(socket, method, body=None):
    args = ["curl", "-sS", "-f", "--unix-socket", socket, "-X", "PUT", f"http://x/api/v1/{method}"]
    if body is not None:
        args += ["-H", "Content-Type: application/json", "-d", json.dumps(body)]
    subprocess.run(args, check=True, capture_output=True)


def snapshot(binary, folder, kernel, disk):
    process, _, serial, start = cloud(binary, folder, kernel, disk)
    wait_for(serial, b"tick", start)
    copy = folder / "copy"
    copy.mkdir()
    before = time.monotonic()
    call(folder / "api", "vm.pause")
    call(folder / "api", "vm.snapshot", {"destination_url": f"file://{copy}"})
    took = (time.monotonic() - before) * 1000
    end(process)
    return copy, took


def restore(binary, source, folder, mode):
    """A folder of its own with the same memory: the console is another file."""
    copy = folder / "copy"
    copy.mkdir(parents=True)
    os.link(source / "memory-ranges", copy / "memory-ranges")
    shutil.copy(source / "state.json", copy)
    config = json.loads((source / "config.json").read_text())
    config["serial"]["file"] = str(folder / "serial")
    (copy / "config.json").write_text(json.dumps(config))
    start = time.monotonic()
    options = f"source_url=file://{copy},resume=true" + (f",memory_restore_mode={mode}" if mode else "")
    process = subprocess.Popen([binary, "--api-socket", folder / "api", "--restore", options],
                               stdout=open(folder / "log", "wb"), stderr=subprocess.STDOUT)
    return process, wait_for(folder / "serial", b"tick", start, 5, process)


def fire(binary, folder, kernel, disk):
    folder.mkdir(parents=True)
    config = {"boot-source": {"kernel_image_path": str(kernel), "initrd_path": str(disk),
                              "boot_args": "console=ttyS0 quiet reboot=k panic=1 rdinit=/init"},
              "drives": [], "machine-config": {"vcpu_count": 1, "mem_size_mib": 256}}
    (folder / "vm.json").write_text(json.dumps(config))
    serial, start = folder / "serial", time.monotonic()
    process = subprocess.Popen([binary, "--api-sock", folder / "api", "--config-file", folder / "vm.json"],
                               stdin=subprocess.DEVNULL, stdout=open(serial, "wb"), stderr=subprocess.STDOUT)
    return process, wait_for(serial, b"NORIX-UP", start, process=process), serial, start


def fire_call(socket, method, path, body):
    subprocess.run(["curl", "-sS", "-f", "--unix-socket", socket, "-X", method, f"http://x/{path}",
                    "-H", "Content-Type: application/json", "-d", json.dumps(body)], check=True, capture_output=True)


def fire_restore(binary, source, folder):
    folder.mkdir(parents=True)
    serial, start = folder / "serial", time.monotonic()
    process = subprocess.Popen([binary, "--api-sock", folder / "api"], stdin=subprocess.DEVNULL,
                               stdout=open(serial, "wb"), stderr=subprocess.STDOUT)
    while not (folder / "api").exists():
        time.sleep(0.001)
    fire_call(folder / "api", "PUT", "snapshot/load",
              {"snapshot_path": str(source / "state"), "resume_vm": True,
               "mem_backend": {"backend_type": "File", "backend_path": str(source / "memory")}})
    return process, wait_for(serial, b"tick", start, 5, process)


def spread(values):
    good = sorted(v for v in values if v is not None)
    if len(good) < len(values):
        return f"failed {len(values) - len(good)} of {len(values)}"
    return f"{statistics.median(good):.0f} / {good[-1 if len(good) < 100 else int(len(good) * .99)]:.0f} ms"


def rounds(name, start):
    values = []
    for number in range(ROUNDS):
        process, took = start(WORK / f"{name}-{number}")[:2]
        end(process)
        values.append(took)
<<<<<<< HEAD
=======
        if took is None and number > 2:
            break
>>>>>>> feat/391-microvm-sandboxes
    return spread(values)


def ten(name, start):
    all_of_them = [start(WORK / f"{name}-ten-{n}")[0] for n in range(10)]
    time.sleep(1)
    total = sum(memory(p.pid) for p in all_of_them if p.poll() is None)
    alive = sum(p.poll() is None for p in all_of_them)
    for process in all_of_them:
        end(process)
    return f"{total:.0f} MiB" + ("" if alive == 10 else f" ({alive} alive)")


def main():
    folder, kernel = Path(sys.argv[1]), Path(sys.argv[2])
    disk = initramfs()
    versions = sorted(folder.glob("cloud-hypervisor-v*"))
    name = lambda path: path.name.removeprefix("cloud-hypervisor-")  # noqa: E731
    copies = {}
    print("A guest with 1 processor and 256 MiB, that wrote 40 MiB. Times are the median and the worst of "
          f"{ROUNDS}.\n\n| Hypervisor | Cold start | Memory of one | Save | Restore: copy | on demand | copy on write "
          "| Memory of ten: copy | on demand | copy on write |\n|---|---|---|---|---|---|---|---|---|---|")
    for binary in versions:
        cold = rounds(f"{name(binary)}-cold", lambda f, b=binary: cloud(b, f, kernel, disk))
        one, _, serial, start = cloud(binary, WORK / f"{name(binary)}-one", kernel, disk)
        wait_for(serial, b"tick", start)
        size = memory(one.pid)
        end(one)
        copies[binary], saved = snapshot(binary, WORK / f"{name(binary)}-save", kernel, disk)
        cells = [name(binary), cold, f"{size:.0f} MiB", f"{saved:.0f} ms"]
        modes = ["copy", "ondemand", "copyonwrite"]
        times, sizes = [], []
        for mode in modes:
            again = lambda f, b=binary, m=mode: restore(b, copies[b], f, m)  # noqa: E731
            process, took = again(WORK / f"{name(binary)}-{mode}-try")
            end(process)
            times.append(rounds(f"{name(binary)}-{mode}", again) if took else "no")
            sizes.append(ten(f"{name(binary)}-{mode}", again) if took else "no")
        print("| " + " | ".join(cells + times + sizes) + " |", flush=True)
    if len(sys.argv) > 4:
        binary, its_kernel = Path(sys.argv[3]), Path(sys.argv[4])
        cold = rounds("fc-cold", lambda f: fire(binary, f, its_kernel, disk))
        one, _, serial, start = fire(binary, WORK / "fc-one", its_kernel, disk)
        wait_for(serial, b"tick", start)
        size, before = memory(one.pid), time.monotonic()
        copy = WORK / "fc-copy"
        copy.mkdir()
        fire_call(WORK / "fc-one/api", "PATCH", "vm", {"state": "Paused"})
        fire_call(WORK / "fc-one/api", "PUT", "snapshot/create",
                  {"snapshot_type": "Full", "snapshot_path": str(copy / "state"), "mem_file_path": str(copy / "memory")})
        saved = (time.monotonic() - before) * 1000
        end(one)
        again = lambda f: fire_restore(binary, copy, f)  # noqa: E731
        print(f"| Firecracker | {cold} | {size:.0f} MiB | {saved:.0f} ms | | | {rounds('fc-restore', again)} | | | {ten('fc', again)} |")

    print("\nA copy of one version, restored with another:\n\n| Saved with | " + " | ".join(f"in {name(b)}" for b in versions)
          + " |\n|---|" + "---|" * len(versions))
    for source in versions:
        cells = []
        for binary in versions:
            process, took = restore(binary, copies[source], WORK / f"cross-{name(source)}-{name(binary)}", "")
            log = (WORK / f"cross-{name(source)}-{name(binary)}/log").read_text(errors="replace").strip().splitlines()
            end(process)
            cells.append("yes" if took else "no" + (f": `{log[-1][:90]}`" if log else ""))
        print(f"| {name(source)} | " + " | ".join(cells) + " |")


try:
    main()
finally:
    shutil.rmtree(WORK, ignore_errors=True)
