package hook

import (
	"path/filepath"
	"strings"
	"testing"
)

// A previous successful read must not grant access to a restored answer on a
// later turn. This checks the hook boundary; it does not claim to capture what
// an actual provider receives or stop arbitrary scripts.
func TestBorrowLaterTurnRestoredReadsStayBlocked(t *testing.T) {
	f := setup(t)
	args := []string{"claude", "PreToolUse", "--project", f.project}
	check := func(tool string, input map[string]any, want int) {
		t.Helper()
		r := run(args, hookJSON("PreToolUse", f.project, tool, input, nil))
		if r.code != want {
			t.Fatalf("%s returned %d, want %d: %s", tool, r.code, want, r.stderr)
		}
		for _, value := range secretValues {
			if strings.Contains(r.stdout+r.stderr, value) {
				t.Fatalf("%s printed a planted private value", tool)
			}
		}
	}
	check("Read", map[string]any{"file_path": "scrubbed/fresh.csv"}, 0)
	write(t, filepath.Join(f.project, "restored", "answer.md"), "Zelda Quixote owes 10.00\n")
	check("Read", map[string]any{"file_path": "restored/answer.md"}, 2)
	check("Bash", map[string]any{"command": "cat restored/answer.md"}, 2)
	check("mcp__files__read", map[string]any{"path": "restored/answer.md"}, 2)
	check("Read", map[string]any{"file_path": "scrubbed/fresh.csv"}, 0)
	// A newly added tool still refuses even when it names an allowed folder.
	check("FutureFileTool", map[string]any{"path": "scrubbed/fresh.csv"}, 2)
}

// A complete credential span can take precedence during replacement without
// hiding a known substring from the after-tool warning. A pattern-only warning
// would be filtered out by knownOnly, so exercise the actual event handler.
func TestBorrowCredentialOverlapKeepsKnownValueWarning(t *testing.T) {
	f := setup(t)
	const credential = "prefix-zq@example.test-suffix"
	input := hookJSON("PostToolUse", f.project, "Bash", map[string]any{"command": "diagnose"},
		map[string]any{"tool_response": map[string]any{"stdout": `password="` + credential + `"`}})
	r := run([]string{"claude", "PostToolUse", "--project", f.project}, input)
	if r.code != 0 || !strings.Contains(r.stdout, "additionalContext") {
		t.Fatalf("credential match hid known-value warning: status %d, stdout %s, stderr %s", r.code, r.stdout, r.stderr)
	}
	for _, value := range append([]string{credential, "[EMAIL_1]"}, secretValues...) {
		if strings.Contains(r.stdout+r.stderr, value) {
			t.Fatal("warning printed a planted value or its stand-in")
		}
	}
}
