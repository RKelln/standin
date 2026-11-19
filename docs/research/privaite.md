# PrivAiTe: adopt ideas, refer some users, keep Standin

Research date: 2026-11-08. Reviewed upstream commit
[`0a2671d560921e1c8a99778044e72d1ad2487b0a`](https://github.com/crp4222/PrivAiTe/commit/0a2671d560921e1c8a99778044e72d1ad2487b0a),
committed 2026-11-06; package version 0.8.1. The repository page showed 63 stars.
Stars are context, not evidence of safety.

Plan for this review: check upstream docs and selected source; compare them with
Standin's current contract and checks; record what to adopt and when to refer people.
This is a source review, not an installed trial, security audit or new benchmark.
No upstream code or model was added to Standin.

Implementation follow-up: decisions 94–95 add `standin verify`, selected
independent Go credential rules and workflow regressions. The recommendations
below describe the original review; the implementation status at the end
records what was taken up.

## Recommendation

Keep Standin's small, offline program and approved-file workflow. Recommend
PrivAiTe to developers who want automatic filtering of traffic from an agent to
its AI provider, can run its dependencies, and accept detection misses. Do not
send all Standin users there: it solves a different problem.

Standin's useful distinction is control over what may be shared, especially
whole columns in business records. A new or unusual value in a tokenized column
is replaced without needing a name detector to recognize it. PrivAiTe removes
what its detectors recognize in supported request fields. Neither approach makes
the remaining information impossible to trace to a person.

## What the initial description needs to qualify

- **Local detection is not a program with no network access.** The proxy forwards
  requests to a provider. Docker includes the default detection model; Python
  installs may download models on first use. Its own MiniLM model is opt-in;
  the default uses Presidio and an ONNX Privacy Filter model. A provider key is
  not needed for the self-test, and gateway mode relays the agent's existing
  login. A separately supplied API key is not required in every mode.
- **It does not cover everything an agent reads.** Gateway instructions and
  system prompts are not rewritten; neither are tool definitions or JSON keys.
  Binary and opaque content has additional exclusions. Project instructions
  placed in those prompts can reach the provider unchanged. The local agent
  and its transcripts still contain real values.
- **An error stops forwarding; a missed detection does not.** This is the key
  difference between failing closed on processing errors and default-deny
  sharing rules. An unfamiliar value can pass through successfully.
- **Secrets are deliberately not restored in shipped configs.** Personal data
  generally uses reversible labels; secrets are redacted and card numbers masked.
  This is a per-type policy, rather than an inherent inability to restore secrets.

Sources: [README](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/README.md),
[gateway coverage](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/docs/gateway.md),
[threat model](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/docs/threat-model.md).

## Source findings worth learning from

The following files were read at the commit above, rather than inferred from
the marketing summary.

1. **Test the actual sharing boundary.**
   [`privaite/verify.py`](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/privaite/verify.py)
   sends planted data directly and through the proxy to a local capture server.
   Its value is measuring the received request, including structured arguments,
   rather than just calling a detector. Standin should borrow this style of
   evidence, using file and hook output as its boundary. Do not copy the local
   HTTP server into Standin: even loopback sockets violate our no-network rule.
   Existing `tools/claude_smoke.sh` checks live hooks; it is not a provider-wire
   capture and must not be described as one. A future standalone self-test can
   use invented files, an isolated private directory and captured output streams,
   with no agent login or runtime download.

2. **Cover the next turn, not only the first.**
   [`gateway/scrub.py`](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/privaite/gateway/scrub.py)
   records a concrete bug: server-tool arguments restored on one turn were sent
   back unfiltered on the next. It now explicitly handles those tool variants.
   Standin should test repeated reads, new tools and restored-file reads as
   separate paths. Our output warning runs after a tool returns; it cannot undo
   an exposure that already happened. Retain the pre-read blocks and the warning
   that hooks are not a security boundary against arbitrary shell scripts.

3. **Credential rules need context and negative examples.**
   [`pii/recognizer_secret.py`](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/privaite/pii/recognizer_secret.py)
   handles environment assignments, authorization headers, URL passwords,
   provider key formats, private-key blocks and command arguments. It also
   avoids shell variable references, help placeholders and ordinary uses of
   words such as “token”. Standin's current `internal/scan/patterns.go` has a
   much smaller password/key rule. A bounded Go implementation of selected
   formats is a useful follow-up, especially for approved `scan` text. It must
   include escaped JSON, line prefixes, overlapping email/secret matches and
   harmless code examples. Do not paste Python regexes into Go: several use
   lookaround that Go's regex engine does not support. Pattern work improves
   coverage; it does not justify calling arbitrary source trees safe to share.

4. **Dependency traffic is part of the promise.**
   [`tests/test_outbound.py`](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/tests/test_outbound.py)
   documents unexpected telemetry, price-table fetches, model-cache lookups and
   suffix-list downloads, and checks mitigations. Some tests deliberately expect
   downloads for missing models. This supports a narrower claim of controlled
   dependency traffic, not a blanket no-network claim. Standin already excludes
   network packages and limits subprocess use in `cmd/standin/main_test.go`.
   Keep those checks. “Zero telemetry” remains upstream's claim; this review did
   not independently capture traffic or test operator overrides.

5. **Safe errors and literal labels matter.**
   [`pii/engine.py`](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/privaite/pii/engine.py)
   strips unexpected exception details because detector errors can contain input
   data. It also reserves existing label strings to prevent accidental restore.
   Standin already refuses stand-in-shaped input and uses strict restore
   (decisions 7–8). Keep those choices; do not adopt fuzzy restore. Error messages
   and reports remain part of the exposure checks, not just scrubbed files.

## What to integrate or copy

| Candidate | Decision | Reason |
|---|---|---|
| Python engine, Docker image or detection model | Do not bundle | Conflicts with one static Go binary, no model downloads and the locked-down laptop target. |
| Proxy mode inside Standin | Do not add | Conflicts with the no-network contract and adds provider protocols, credentials and streaming to maintain. |
| Synthetic boundary self-test | Prioritize as follow-up | Makes a limited, reproducible claim a person can check. Adapt to files and streams. |
| Credential detection cases | Port selected behavior after tests | Useful without a model; review false positives and overlap policy first. |
| Irreversible secret policy | Consider separately | Returning passwords to agent-made output is often unnecessary, but adding a policy changes mapping and restore semantics. No silent change to current round trips. |
| Running both programs | Optional experiment | Standin can prepare files while PrivAiTe filters later provider traffic. Do not share Standin's mapping with the proxy or give the agent raw-folder access. Untested; double replacement may harm usefulness. |

The upstream [BSD-3 licence](https://github.com/crp4222/PrivAiTe/blob/0a2671d560921e1c8a99778044e72d1ad2487b0a/LICENSE)
permits reuse with its notices, disclaimer and no-endorsement condition. If source
is adapted, retain those terms and update `THIRD_PARTY.md`; do not relabel copied
source as solely MIT. Model and dependency licences need their own review.
No copying is needed to use the general test ideas.

## When to point people there

Recommend an evaluation of PrivAiTe for ongoing developer work across arbitrary
files, logs and tool output, when a person prefers automatic detection to
preparing a folder. Explain the excluded request fields and keep the listener
local: upstream documents unauthenticated gateway routes and a default bind to
all network interfaces. Codex support is marked beta.

Recommend Standin for repeatable work on selected records, explicit decisions
about which columns remain real, persistent labels across files and later
restore, or machines that cannot run Docker/Python and models. This is strongest
for tokenized structured fields. Approved `scan` fields and free-text word
checks still depend on detection and can miss identifying details.

Do not compare Standin's published name result with PrivAiTe's overall identifier
result as if they were the same test. They use different tasks, document sets,
labels and masking measures. Upstream's live-agent results include historical
misses and later fixes; a passing planted demo does not establish a general leak
rate. This review did not run either product on a shared evaluation set.

## Implementation follow-up (2026-11-08)

1. Added `standin verify`: isolated invented files through CLI calls and captured
   messages, plus path-guard checks. It does not run a live harness or capture
   provider traffic. CI also runs it from the built static binary.
2. Added selected contextual credential rules and positive/negative tests.
   Workflow regressions cover approved scan, saved-mapping reload, bare repeats,
   stable labels, restore, known-value overlaps and later-turn hook refusals.
   No upstream source was copied. No separate irreversible-secret policy was added.
3. A combined proxy workflow remains optional and untested. Evaluate only if
   users need it; keep it outside the binary and required installation.

Validation here: upstream source/docs inspection and local documentation diff
review only. No Docker run, model inference, live agent session, packet capture,
cross-platform trial or independent accuracy measurement was performed.

Implementation validation (2026-11-08): separate exploration, implementation,
workflow-test and fresh-review agents; review findings fixed before handoff.
`go test ./... -count=1`, `go vet ./...`, and the race detector on the changed
scan/hook/CLI packages passed on Linux. The full race suite also passed before
the final parser edge-case fixes. No-network and subprocess dependency checks
are included in the full suite. `CGO_ENABLED=0` builds passed for Linux, macOS
and Windows, each on amd64 and arm64. The resulting Linux amd64 binary passed
`verify`. Formatting and `git diff --check` passed. Native macOS/Windows runs,
live harness sessions, provider captures and proxy combination tests remain
untested in this follow-up. Detection misses and mapping normalization limits
remain; this work adds no general secret-removal guarantee.
