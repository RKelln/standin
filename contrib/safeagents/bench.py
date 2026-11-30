#!/usr/bin/env python3
"""Measure what the plugin adds per tool call.

Times one `standin check` and the plugin's pair of checks, on a short call, a call
with a real value, and a 20 KB file payload. Uses the invented project that
selftest.py builds, then removes it.

Run:  STANDIN_BIN=/path/to/standin /path/to/safeagents/python contrib/safeagents/bench.py

Not part of `make ci`; it needs a Python with safeagents installed.
"""

from __future__ import annotations

import importlib.util
import os
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

TEXTS = {
    "clean, 28 B": "git status --short",
    "real value, 120 B": 'echo "Zelda Quixote owes 40.00, zelda.quixote@example.test" > note.md',
    "file payload, 20 KB": "lorem ipsum dolor sit amet " * 800,
}


def load_plugin():
    spec = importlib.util.spec_from_file_location("standin_safeagents", HERE / "standin_safeagents.py")
    if spec is None or spec.loader is None:
        raise SystemExit("cannot load standin_safeagents.py")
    module = importlib.util.module_from_spec(spec)
    sys.modules["standin_safeagents"] = module
    spec.loader.exec_module(module)
    return module


def main() -> int:
    import selftest  # the same invented project the self-check builds

    root = Path(tempfile.mkdtemp(prefix="standin-bench-"))
    project = selftest.build_project(root)
    os.environ["STANDIN_HOME"] = str(root / ".standin")
    os.environ["STANDIN_PROJECT"] = str(project)
    module = load_plugin()
    binary = os.environ.get("STANDIN_BIN", "standin")

    for label, text in TEXTS.items():
        one, pair = [], []
        for _ in range(10):
            start = time.perf_counter()
            subprocess.run([binary, "check", "--project", str(project), "-"], input=text, text=True,
                           capture_output=True, check=False)
            one.append((time.perf_counter() - start) * 1000)
            module._cache.clear()
            start = time.perf_counter()
            module._verdict(text)
            pair.append((time.perf_counter() - start) * 1000)
        print(f"{label:22} one check {statistics.median(one):5.1f} ms   plugin {statistics.median(pair):5.1f} ms")
    return 0


if __name__ == "__main__":
    sys.exit(main())
