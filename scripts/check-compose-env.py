#!/usr/bin/env python3
"""A documented setting must reach its container with Docker (#650).

Compares the NORIX_* names in the user documents with the ones that the code reads and the ones that
docker-compose.prod.yml gives to each container.
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
COMPOSE = ROOT / "deploy/norix/docker-compose.prod.yml"
DOCS = [*(ROOT / "docs/user").rglob("*.md"), *(ROOT / "docs").glob("AUTH_OIDC_TOTP*.md"), ROOT / "README.md"]
NAME = r"NORIX_[A-Z0-9_]*[A-Z0-9]"

# Documented, and not given to the container on purpose.
OF_AN_APP = "a variable of an application, not of the panel"
CLI = "read by a command on the server, not by the container"
MICROVM = "microVMs need an agent installed on the server"
EXCEPT = {
    "control-plane": {
        "NORIX_AUTOSCALE": OF_AN_APP,
        "NORIX_AUTOSCALE_COOLDOWN_MS": OF_AN_APP,
        "NORIX_AUTOSCALE_CPU_TARGET": OF_AN_APP,
        "NORIX_AUTOSCALE_MEM_TARGET": OF_AN_APP,
        "NORIX_AUTOSCALE_MIN": OF_AN_APP,
        "NORIX_AUTOSCALE_RPS_TARGET": OF_AN_APP,
        "NORIX_IDENTITY_TOKEN_FILE": OF_AN_APP,
        "NORIX_ITEM": OF_AN_APP,
        "NORIX_TRIGGER_ID": OF_AN_APP,
        "NORIX_DELIVERY_ID": OF_AN_APP,
        "NORIX_EVENT": OF_AN_APP,
        "NORIX_SCHEDULED_AT": OF_AN_APP,
        "NORIX_ATTEMPT": OF_AN_APP,
        "NORIX_BATCH_ID": OF_AN_APP,
        "NORIX_SKIP_COSIGN": CLI,
        "NORIX_ALLOW_INSECURE_DEV_SECRETS": "only for development: secrets without encryption",
        "NORIX_HOSTED_MODE": "docker-compose.hosted.yml sets it, without the agent",
        "NORIX_EMBEDDED_RUNTIME": "docker-compose.embedded-runtime.yml sets it, with the Docker socket",
    },
    "agent": {
        "NORIX_TEST_WASM": "only for a test",
        "NORIX_SKIP_COSIGN": CLI,
        "NORIX_CLOUD_HYPERVISOR": MICROVM,
        "NORIX_FIRECRACKER_JAILER": MICROVM,
        "NORIX_MICROVM_GUEST_IP": MICROVM,
        "NORIX_MICROVM_GUEST_PORT": MICROVM,
        "NORIX_MICROVM_HYPERVISOR": MICROVM,
        "NORIX_MICROVM_KERNEL": MICROVM,
        "NORIX_MICROVM_ROOTFS": MICROVM,
    },
}


def code_names(folder: str, suffix: str) -> set[str]:
    files = (f for f in (ROOT / folder).rglob(f"*{suffix}") if not f.name.endswith("_test.go") and "target" not in f.parts)
    return {name for f in files for name in re.findall(rf'"({NAME})"', f.read_text(errors="ignore"))}


def compose_names(service: str) -> set[str]:
    block = re.search(rf"^  {service}:\n(.*?)(?=^  \S|^\S)", COMPOSE.read_text(), re.M | re.S)
    if not block:
        sys.exit(f"{COMPOSE.name}: no service {service}")
    return set(re.findall(rf"^      ({NAME}):", block[1], re.M))


def main() -> int:
    documented = {name for f in DOCS for name in re.findall(NAME, f.read_text())}
    failed = False
    for service, folder, suffix in (("control-plane", "control-plane", ".go"), ("agent", "agent/src", ".rs")):
        needed = documented & code_names(folder, suffix)
        given = compose_names(service)
        for name in sorted(needed - given - EXCEPT[service].keys()):
            print(f"{name}: documented, but {COMPOSE.name} does not give it to {service}")
            failed = True
        for name in sorted(EXCEPT[service].keys() & given):
            print(f"{name}: {service} has it now, so remove the exception")
            failed = True
    if not failed:
        print("Every documented setting reaches its container.")
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
