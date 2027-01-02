import unittest

from norix import NorixError
from norix.agents import MOST, tools
from norix.sandbox import Result


class Box:
    def __init__(self, result=None):
        self.result, self.files = result, {}

    def run(self, command, timeout):
        self.asked = (command, timeout)
        return self.result

    def read(self, path):
        if path not in self.files:
            raise NorixError(f"{path} does not exist in the sandbox")
        return self.files[path]

    def write(self, path, content):
        self.files[path] = content.encode()


class ToolsTest(unittest.TestCase):
    def call(self, box, name, **args):
        return {one.name: one for one in tools(box, timeout=5)}[name].call(args)

    def test_commands(self):
        for result, want in (
            (Result(0, b"hi\n", b""), "hi"),
            (Result(3, b"", b"no\n"), "no\n(exit code 3)"),
            (Result(124, b"half", b"", True), "half\n(stopped after 5 seconds)"),
            (Result(0, b"", b""), "(it wrote nothing)"),
        ):
            box = Box(result)
            self.assertEqual(self.call(box, "run_command", command="x"), want)
            self.assertEqual(box.asked, ("x", 5))
        long = self.call(Box(Result(0, b"a" * MOST + b"end", b"")), "run_command", command="x")
        self.assertTrue(long.endswith("end") and "3 letters are not here" in long)

    def test_files_and_errors(self):
        box = Box()
        self.assertEqual(self.call(box, "write_file", path="/a", content="ñ"), "written")
        self.assertEqual(self.call(box, "read_file", path="/a"), "ñ")
        self.assertEqual(self.call(box, "read_file", path="/b"), "error: /b does not exist in the sandbox")
        self.assertEqual(self.call(box, "read_file"), "error: the argument 'path' is missing")


if __name__ == "__main__":
    unittest.main()
