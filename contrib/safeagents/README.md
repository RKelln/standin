# A safeagents plugin for Standin

safeagents is a local proxy that sits between an agent and its model server. It
holds each tool call the model asks for, checks it, and then either lets it run
or replaces it with one line of text, so the agent runs nothing.

This plugin adds Standin's scan to that check. It lets a harness with no hooks of
its own (Hermes, OpenCode, Pi, Codex CLI, and others) use the same net over what
the agent sends.

**Status: tested with invented files and a fake model server. Not used in a real
session. This covers half of what the Claude Code hooks do; see "What it stops"
below.**

## What it checks

Two checks, because two kinds of hit mean different things:

- **A real value from this project's mapping** (`standin.known_value`, high). The
  call is blocked. Scrub exists so this cannot happen; a hit means the agent
  reached a real value another way, or the person pasted one in.
- **Text that looks private but is not a mapped value** (`standin.pii_pattern`,
  medium). An email, handle, phone, account number, address or credential. This
  warns by default, since an example address in a note is not a leak.

safeagents blocks at `--block-severity high` unless you change it. It keeps calls
that were not simply passed in a journal, and `safeagents inspect` shows them.

## Run it

```sh
# the proxy, told which project's mapping to use
STANDIN_PROJECT=/path/to/project STANDIN_BIN=/path/to/standin \
  safeagents https://api.anthropic.com --plugin /path/to/standin_safeagents.py:checks

# then a harness, pointed at the proxy
ANTHROPIC_BASE_URL=http://127.0.0.1:8787 claude
```

The plugin reads three settings: `STANDIN_BIN` (default `standin` on PATH),
`STANDIN_PROJECT` (default: the nearest folder above the proxy that holds
`standin.config.json`), and `STANDIN_FAIL_CLOSED=1` (a scan that fails becomes a
block; by default it is logged and the call goes through).

## What it stops, and what it does not

It sees the text the AI wrote into the call. So:

- It stops a call that **sends** a real value: a shell command, a file write, an
  email body, a URL.
- It does not stop a call that **reads** one. `cat raw/invoices.csv` holds no
  value in its text, so it passes. The Claude Code hooks block on the path; this
  does not.
- It has no after-call check on what came back, and no prompt guard.

Use it where the hooks cannot run. Where they can, it is not needed.

Two more things to know before you turn it on:

- **Do not configure a judge model on the same proxy.** The judge reads the raw
  call, so a real value would go to a third party. Without a judge, everything
  stays on this computer.
- **The safeagents journal holds the raw arguments** of every call it flags
  (`~/.safeagents/calls.jsonl`). It is readable by you only, and it is a second
  copy of anything private the AI wrote. Do not publish it.

## How the two kinds are told apart

`standin check` outside a terminal says only that it found something. It never
names the value, the line or the stand-in, so an AI cannot use it to test guesses.
To keep that, the plugin runs the scan twice: once against the project, and once
against an empty folder with no mapping. A hit that only the first run sees is a
mapped value.

One case cannot be settled that way: a mapped value that is also a pattern, such
as an email address. For that, the plugin looks for the spelling in the mapping.
It reads only the rows a pattern pass could also find (emails, phones, accounts,
addresses, credentials), never names, and the lookup can only raise a verdict,
never invent one.

Blocking a call is still a yes or no answer to the AI about a value it guessed.
The notice names the check, never the value:

```
[safeagents] blocked call to `Bash`: atif-scan: standin.known_value (high)
```

## Cost

A short call is about 4 ms of `standin check`; the pair of scans is about 8 ms. A
20 KB payload is about 14 ms and 28 ms. The last eight texts are remembered, so a
repeated call costs nothing.

## Check it yourself

```sh
STANDIN_BIN=/path/to/standin /path/to/safeagents/python contrib/safeagents/selftest.py
STANDIN_BIN=/path/to/standin /path/to/safeagents/python contrib/safeagents/bench.py
```

`selftest.py` builds a throwaway project with invented values, runs seven calls
through safeagents' own scanner (five inside the project, two with no project),
and exits 0 when every result matches. `bench.py` prints the timings above.

`fake_model.py` is a canned model server for an end to end check. It answers every
request with one `Bash` call that carries a mapped name, and it talks only to
127.0.0.1. Start it on port 18082, point a proxy at it, and send one request.

CI does not run any of this. It needs a Python with safeagents installed, and the
standin program beside it.

`PLAN.md` is the next piece of work here, and `upstream-asks.md` lists what safeagents
would need to change for this to cover the assistant's own text and tool results, or to
rewrite a value instead of only blocking a call. Neither is built.

MIT licence, like the rest of Standin.
