package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyIsolatedAndCleaned(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("TMP", base)
	t.Setenv("TEMP", base)
	var out, errOut bytes.Buffer
	env := Env{Stdout: &out, Stderr: &errOut, Getenv: func(string) string {
		t.Fatal("verify consulted the caller's environment")
		return ""
	}}
	if code := Run([]string{"verify"}, env); code != ExitOK {
		t.Fatalf("verify code %d: %s", code, errOut.String())
	}
	if strings.Count(out.String(), "PASS:") != 7 || !strings.Contains(out.String(), "invented files only") || !strings.Contains(out.String(), "mapping is secret") {
		t.Fatalf("missing report: %s", out.String())
	}
	for _, value := range []string{"Zelda", "zelda@", verifySecret, base, "[PERSON_1]"} {
		if strings.Contains(out.String()+errOut.String(), value) {
			t.Fatalf("report exposed fixture details: %q", value)
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatalf("test folder not cleaned: %v %v", entries, err)
	}
}

func TestVerifyRejectsProjectAndFilesWithoutReading(t *testing.T) {
	for _, args := range [][]string{{"--project", "private-project"}, {"--private=private-store"}, {"raw/file.csv"}, {"--help", "extra"}} {
		var out, errOut bytes.Buffer
		input := &countReads{}
		code := Run(append([]string{"verify"}, args...), Env{Stdin: input, Stdout: &out, Stderr: &errOut, Getenv: func(string) string {
			t.Fatal("invalid verify consulted the caller's environment")
			return ""
		}})
		if code != ExitRefused || input.reads != 0 || out.Len() != 0 || !strings.Contains(errOut.String(), "takes no files or options") {
			t.Fatalf("bad arguments mishandled: %d %s", code, errOut.String())
		}
	}
}

func TestVerifyOutputFailureRefuses(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("TMP", base)
	t.Setenv("TEMP", base)
	for _, short := range []bool{false, true} {
		var errOut bytes.Buffer
		code := Run([]string{"verify"}, Env{Stdout: brokenOutput{short: short}, Stderr: &errOut})
		if code != ExitRefused || strings.Contains(errOut.String(), "Zelda Quorn") {
			t.Fatalf("broken output mishandled: %d %s", code, errOut.String())
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatalf("broken output left test data: %v %v", entries, err)
	}
}

func TestVerifySetupFailureIsSafe(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("invented sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	steps, err := verifyIn(file)
	if err == nil || err.Error() != "folder setup" || len(steps) != 0 {
		t.Fatalf("setup failure not sanitized: %v %v", steps, err)
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != "invented sentinel" {
		t.Fatal("setup failure changed existing file")
	}
}
