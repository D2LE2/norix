#!/usr/bin/env python3
"""Writes docs/reference/sandbox-api.md from proto/v1/sandbox.proto (#385). With --check it only compares.

    python3 scripts/sandbox-api-doc.py [--check]
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PAGE = ROOT / "docs/reference/sandbox-api.md"
HEAD = """# API of the sandboxes

<!-- Made by scripts/sandbox-api-doc.py from proto/v1/sandbox.proto. Do not edit it here. -->

Each method is a `POST` with JSON to `/api/v1.SandboxService/<method>`. In JSON the names are like `ttlSeconds`, the `int64` are text and the `bytes` are base64. How to use it: [Sandboxes](../user/sandboxes.md).
"""

blocks, comment, stack = {}, [], []
order = []
for line in (ROOT / "proto/v1/sandbox.proto").read_text().splitlines():
    line = line.strip()
    if line.startswith("//"):
        comment.append(line[2:].strip())
        continue
    if start := re.match(r"(message|enum|service|oneof) (\w+) \{", line):
        kind, name = start.groups()
        if kind != "oneof":
            blocks[name] = {"kind": kind, "text": " ".join(comment), "rows": []}
            order.append(name)
            if not line.endswith("}"):
                stack.append(name)
        else:
            stack.append(stack[-1])
    elif line == "}":
        stack.pop()
    elif stack and line:
        rows = blocks[stack[-1]]["rows"]
        if rpc := re.match(r"rpc (\w+)\((\w+)\) returns \((stream )?(\w+)\)", line):
            rows.append(rpc.groups())
        elif field := re.match(r"((?:repeated )?(?:map<.+?>|\w+)) (\w+) = \d+;", line):
            rows.append((*field.groups(), " ".join(comment)))
        elif value := re.match(r"(\w+) = \d+;", line):
            rows.append((value[1], " ".join(comment)))
    comment = []


def table(name):
    block, out = blocks[name], []
    if block["text"]:
        out += [block["text"], ""]
    if block["kind"] == "enum":
        out += ["| Value | |", "|---|---|", *(f"| `{value}` | {text} |" for value, text in block["rows"])]
    elif block["rows"]:
        out += ["| Field | Type | |", "|---|---|---|"]
        out += [f"| `{field}` | {'`' + kind + '`'} | {text} |" for kind, field, text in block["rows"]]
    else:
        out += ["Nothing."]
    return out


out = [HEAD, "## Methods", ""]
used = set()
for method, request, stream, answer in blocks["SandboxService"]["rows"]:
    used |= {request, answer}
    out += [f"### {method}", "", "**You send**", "", *table(request), "", f"**You get**{', many times' if stream else ''}", "", *table(answer), ""]
out += ["## Types", ""]
for name in order:
    if name not in used and name != "SandboxService":
        out += [f"### {name}", "", *table(name), ""]
text = "\n".join(out).rstrip() + "\n"

if "--check" in sys.argv:
    if not PAGE.exists() or PAGE.read_text() != text:
        sys.exit("docs/reference/sandbox-api.md is old: run scripts/sandbox-api-doc.py")
else:
    PAGE.parent.mkdir(exist_ok=True)
    PAGE.write_text(text)
