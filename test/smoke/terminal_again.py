"""A terminal of the CLI that loses the panel (#392): terminal_again.py FOLDER COMMAND...

It types something, asks for a cut with the file FOLDER/cut, and goes on when the CLI is connected again."""

import os
import pathlib
import pty
import re
import select
import sys
import time

folder = pathlib.Path(sys.argv[1])
pid, fd = pty.fork()
if pid == 0:
    os.execvp(sys.argv[2], sys.argv[2:])
seen = b""


def until(want: bytes) -> None:
    global seen
    end = time.time() + 60
    while want not in seen:
        if time.time() > end or not select.select([fd], [], [], 1)[0]:
            if time.time() > end:
                sys.exit(f"without {want!r}: {seen!r}")
            continue
        seen += os.read(fd, 4096)


until(b"#")
os.write(fd, b"x=kept; (sleep 1; echo mean$((1+1))while) & echo r$((1+1))\n")
until(b"r2")
(folder / "cut").touch()
until(b"Connected again")
os.write(fd, b"echo $x-here; exit 6\n")
until(b"kept-here")
until(b"mean2while")
if len(re.findall(rb"\br2\b", seen)) != 1:
    sys.exit(f"it wrote the same twice: {seen!r}")
code = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
if code != 6:
    sys.exit(f"it ended with {code}: {seen!r}")
