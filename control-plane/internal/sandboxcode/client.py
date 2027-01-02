"""Gives a piece of code to the kernel and shows its answer (#438).

client.py <folder> <name> <mark>, with the code in the input. The output and the errors of the code are the ones of this
program. What is more than text goes in the output as ESC ] 7777 ; <mark> ; <base64 of JSON> BEL, which a terminal does
not show. A large one is a file, and there is only its name.
"""
import base64
import json
import os
import socket
import sys

FOLDER, NAME, MARK = sys.argv[1:4]
NOT_THERE = 97

if MARK == "stop":
    import signal
    try:
        os.kill(int(open(os.path.join(FOLDER, NAME + ".pid")).read()), signal.SIGKILL)
    except (OSError, ValueError):
        pass
    for end in (".pid", ".sock"):
        try:
            os.unlink(os.path.join(FOLDER, NAME + end))
        except OSError:
            pass
    sys.exit(0)

code = b"" if MARK == "look" else sys.stdin.buffer.read()
code = code.decode("utf-8", "replace")
kernel = socket.socket(socket.AF_UNIX)
try:
    kernel.connect(os.path.join(FOLDER, NAME + ".sock"))
except OSError:
    sys.exit(NOT_THERE)
if MARK == "look":
    sys.exit(0)  # It only asked if it is there.
kernel.sendall(json.dumps({"code": code}).encode() + b"\n")
files = 0


def write(number, data):
    while data:
        data = data[os.write(number, data):]


def answers():
    try:
        yield from kernel.makefile("rb")
    except OSError:
        pass  # The kernel ended.


done = False
for line in answers():
    event = json.loads(line)
    if "stdout" in event:
        write(1, event["stdout"].encode("utf-8", "replace"))
    elif "stderr" in event:
        write(2, event["stderr"].encode("utf-8", "replace"))
    else:
        done = "done" in event
        if len(line) > 8192:
            files += 1
            name = f"{MARK}-{files}"
            with open(os.path.join(FOLDER, name), "wb") as file:
                file.write(line)
            line = json.dumps({"file": name}).encode()
        write(1, b"\x1b]7777;" + MARK.encode() + b";" + base64.b64encode(line) + b"\x07")
sys.exit(0 if done else 98)
