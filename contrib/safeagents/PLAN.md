# Plan: the safeagents plugin, next piece of work

Written 2026-12-02 against `contrib/safeagents` at `f05a3e4`. For an agent starting
work in this repository. `AGENTS.md` still applies; this file only narrows it.

Read in this order: `contrib/safeagents/README.md` (what exists), this file (what to
build), `contrib/safeagents/upstream-asks.md` (what is out of reach and why).

## The constraint that shapes everything

`huggingface/safeagents` is not ours. Nothing in this plan edits it, vendors it, or
depends on a change landing there. Five of the seven asks in `upstream-asks.md` would
make the plugin cover the assistant's own text, tool results and a rewritten
response; none of them can be assumed, and the plugin must stay correct and useful
if none of them ever ship.

So the work here is: make the plugin depend on Standin in a way that cannot quietly
degrade, and add the one check that is still ours to make.

## Phase 1: close the silent hole, add the invented-label check

Three tasks, each independent enough to land alone. No network, no new dependency,
no change to the plugin's public shape.

### 1.1 `standin standins`: list the labels, never the values

**Why.** The plugin finds the mapping by rebuilding Standin's private folder name
(`contrib/safeagents/standin_safeagents.py:150–159`, the `sha256(realpath)[:8]`
scheme copied from `internal/store/store.go`). If that scheme changes, `_store_dir`
returns nothing, `_mapped_spellings` returns an empty list, and a mapped *email* is
then reported as a pattern: medium severity, which passes by default. The plugin goes
on working and stops blocking one class of leak, with one log line nobody reads. That
is the worst shape a failure can take here.

**What.** A read-only command:

```
standin standins [--project DIR] [--json]
```

It prints the labels this project uses, one per line, or a JSON object
`{"standins": ["PERSON_1", ...]}`. It prints no real value, no category that could
imply one, and no mapping path. With no mapping it fails with the existing
`no-mapping` message. The name is the implementer's to change; these properties are
not.

**Where.** `internal/cli/` alongside `runShow` (which already loads the mapping), a
row in the command table (`internal/cli/cli.go:84–101`), and the `mapping` package is
unchanged. Tests in the same table style as `storage_review_test.go`.

**Acceptance.**

- A project with three labels lists three, and the output contains none of the real
  values in the fixture.
- No mapping: non-zero exit, the `no-mapping` wording.
- `--json` parses, and a test asserts the output never contains a value from the
  fixture.
- `verify` still passes; no network call appears (the repo's existing test covers it).

### 1.2 The plugin asks, and fails loudly

**What.** Replace `_store_dir` and the `mapping.json` read (`:150–196`) with a call to
`standin standins --json --project <project>`. Keep the cache keyed on the binary and
project. If the project resolves but the command fails, log it and treat the label
list as unavailable: with `STANDIN_FAIL_CLOSED=1` a mapped value counts as found (the
conservative answer), and without it, say so in the log rather than degrading quietly.

Keep the property the old code had for a different reason: only the labels are read,
never names or values, so nothing from the mapping reaches the proxy.

**Acceptance.** `selftest.py` still 7/7. A fixture with a moved private folder now
produces a log line naming the cause, and with fail-closed set produces a hit. No
`mapping.json` read remains in the file (`grep -c mapping.json` is 0).

### 1.3 `standin.unknown_standin`: a label the model made up

**What.** A third check, medium severity. A tool call whose text contains something the
label pattern matches (same shape as `mapping.StandinPattern`:
`\[([A-Z]+)_([1-9][0-9]*)\]`) that is not in this project's label list. Today that is caught by `restore`, which refuses unknown labels and says so,
but only after the model has written it into a file and the person has run restore.
Catching it at the call is earlier and cheaper.

Medium, not high: a label from another project, or a label-shaped token in ordinary
text, is not a leak. It should warn, and it should never carry the label's neighbours
from the mapping.

**Acceptance.** Three new selftest cases: an invented label warns; a real label does
not; a label from a different project warns. The existing seven stay green. Bench
change is recorded in the README's cost table if it moves by more than about 2 ms.

## Phase 2 and 3: gated, no code yet

- **Phase 2, a leak detector rather than an egress net.** Needs upstream asks 1 and 2
  (findings on the assistant's message and on tool results may count; a response's
  calls judged together). Until they land, the plugin cannot see either.
- **Phase 3, rewriting the response.** Needs ask 5, and a design write-up first: the
  streaming buffer, and what happens when the model writes a value the mapping does
  not know. That last question is a product decision, not a coding one, because a
  rewrite proxy that meets an unknown value is a value that just left.

## Non-goals, stated so they are not rediscovered

- **Do not "optimise" the two `standin check` passes into one.** The class is hidden
  on purpose: outside a terminal `check` prints one line, "so the answer cannot be
  used to test guesses about real values" (`internal/cli/restore.go:217–227`). The two
  passes are how the plugin learns the difference without the CLI leaking it. A flag
  that reports the class would hand that oracle to any caller; 8 ms is the price of
  not having it.
- **No judge model on this proxy.** The judge reads raw arguments, so a real value
  would go to a third party (`README.md` says this; keep saying it).
- **Never log or return a matched value.** A finding carries a place, not text.
- **Do not add checks that need the network** or a new binary on `PATH`.

## How to verify without a real agent

`selftest.py` drives the plugin through safeagents' own `Scanner`; `fake_model.py` is
a canned upstream for an end-to-end run; `bench.py` reports the cost. All three take
invented data only, which is the repository rule. A run that needs a real model or a
real project does not belong in this repository.
