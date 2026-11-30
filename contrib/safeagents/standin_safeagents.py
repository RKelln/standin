#!/usr/bin/env python3
"""A safeagents plugin that checks each tool call for a real value.

safeagents is a local proxy between an agent and its model server. It holds every
tool call until its arguments are complete, checks the call, then lets it through
or replaces it with one line of text. This plugin adds Standin's scan to that
check, so a harness with no hooks of its own (Hermes, OpenCode, Pi, Codex CLI, and
anything else that lets you set a base URL) still gets a net over what the agent
sends.

Load it with:

    safeagents start https://api.anthropic.com --plugin /path/to/standin_safeagents.py:checks

Two checks:

  standin.known_value   high    A value from this project's mapping appeared in a
                                tool call. Scrub exists so this cannot happen; a
                                hit means the agent reached a real value another
                                way, or the person pasted one in. Blocked at the
                                proxy's default block severity.
  standin.pii_pattern   medium  Text that looks private (email, handle, phone,
                                account, address, credential) but is not a mapped
                                value. An example address in a note is not a leak,
                                so this one only warns unless the block severity
                                is lowered.

How the two are told apart without reading Standin's sentences: the scan runs
twice, once against the project (mapping included) and once against an empty
folder (patterns only, and a folder with no project above it). A hit that only the
first run sees is a mapped value. The one case the runs cannot separate is a mapped
value that is also a pattern, such as an email address; there the plugin looks for
the spelling in the mapping, which can only ever raise a verdict, never invent one.
To keep that lookup small, it reads only the categories a pattern pass could also
find, never names.

Standin's own output outside a terminal names no value, no line and no stand-in, so
the agent cannot use a block to test guesses. This plugin keeps that: a finding
carries a place, not text. The notice the agent sees names the check:

    [safeagents] blocked call to `Bash`: atif-scan: standin.known_value (high)

It does not replace the Claude Code hooks and does not cover half of what they do.
It sees the text the AI wrote, not the file it read: a call that reads `raw/` holds
no private value and passes, where the hooks block on the path. It has no
after-call check and no prompt guard.

Two more limits worth knowing before you turn it on:

- A judge model must not be configured on the same proxy. The judge reads the raw
  call, so a real value would go to a third party. Without a judge, everything
  stays on this computer.
- safeagents keeps the calls that were not simply passed in its journal
  (`~/.safeagents/calls.jsonl`), and that record holds the raw arguments. It is
  readable by you only. Do not publish it.

Settings (environment):

  STANDIN_BIN          the standin program (default: "standin" from PATH)
  STANDIN_PROJECT      the project folder (default: the nearest folder above this
                       process's working folder that holds standin.config.json)
  STANDIN_FAIL_CLOSED  "1" to treat a failed scan as a hit. Default: say so in the
                       log and let the call through.

Tested with invented files and a fake model server. Not used in a real session.

The plugin needs the Python that safeagents runs, with atif-scan installed. It
opens no network connection; it runs the standin program, which opens none.
"""

from __future__ import annotations

import hashlib
import json
import logging
import os
import subprocess
import tempfile
from collections import OrderedDict

from atif_scan import CheckSpec, Severity
from atif_scan.checks import Detection, Status
from atif_scan.data.model import Locator

logger = logging.getLogger("safeagents.standin")

TIMEOUT_S = 5.0
CACHE_TEXTS = 8

# Categories whose values the pattern pass could also find. These are the only
# rows the spelling lookup reads, so customer names never sit in the proxy.
PATTERN_CATEGORIES = frozenset(
    {"EMAIL", "USERNAME", "PHONE", "ACCOUNT", "ID", "ADDRESS", "POSTAL", "KEY", "VALUE"}
)

# How the plugin answers one text: (mapped value found, pattern found), or None
# when the scan could not be trusted.
Verdict = tuple[bool, bool] | None


def _project() -> str | None:
    """The project folder: $STANDIN_PROJECT, else the nearest config above the working folder."""
    if explicit := os.environ.get("STANDIN_PROJECT"):
        return explicit
    here = os.getcwd()
    while True:
        if os.path.isfile(os.path.join(here, "standin.config.json")):
            return here
        parent = os.path.dirname(here)
        if parent == here:
            return None
        here = parent


_plain_folder: str | None = None


def _plain_project() -> str:
    """An empty folder with no project above it, for the patterns-only scan.

    Without this, `standin check` finds the project by walking up from its working
    folder, and the second scan would quietly see the mapping too.
    """
    global _plain_folder
    if _plain_folder is None:
        _plain_folder = tempfile.mkdtemp(prefix="standin-patterns-")
    return _plain_folder


def _run(binary: str, project: str, text: str) -> int | None:
    """`standin check` over stdin: 0 clean, 1 found, else no answer."""
    try:
        done = subprocess.run(
            [binary, "check", "--project", project, "-"],
            input=text,
            capture_output=True,
            text=True,
            timeout=TIMEOUT_S,
            check=False,
        )
    except (OSError, subprocess.SubprocessError) as error:
        logger.warning("[standin] scan failed (%s): %s", binary, error)
        return None
    if done.returncode in (0, 1):
        return done.returncode
    logger.warning("[standin] scan stopped (exit %d): %s", done.returncode, done.stderr.strip()[:200])
    return None


def _store_dir(project: str) -> str | None:
    """Standin's private folder for a project: <home>/projects/<name>-<sha256(real path)[:8]>."""
    home = os.environ.get("STANDIN_HOME") or os.path.join(os.path.expanduser("~"), ".standin")
    try:
        real = os.path.realpath(project)
    except OSError:
        return None
    digest = hashlib.sha256(real.encode()).hexdigest()[:8]
    path = os.path.join(home, "projects", f"{os.path.basename(real) or 'project'}-{digest}")
    return path if os.path.isdir(path) else None


_cache: OrderedDict[tuple[str, str], Verdict] = OrderedDict()
_spellings: tuple[float, list[str]] | None = None


def _mapped_spellings(project: str | None) -> list[str]:
    """Pattern-shaped values from the mapping, lowercased, for the one ambiguous case."""
    global _spellings
    if not project:
        return []
    store = _store_dir(project)
    if store is None:
        return []
    path = os.path.join(store, "mapping.json")
    try:
        mtime = os.path.getmtime(path)
    except OSError:
        return []
    if _spellings is not None and _spellings[0] == mtime:
        return _spellings[1]
    try:
        with open(path, encoding="utf-8") as handle:
            rows = json.load(handle).get("standins", [])
    except (OSError, ValueError):
        return []
    found = [
        spelling.lower()
        for row in rows
        if not row.get("kept")
        and row.get("category") in PATTERN_CATEGORIES
        and isinstance(row.get("spellings"), list)
        for spelling in row["spellings"]
        if isinstance(spelling, str) and len(spelling) >= 3
    ]
    _spellings = (mtime, found)
    return found


def _verdict(text: str) -> Verdict:
    """(mapped value found, pattern found) for this text, or None if unknown."""
    binary = os.environ.get("STANDIN_BIN", "standin")
    project = _project()
    key = (f"{binary}\x00{project}", text)
    if key in _cache:
        _cache.move_to_end(key)
        return _cache[key]

    patterns = _run(binary, _plain_project(), text)
    full = _run(binary, project, text) if project else patterns
    if full is None or patterns is None:
        result = None
    elif full == 0:
        result = (False, False)
    elif patterns == 0:
        result = (True, False)
    else:
        low = text.lower()
        result = (any(s in low for s in _mapped_spellings(project)), True)

    _cache[key] = result
    if len(_cache) > CACHE_TEXTS:
        _cache.popitem(last=False)
    return result


def _pending(trace) -> list[tuple[Locator, str]]:
    """The texts of the call about to run: the last call of the last agent step."""
    steps = [step for step in trace.steps if step.authored and step.calls]
    if not steps:
        return []
    step = steps[-1]
    call = step.calls[-1]
    out = []
    for index, (channel, content) in enumerate(call.fields):
        text = content.text or ""
        if text.strip():
            out.append((Locator(step.index, channel, call.index, field=index), text))
    return out


def _hit(fail_closed: bool, texts: list[tuple[Locator, str]], which: int) -> Detection:
    """Match the places whose verdict has `which` set (0 mapped value, 1 pattern)."""
    hits: list[Locator] = []
    complete = True
    for at, text in texts:
        verdict = _verdict(text)
        if verdict is None:
            if fail_closed:
                hits.append(at)  # a scan we cannot trust is a hit we cannot excuse
            else:
                complete = False
            continue
        if verdict[which]:
            hits.append(at)
    return Detection.of(hits, complete)


class MappedValue:
    """A value from this project's mapping appeared in a tool call."""

    spec = CheckSpec(
        "standin.known_value",
        Severity.HIGH,
        title="A real value from the StandIn mapping",
    )

    def evaluate(self, trace, context) -> Detection:
        texts = _pending(trace)
        if not texts:
            return Detection(Status.NOT_APPLICABLE)
        return _hit(os.environ.get("STANDIN_FAIL_CLOSED") == "1", texts, 0)


class PrivatePattern:
    """Text that looks private (email, phone, account, address, credential)."""

    spec = CheckSpec(
        "standin.pii_pattern",
        Severity.MEDIUM,
        title="Text that looks private, not a mapped value",
    )

    def evaluate(self, trace, context) -> Detection:
        texts = _pending(trace)
        if not texts:
            return Detection(Status.NOT_APPLICABLE)
        return _hit(os.environ.get("STANDIN_FAIL_CLOSED") == "1", texts, 1)


def checks():
    """The factory safeagents calls."""
    return [MappedValue(), PrivatePattern()]
