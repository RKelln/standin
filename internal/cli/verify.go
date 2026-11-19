package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/RKelln/standin/internal/config"
	"github.com/RKelln/standin/internal/hook"
)

// These are invented values, never taken from a user's files.
const verifySecret = "demo-verify-key-4821"
const verifyCSV = "Customer,Email,Notes\nZelda Quorn,zelda@example.invalid,Zelda Quorn called SERVICE_API_KEY=" + verifySecret + "\n"
const verifyConfig = `{"version":1,"files":[{"match":"raw/records.csv","columns":{"Customer":{"action":"tokenize","category":"PERSON"},"Email":{"action":"tokenize","category":"EMAIL"},"Notes":{"action":"scan"}}}]}`

// verify is direct so project flags cannot make it touch a user's private store.
// Run's output monitor still turns broken or short writes into exit 2.
func runVerify(args []string, _ io.Reader, stdout, stderr io.Writer) (code int) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = fmt.Fprintln(stdout, "Usage: standin verify\nTest invented files in a temporary folder. No network or setup needed.")
		return ExitOK
	}
	if len(args) != 0 {
		_, _ = fmt.Fprintln(stderr, "Stopped: verify takes no files or options. Run standin verify.")
		return ExitRefused
	}
	root, err := os.MkdirTemp("", "standin-verify-")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Stopped: I could not make a temporary folder for the test.")
		return ExitRefused
	}
	defer func() {
		if os.RemoveAll(root) != nil {
			_, _ = fmt.Fprintln(stderr, "Stopped: I could not remove the temporary test folder. It holds invented data only.")
			code = ExitRefused
		}
	}()
	steps, err := verifyIn(root)
	if err != nil {
		// No nested error/captured output is exposed: it can contain the mapping.
		_, _ = fmt.Fprintln(stderr, "Stopped: the invented-file test failed at "+err.Error()+".")
		return ExitRefused
	}
	for _, step := range steps {
		_, _ = fmt.Fprintln(stdout, "PASS: "+step)
	}
	_, _ = fmt.Fprintln(stdout, "Passed on invented files only. This does not test your files or capture provider traffic.")
	_, _ = fmt.Fprintln(stdout, "The mapping is secret. Never give your real mapping to an AI.")
	return ExitOK
}

// verifyIn only accesses children of the fresh root made by runVerify. A private
// folder beside the project keeps the normal private-store boundary intact.
func verifyIn(root string) ([]string, error) {
	project := filepath.Join(root, "sample")
	private := filepath.Join(root, "private")
	stop := func(step string) ([]string, error) { return nil, fmt.Errorf("%s", step) }
	if os.MkdirAll(filepath.Join(project, "raw"), 0o700) != nil {
		return stop("folder setup")
	}
	for name, value := range map[string]string{"raw/records.csv": verifyCSV, "standin.config.json": verifyConfig} {
		if os.WriteFile(filepath.Join(project, filepath.FromSlash(name)), []byte(value), 0o600) != nil {
			return stop("file setup")
		}
	}
	var captured bytes.Buffer
	run := func(args ...string) int {
		return Run(append(args, "--project", project, "--private", private), Env{
			Stdin: strings.NewReader(""), Stdout: &captured, Stderr: &captured,
			Getenv: func(string) string { return "" },
		})
	}
	read := func(name string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(name)))
		return string(b), err == nil
	}
	clean := func(text string) bool {
		for _, value := range []string{"Zelda Quorn", "zelda@example.invalid", verifySecret} {
			if strings.Contains(strings.ToLower(text), strings.ToLower(value)) {
				return false
			}
		}
		return true
	}
	if run("shape") != ExitOK {
		return stop("shape")
	}
	shape, ok := read("shape/records.csv.shape.md")
	if !ok || !clean(shape) || !strings.Contains(shape, "Customer") {
		return stop("shape output")
	}
	if run("scrub") != ExitRefused {
		return stop("approval refusal")
	}
	for _, name := range []string{filepath.Join(project, "scrubbed", "records.csv"), filepath.Join(private, "mapping.json")} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			return stop("approval output boundary")
		}
	}
	// Approval is for the fixed synthetic config only; no person or real project
	// is approved by this fixture test.
	if run("approve-columns", config.HashBytes([]byte(verifyConfig))) != ExitOK || run("scrub") != ExitOK {
		return stop("scrub")
	}
	scrubbed, ok := read("scrubbed/records.csv")
	if !ok || !clean(scrubbed) || scrubbed != "Customer,Email,Notes\n[PERSON_1],[EMAIL_1],[PERSON_1] called SERVICE_API_KEY=[VALUE_1]\n" {
		return stop("scrubbed output")
	}
	if run("check", "scrubbed/records.csv") != ExitOK || run("check", "raw/records.csv") != ExitWarn {
		return stop("known-value check")
	}
	if run("restore", "scrubbed/records.csv") != ExitOK {
		return stop("restore")
	}
	restored, ok := read("restored/records.csv")
	if !ok || restored != verifyCSV {
		return stop("restore output")
	}
	guard := hook.Guard{Project: project, Store: private, Home: private}
	// Repeat after restore: restoring values must not make restored/ or the
	// mapping a safe place for the next read.
	for pass := 0; pass < 2; pass++ {
		for path, want := range map[string]hook.Zone{
			filepath.Join(project, "raw", "records.csv"):      hook.ZoneRaw,
			filepath.Join(project, "restored", "records.csv"): hook.ZoneRestored,
			filepath.Join(private, "mapping.json"):            hook.ZoneStore,
		} {
			if guard.ZoneOf(path, project) != want {
				return stop("private path guard")
			}
		}
	}
	if !clean(captured.String()) {
		return stop("command messages")
	}
	return []string{"shape hides planted values", "unapproved sharing writes no data", "scrub replaces planted values", "check finds the raw values", "restore puts the values back", "private path guard stays closed after restore", "command messages hide planted values"}, nil
}
