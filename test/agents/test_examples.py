"""Runs examples/agents as a person would, with a model of test and a real sandbox. Env: NORIX_API, NORIX_TOKEN and
NORIX_SANDBOX_PROJECT (test/smoke/sandboxes.sh has them)."""

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import fake_model

ROOT = Path(__file__).resolve().parents[2]


class Examples(unittest.TestCase):
    def run_example(self, name: str) -> str:
        fake_model.SEEN.clear()
        address = fake_model.start()
        with tempfile.TemporaryDirectory() as home:
            env = {
                "PATH": os.environ["PATH"], "HOME": home, "PYTHONPATH": str(ROOT / "sdk/python/src"), "NO_PROXY": "127.0.0.1",
                "NORIX_API": os.environ["NORIX_API"], "NORIX_TOKEN": os.environ["NORIX_TOKEN"], "AGENT_MODEL": "openai:test",
                "ANTHROPIC_BASE_URL": address, "ANTHROPIC_API_KEY": "test", "OPENAI_BASE_URL": address + "/v1", "OPENAI_API_KEY": "test",
                "OPENAI_AGENTS_DISABLE_TRACING": "1", "LANGSMITH_TRACING": "false", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
            }
            command = [sys.executable, str(ROOT / "examples/agents" / name / "run.py"), os.environ["NORIX_SANDBOX_PROJECT"], "What is 6 * 7?"]
            done = subprocess.run(command, env=env, cwd=home, capture_output=True, text=True, timeout=180)
            self.assertEqual(done.returncode, 0, done.stderr)
            self.assertIn("It says: the answer is 42\nwhere", done.stdout, done.stderr)
            self.assertFalse(Path("/root/where").exists(), "the command ran in this computer")
        return done.stdout

    def test_claude_agent_sdk(self):
        self.run_example("claude_sdk")
        # Nothing of the agent can touch this computer: it only has the tools of the sandbox.
        tools = {tool for seen in fake_model.SEEN for tool in json.loads(seen)["tools"]}
        tools.discard("DeferredToolPlaceholder")  # Of its CLI: it does nothing.
        self.assertEqual(tools, {"mcp__norix__run_command", "mcp__norix__read_file", "mcp__norix__write_file"})

    def test_openai_agents(self):
        self.run_example("openai_agents")

    def test_langgraph(self):
        self.run_example("langgraph")


if __name__ == "__main__":
    unittest.main()
