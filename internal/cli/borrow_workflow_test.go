package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/RKelln/standin/internal/config"
)

// These are planted credentials, never working accounts or keys. Exercise the
// public command path, including mapping saves and reloads, rather than only
// checking the pattern finder in memory.
func TestBorrowApprovedCredentialScanRoundTrip(t *testing.T) {
	p := newTP(t)
	const email = "invented.person@example.invalid"
	const key = "invented-key-4821"
	const password = email + "+tail-4821"
	rows := []map[string]string{{
		"Email": email,
		"Notes": `SERVICE_API_KEY="` + key + `" password="` + password + `"`,
	}}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	p.write("raw/records.json", string(raw))
	const rules = `{"version":1,"files":[{"match":"raw/*.json","columns":{"Email":{"action":"tokenize","category":"EMAIL"},"Notes":{"action":"scan"}}}]}`
	p.write("standin.config.json", rules)
	assertSafe := func(stage string, r res, want int) {
		t.Helper()
		if r.code != want {
			t.Fatalf("%s: status %d, want %d; %s", stage, r.code, want, r.stderr)
		}
		for _, value := range []string{email, key, password} {
			if strings.Contains(r.stdout+r.stderr, value) {
				t.Fatalf("%s printed a planted private value", stage)
			}
		}
	}
	assertSafe("unapproved scrub", p.run("", false, "scrub"), ExitRefused)
	if p.exists("scrubbed") {
		t.Fatal("unapproved scan wrote output")
	}
	assertSafe("approve", p.run("", false, "approve-columns", config.HashBytes([]byte(rules))), ExitOK)
	assertSafe("scrub", p.run("", false, "scrub"), ExitOK)
	first := p.read("scrubbed/records.json")
	for _, value := range []string{email, key, password, "tail-4821"} {
		if strings.Contains(first, value) {
			t.Fatal("scrubbed JSON retained all or part of a planted credential")
		}
	}
	assertSafe("check scrubbed", p.run("", false, "check", "scrubbed/records.json"), ExitOK)
	// Each Run starts a fresh command context and reloads the saved mapping.
	// Bare repeats have no assignment context for the credential detector.
	for _, value := range []string{key, password} {
		assertSafe("check bare repeat", p.run(value, false, "check", "-"), ExitWarn)
	}
	assertSafe("second scrub", p.run("", false, "scrub"), ExitOK)
	if got := p.read("scrubbed/records.json"); got != first {
		t.Fatal("a second scrub changed the stand-ins")
	}
	assertSafe("restore", p.run("", false, "restore", "scrubbed/records.json"), ExitOK)
	var restored []map[string]string
	if err := json.Unmarshal([]byte(p.read("restored/records.json")), &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored) != 1 || restored[0]["Email"] != rows[0]["Email"] || restored[0]["Notes"] != rows[0]["Notes"] {
		t.Fatal("restore did not reproduce the planted field values")
	}
}
