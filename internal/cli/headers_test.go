package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// All names are invented. "Zelda Quorn" is a column header that looks like a
// person's name; the long question header is a label.
const formCSV = "Zelda Quorn,Which topics interest you most? (Choose all that apply),Team\n" +
	"yes,Maps and Transit,Blue\n" +
	"no,Housing,Red\n"

func TestLongHeaderShownAndShortHeaderHidden(t *testing.T) {
	p := newTP(t)
	p.write("raw/form.csv", formCSV)
	r := p.run("", false, "shape")
	if r.code == 2 {
		t.Fatalf("shape: %+v", r)
	}
	sh := p.read("shape/form.csv.shape.md")
	if !strings.Contains(sh, "Which topics interest you most? (Choose all that apply)") {
		t.Errorf("the long header should be visible:\n%s", sh)
	}
	if strings.Contains(sh, "Zelda Quorn") || !strings.Contains(sh, "[COLUMN_1]") {
		t.Errorf("the short name-like header should be hidden:\n%s", sh)
	}
	if !strings.Contains(r.stderr, "standin headers") {
		t.Errorf("shape should point to `standin headers`: %s", r.stderr)
	}
}

func TestHeadersCommandReleases(t *testing.T) {
	p := newTP(t)
	p.write("raw/form.csv", formCSV)
	p.run("", false, "shape")
	// An AI (no terminal) cannot run it.
	if r := p.run("\n", false, "headers"); r.code != 2 || strings.Contains(r.stdout+r.stderr, "Zelda") {
		t.Fatalf("headers ran without a terminal: %+v", r)
	}
	// "no" releases nothing.
	if r := p.run("no\n", true, "headers"); r.code != 2 {
		t.Fatalf("no should stop: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(p.privDir(), "headers.json")); !os.IsNotExist(err) {
		t.Fatal("no saved a release")
	}
	// A bad number releases nothing.
	if r := p.run("7\n", true, "headers"); r.code != 2 {
		t.Fatalf("bad number should stop: %+v", r)
	}
	// Enter releases all, and shows the header on the person's screen.
	r := p.run("\n", true, "headers")
	if r.code != 0 || !strings.Contains(r.stdout, "Zelda Quorn") {
		t.Fatalf("headers: %+v", r)
	}
	if r := p.run("", false, "shape"); r.code == 2 {
		t.Fatalf("shape after release: %+v", r)
	}
	sh := p.read("shape/form.csv.shape.md")
	if !strings.Contains(sh, "`Zelda Quorn`") || strings.Contains(sh, "[COLUMN_1]") {
		t.Errorf("released header should be visible:\n%s", sh)
	}
	// Scrub keeps the released header as written.
	p.write("standin.config.json", `{"version": 1, "files": [{"match": "raw/form.csv", "columns": {
 "Zelda Quorn": {"action": "tokenize", "category": "VALUE", "reason": "answers"},
 "Team": {"action": "tokenize", "category": "VALUE", "reason": "x"}}}]}`)
	if r := p.run("", false, "scrub"); r.code == 2 {
		t.Fatalf("scrub: %+v", r)
	}
	if out := p.read("scrubbed/form.csv"); !strings.HasPrefix(out, "Zelda Quorn,") {
		t.Errorf("scrubbed header: %s", out)
	}
}

func TestHeadersKeepSomeHidden(t *testing.T) {
	p := newTP(t)
	p.write("raw/form.csv", "Zelda Quorn,Sean O'Brien,Team\na,b,c\n")
	p.run("", false, "shape")
	if r := p.run("1\n", true, "headers"); r.code != 0 {
		t.Fatalf("headers: %+v", r)
	}
	p.run("", false, "shape")
	sh := p.read("shape/form.csv.shape.md")
	if !strings.Contains(sh, "`Sean O'Brien`") || strings.Contains(sh, "Zelda Quorn") {
		t.Errorf("only the second header should be released:\n%s", sh)
	}
}

func TestWrapCell(t *testing.T) {
	got := wrapCell("If you have teammates you'd like to work with, please list their names.", 30)
	for _, l := range got {
		if len([]rune(l)) > 30 {
			t.Errorf("line too long: %q", l)
		}
	}
	if strings.Join(got, " ") != "If you have teammates you'd like to work with, please list their names." {
		t.Errorf("words changed: %q", got)
	}
	if got := wrapCell("", 10); len(got) != 1 {
		t.Errorf("empty cell: %q", got)
	}
	if got := wrapCell("abcdefghijklmnop", 10); len(got) != 2 || got[0] != "abcdefghij" {
		t.Errorf("long word: %q", got)
	}
}
