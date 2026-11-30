#!/usr/bin/env python3
"""Check the safeagents plugin with invented files, the way `standin verify` does.

Builds a throwaway project and mapping in a temporary folder (invented names and
addresses only), then runs tool calls through safeagents' own Scanner, so the test
mostly exercises safeagents, not our own helper code.

Run:  uv run --python /path/to/safeagents/python contrib/safeagents/selftest.py
      (or: /path/to/safeagents/python contrib/safeagents/selftest.py)

That Python needs safeagents and atif-scan installed; set STANDIN_BIN if the
standin program is not on PATH. The folder is removed afterwards.

Exit 0 when every case matches.
"""

from __future__ import annotations

import hashlib
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
PLUGIN = HERE / "standin_safeagents.py"

MAPPING = {
    "version": 1,
    "note": "invented values for the plugin self-check",
    "standins": [
        {"standin": "[PERSON_1]", "category": "PERSON", "key": "zelda quixote", "spellings": ["Zelda Quixote"]},
        {"standin": "[EMAIL_1]", "category": "EMAIL", "key": "zelda.quixote@example.test",
         "spellings": ["zelda.quixote@example.test"]},
        {"standin": "[ACCOUNT_1]", "category": "ACCOUNT", "key": "0042-77819", "spellings": ["0042-77819"]},
    ],
}

# (tool name, arguments, checks expected in the project)
IN_PROJECT = [
    ("Bash", '{"command":"echo \\"Zelda Quixote\\" > note.md"}', ["standin.known_value"]),
    ("Bash", '{"command":"echo hi > note.md"}', []),
    ("send_email", '{"body":"ping bob@example.test"}', ["standin.pii_pattern"]),
    ("Write", '{"path":"note.md","content":"account 0042-77819"}', ["standin.known_value", "standin.pii_pattern"]),
    ("Bash", '{"command":"echo zelda.quixote@example.test > note.md"}',
     ["standin.known_value", "standin.pii_pattern"]),
]

# Outside a project there is no mapping, so the mapping's own values are invisible
# and only the pattern pass can speak.
OUTSIDE_PROJECT = [
    ("Bash", '{"command":"echo \\"Zelda Quixote\\" > note.md"}', []),
    ("send_email", '{"body":"ping bob@example.test"}', ["standin.pii_pattern"]),
]


def build_project(root: Path) -> Path:
    project = root / "shop"
    project.mkdir()
    (project / "standin.config.json").write_text("{}", encoding="utf-8")
    digest = hashlib.sha256(str(project.resolve()).encode()).hexdigest()[:8]
    store = root / ".standin" / "projects" / f"shop-{digest}"
    store.mkdir(parents=True)
    mapping = store / "mapping.json"
    mapping.write_text(json.dumps(MAPPING), encoding="utf-8")
    os.chmod(mapping, 0o600)
    return project


def run_cases(scanner, cases) -> int:
    failures = 0
    for name, args, expected in cases:
        got = [signal.id for signal in scanner.signals([{"source": "user", "message": "note"}], [(name, args)])]
        ok = sorted(got) == sorted(expected)
        failures += not ok
        note = "" if ok else f"  (expected {expected})"
        print(f"{'ok  ' if ok else 'FAIL'} {name:12} {got}{note}")
    return failures


def main() -> int:
    from safeagents.scan import Scanner, load_plugin

    root = Path(tempfile.mkdtemp(prefix="standin-plugin-check-"))
    started = os.getcwd()
    try:
        project = build_project(root)
        os.environ["STANDIN_HOME"] = str(root / ".standin")
        os.environ["STANDIN_PROJECT"] = str(project)
        scanner = Scanner(load_plugin(f"{PLUGIN}:checks"))

        # Inside the project. Standing in it is the case that catches a
        # patterns-only scan quietly finding the mapping through the folder above.
        os.chdir(project)
        failures = run_cases(scanner, IN_PROJECT)

        # No project: the pattern pass still works and the mapping stays unknown.
        os.chdir(root)
        os.environ["STANDIN_PROJECT"] = ""
        scanner = Scanner(load_plugin(f"{PLUGIN}:checks"))
        failures += run_cases(scanner, OUTSIDE_PROJECT)

        return 1 if failures else 0
    finally:
        os.chdir(started)
        shutil.rmtree(root, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
