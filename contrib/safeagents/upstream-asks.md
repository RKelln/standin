# What safeagents would need to change

Notes for later, written 2026-11-30 against `huggingface/safeagents` `main` @ `f065b80`.
These are the changes that would make the Standin plugin (and a privacy net in general)
more than what it is today: a check on the arguments of the one tool call about to run.

Read with `contrib/safeagents/README.md`, which lists what the plugin does now, and
`PLAN.md`, which is the work that needs none of this.

The short version: safeagents judges exactly one object, the pending tool call, and its
only action on a finding is to replace the call with a notice. Everything else in the
stream is read for context and never acted on. The first five asks change what it looks at
or what it can do with a finding; the last two are hygiene for shipping this to people who
are not us.

Ranked by what it buys Standin per unit of change.

## 1. Let findings on the assistant's message and on tool results count

**What it buys.** Today an assistant message that writes out a real value is invisible.
So is a tool result that drops one into the context. Both then travel to the screen, the
journal and the next request. This is the largest uncovered surface for a privacy net, and
the detectors for both already exist upstream in atif-scan (the `MESSAGE` and
`OBSERVATION` channels).

**Why it is invisible.** `Scanner.signals()` keeps a finding only when its evidence sits on
the last step's last call (`scan.py:236–239`, the `on_pending_call` test). A detector can fire
on a message or an observation and its result is thrown away. Nothing in the plugin can
change that.

**The change.** A policy for which channels may produce a signal, defaulting to today's
behaviour. Start report-only: a message or observation finding writes a journal entry and a
`WARN` line, and blocks nothing. Blocking prose is a different problem (see 5), because
there is no call to drop.

**What we would accept as the minimum.** `--signals-from call|call,message|all`, with
`call` the default, and report-only for anything that is not a call.

**Cost.** Small: one filter, one flag, one test. The policy question is bigger than the
code: a person reading their own transcript should not see a block notice where a sentence
was, so a message finding has to be a warning, never a rewrite, until 5 exists.

## 2. Judge the calls in a response together

**What it buys.** Closes the split leak: one call writes half a value, the next appends the
other half. Neither call holds a full value, and today neither is blocked, because the
review of call *n* only counts findings on call *n*.

**Where.** `Guard.review()` appends each call as it completes and re-scans; `signals()`
then keeps only `last_call`. Every call in the batch is already in the trace, so the
information is there.

**The change.** A mode that scans once after the last call of a response and attributes
findings per call, or keeps a small state across the batch. The first is cheaper and enough
for a response-sized batch.

**Caveat worth stating in the issue.** A per-response scan cannot see a split across two
*responses*. That needs memory of what the last N calls wrote, which is a bigger feature and
probably not worth asking for; say so rather than let the ask look like it closes the hole.

## 3. Keep host provenance apart: what the user wrote is not what a page said

**What it buys.** The host rule is the one check that bears on the lethal trifecta, and it
currently treats the whole request as one bag of text with the assistant's turns removed
(`policy.py:145–156`: `self.context = json.dumps(request minus assistant turns)`). Tool
results stay in that bag, so a page the agent just fetched can name `evil.example.com` and
the next call to it passes as "mentioned".

That is the injection path in one sentence: the attacker writes the conversation it needs.

**Why they left it that way.** `loaded_tools()` has to read tool output to see tools that
ToolSearch loaded, and they did restrict *that* to results of the searcher calls. Hosts were
not given the same treatment.

**The change.** Sources for a host, in order: the user's messages; the declared tools and
the system prompt; and only then, optionally, tool results behind a flag. Default to the
first two. A host that appears only in a fetched page should not be sourced.

**Cost.** Moderate, and it will break real flows (an agent told to "post to the URL in this
file" reads the URL from a tool result). That is why it is a flag with a loud default, and
why the issue should say what it gives up.

## 4. A request-side hook, for the prompt

**What it buys.** Standin's prompt guard: the person pastes a real value into the chat box,
and it should not go to the provider. safeagents is the only place a harness with no hooks
has to sit, and it forwards requests untouched today.

**The change.** A detector run over the last user message before the request is forwarded,
with two possible answers: refuse the request, or rewrite the span. For a privacy tool,
refusing is right. Silent editing of a person's own words is worse than an error, and the
harness will show the error.

**Cost.** Moderate. New hook point, a policy for what a refused request looks like on the
wire (a 4xx the harness will render as a provider error), and care with streamed requests.

## 5. Span rewriting, which is the real prize and the real cost

**What it buys.** The version of this that needs no hooks and no scrubbed files: the proxy
holds the response text, finds a mapped value, and writes the stand-in in its place before
the harness sees it. The model's own output then never carries a real value outward, and the
next request never replays one. This is the only change here that removes a failure mode
instead of reporting it.

**Why the plugin contract cannot do it.** A detector returns a `Detection`, whose evidence is
`Locator`s including character spans (`Locator` is in atif-scan's `data/model.py`, `Detection`
in `checks.py`). The proxy ignores spans:
`rewrite.py` only replaces whole tool-call blocks with `Blocked.notice()`. There is no replacer.

**The change.** An optional replacer on a detector: `replace(span, surface) -> str`, used only
for report channels, with the proxy applying it to the response body.

**The streaming problem, stated honestly.** Text is forwarded as it arrives, which is why
streaming adds no latency today. To rewrite a span you must hold text until you know the span
is complete. For known values that is bounded by the longest mapped value (a tail buffer of,
say, 200 characters), not the whole message, so the cost is a fixed streaming delay, not a
defeat of streaming. For generic patterns it is unbounded, which is an argument for keeping
the replacer to exact known values. Either way this is the item that needs a design
discussion, not a patch.

**What we should not ask for.** A general transform hook that can rewrite anything. That is a
framework with an arbitrary code path in the response, a supply-chain surface, and a latency
contract nobody can state. A bounded span replacer for known values is the ask.

## 6. Journal policy for arguments

**What it buys.** The journal stores raw arguments (`guard.py:143–163`). For the plugin this
means `~/.safeagents/calls.jsonl` becomes a second copy of whatever private value the model
emitted. That is acceptable for us and not acceptable to hand to a small business.

**The change.** `--journal-args full|hash|none`, default `full` (today's behaviour). `hash`
keeps a SHA-256 of the arguments so two occurrences can be matched without the value.

**Cost.** Trivial. Worth asking for before the plugin is offered to anyone outside this
machine, and worth carrying as a fork patch if they decline.

## 7. Plugin loading and lifecycle hygiene

- **Register the module in `sys.modules` before `exec_module`** (upstream issue #44, filed by
  Ryan 2026-11-30; any plugin that starts with `from __future__ import annotations` cannot use
  a dataclass today). Two lines.
- **A per-detector timeout.** atif-scan runs off the event loop (PR #35), so a slow plugin
  no longer stalls other requests, but the request that owns the scan waits for it. Our
  plugin shells out to a binary; a hung check should be bounded by the proxy, not only by
  the plugin's own `subprocess` timeout.
- **A generic notice option.** The notice carries the check id (`atif-scan: standin.known_value
  (high)`), which tells the model which policy fired. For a privacy net that is a membership
  oracle. A `--generic-notices` flag that emits one opaque reason for every block would close
  it, at the cost of the person running the proxy being able to tell what happened from the
  notice alone (the journal still knows).

## What we do not ask them for

- **To become a privacy tool.** The project's scope is agent action safety; a provider-side
  PII product is somebody else's shape (PrivAiTe is closer, and Standin's own source review
  says where that goes wrong). Ask for generic hooks, not for the feature.
- **Responses-API support as *our* ask.** They already have it: issue #28, filed by the
  maintainer, with the reproduction table. We should track it rather than duplicate it, and
  until it lands, a harness on the Responses API is unguarded and silent.
- **A fork.** Their repository moves fast (43 issues and PRs in a month) and is one person.
  Every ask above is small enough to send upstream; a fork would be the rebase burden without
  the argument.

## Ours, not theirs

- **`standin standins`**: list this project's labels, never the values. The plugin needs
  them for the invented-label check, and today it gets the mapping by rebuilding the
  private folder name (`sha256(realpath)[:8]`, copied from `internal/store/store.go`). If
  that scheme moves, the plugin degrades to patterns only and a mapped email stops
  blocking, silently. A label list is the smallest surface that fixes it.
- **Not** a `check --machine` that reports the class. That was my first instinct and it is
  wrong: outside a terminal `check` deliberately prints one line, "so the answer cannot be
  used to test guesses about real values" (`internal/cli/restore.go:217–227`). The plugin's
  two passes exist to learn the difference without the CLI giving that oracle to any
  caller. The ~8 ms is the price of the property, not waste to be optimised away.

What is buildable now, without any of the asks below: `PLAN.md`.

## If and when we pick this up

Order by what it unblocks, not by cost: 1 and 2 are one sitting each and together they turn
the plugin from an egress net into a leak detector. 6 and 7 are trivial and should ride the
first issue. 3 needs a decision from us about what we give up. 4 and 5 are features with a
design argument, and 5 is the one worth writing up properly before any code, because the
streaming contract is where it will be judged.
