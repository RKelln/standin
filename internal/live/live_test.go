package live

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/RKelln/standin/internal/mapping"
	"github.com/RKelln/standin/internal/store"
)

// private is a new private folder path with links resolved, as New expects. On
// a Mac the temp folder is a link.
func private(t *testing.T) string {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(tmp, "p")
}

func open(t *testing.T, dir string) *Session {
	t.Helper()
	if err := store.Ensure(dir); err != nil {
		t.Fatal(err)
	}
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ask(t *testing.T, s *Session, q request) response {
	t.Helper()
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := s.Serve(bytes.NewReader(append(b, '\n')), &out); err != nil {
		t.Fatal(err)
	}
	var r response
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// at gives the span of the nth (from 0) word in text, in characters.
func at(text, word string, nth int, cat string) Span {
	from := 0
	for ; nth > 0; nth-- {
		from += strings.Index(text[from:], word) + len(word)
	}
	b := from + strings.Index(text[from:], word)
	a := len([]rune(text[:b]))
	return Span{Start: a, End: a + len([]rune(word)), Category: cat}
}

func TestRoundTripIsExact(t *testing.T) {
	dir := private(t)
	s := open(t, dir)
	text := "🙂 Zoë Quellbrook wrote.\r\nZOË QUELLBROOK called; zoë quellbrook's order."
	spans := []Span{at(text, "Zoë Quellbrook", 0, "PERSON"), at(text, "ZOË QUELLBROOK", 0, "PERSON"), at(text, "zoë quellbrook", 0, "PERSON")}
	r := ask(t, s, request{Op: "swap", Text: text, Spans: spans})
	if r.Error != "" || *r.Text != "🙂 [PERSON_1] wrote.\r\n[PERSONB_1] called; [PERSONC_1]'s order." {
		t.Fatalf("swap: %+v", r)
	}
	// A new run reads the same list from disk.
	again := open(t, dir)
	if back := ask(t, again, request{Op: "restore", Text: *r.Text}); back.Error != "" || *back.Text != text {
		t.Fatalf("restore: %+v", back)
	}
	if r2 := ask(t, again, request{Op: "swap", Text: text, Spans: spans}); *r2.Text != *r.Text {
		t.Fatalf("not the same twice: %q", *r2.Text)
	}
}

func TestNamePartsShareTheNumber(t *testing.T) {
	s := open(t, private(t))
	ask(t, s, request{Op: "swap", Text: "Zelda Quorn", Spans: []Span{{Start: 0, End: 11, Category: "PERSON"}}})
	text := "Zelda Quorn, Zelda, Quorn, Zed, Zeddy"
	part := func(word string, nth int, p string) Span {
		sp := at(text, word, nth, "")
		sp.Standin, sp.Part = "[PERSON_1]", p
		return sp
	}
	r := ask(t, s, request{Op: "swap", Text: text, Spans: []Span{
		at(text, "Zelda Quorn", 0, "PERSON"), part("Zelda", 1, "FIRST"), part("Quorn", 1, "LAST"), part("Zed", 0, "NICK"), part("Zeddy", 0, "NICK")}})
	if r.Error != "" || *r.Text != "[PERSON_1], [FIRST_1], [LAST_1], [NICK_1], [NICKB_1]" {
		t.Fatalf("%+v", r)
	}
	if b := ask(t, s, request{Op: "restore", Text: *r.Text}); *b.Text != text {
		t.Fatalf("%q", *b.Text)
	}
	if p := ask(t, s, request{Op: "people"}).People; len(p) != 1 || p[0].Name != "Zelda Quorn" || len(p[0].Forms) != 4 {
		t.Fatalf("people: %+v", p)
	}
}

func TestForgetTakesValuesOutAndNeverReusesANumber(t *testing.T) {
	dir := private(t)
	s := open(t, dir)
	text := "Zoë Quellbrook met Ivo Brandt and Zelda Quorn."
	ask(t, s, request{Op: "swap", Text: text, Spans: []Span{at(text, "Zoë Quellbrook", 0, "PERSON"), at(text, "Ivo Brandt", 0, "PERSON"), at(text, "Zelda Quorn", 0, "PERSON")}})
	ask(t, s, request{Op: "swap", Text: "Ivo", Spans: []Span{{Start: 0, End: 3, Standin: "[PERSON_2]", Part: "FIRST"}}})
	all := []string{"[PERSON_1]", "[PERSON_2]", "[PERSON_3]", "[PERSON_9]"}
	// A row stays while any form of it is in use.
	if r := ask(t, s, request{Op: "forget", Only: &all, Keep: []string{"[FIRST_2]"}}); r.Error != "" || r.Count != 2 {
		t.Fatalf("forgot %d, %s", r.Count, r.Error)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files { // the copy of the file before it too
		if b, _ := os.ReadFile(filepath.Join(dir, f.Name())); strings.Contains(string(b), "Quellbrook") {
			t.Fatalf("%s still holds a forgotten value", f.Name())
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, store.MappingFile))
	if err != nil || strings.Contains(string(b), "Quellbrook") || strings.Contains(string(b), "quorn") || !strings.Contains(string(b), "Ivo Brandt") {
		t.Fatalf("the file still holds a forgotten value, or lost a kept one: %v", err)
	}
	// Also after a restart: the file is sound, the old numbers are gone for good.
	s = open(t, dir)
	r := ask(t, s, request{Op: "swap", Text: "Zelda Quorn", Spans: []Span{{Start: 0, End: 11, Category: "PERSON"}}})
	if r.Error != "" || r.Standins[0] != "[PERSON_4]" {
		t.Fatalf("got %v %s", r.Standins, r.Error)
	}
	if r := ask(t, s, request{Op: "restore", Text: "[PERSON_1] [PERSON_2]"}); *r.Text != "[PERSON_1] Ivo Brandt" {
		t.Fatalf("got %q", *r.Text)
	}
	if r := ask(t, s, request{Op: "forget"}); r.Error == "" {
		t.Fatal("forget with no list must be refused")
	}
}

func TestSwapRefusesBadPlaces(t *testing.T) {
	dir := private(t)
	s := open(t, dir)
	for name, spans := range map[string][]Span{
		"overlap":        {{Start: 0, End: 5, Category: "PERSON"}, {Start: 3, End: 8, Category: "PERSON"}},
		"past the end":   {{Start: 0, End: 99, Category: "PERSON"}},
		"negative":       {{Start: -1, End: 3, Category: "PERSON"}},
		"blank":          {{Start: 5, End: 6, Category: "PERSON"}},
		"category":       {{Start: 0, End: 5, Category: "WHO"}},
		"unknown person": {{Start: 0, End: 5, Category: "EMAIL"}, {Start: 6, End: 11, Standin: "[PERSON_9]", Part: "FIRST"}},
		"a stand-in":     {{Start: 12, End: 22, Category: "PERSON"}},
	} {
		if r := ask(t, s, request{Op: "swap", Text: "Zelda Quorn [PERSON_4]", Spans: spans}); r.Error == "" || r.Text != nil {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, store.MappingFile)); !os.IsNotExist(err) {
		t.Error("a refused swap wrote the mapping")
	}
}

func TestFind(t *testing.T) {
	s := open(t, private(t))
	text := "é Hi Grace, Bolat's number is 437-555-0117. [PERSON_1] said so on Tuesday."
	r := ask(t, s, request{Op: "find", Text: text})
	got := map[string]string{}
	for _, sp := range r.Spans {
		got[string([]rune(text)[sp.Start:sp.End])] = sp.Category + "/" + sp.Why
	}
	want := map[string]string{"Grace": "NAME/name-like", "Bolat": "NAME/unusual", "437-555-0117": "PHONE/phone number", "Tuesday": "NAME/calendar"}
	// Bolat may be in the first-name list; either word group is fine.
	if got["Bolat"] == "NAME/name-like" {
		want["Bolat"] = "NAME/name-like"
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, store.MappingFile)); b != nil {
		t.Error("find wrote the mapping")
	}
}

func TestFindTables(t *testing.T) {
	s := open(t, private(t))
	for name, text := range map[string]string{
		"comma":    "Here it is:\nName,Pay,Note\nZoë,10,\"a, b\"\nQuorn,20,c\n\nThanks",
		"numbered": "     1\tName,Pay,Note\n     2\tZoë,10,\"a, b\"\n     3\tQuorn,20,c\n",
		"markdown": "Look\n| Name | Pay | Note |\n|---|---|---|\n| Zoë | 10 | a, b |\n| Quorn | 20 | c |\n",
		"tab":      "Name\tPay\tNote\r\nZoë\t10\ta, b\r\nQuorn\t20\tc\r\n",
	} {
		r := ask(t, s, request{Op: "find", Text: text})
		if len(r.Tables) != 1 {
			t.Errorf("%s: %d tables", name, len(r.Tables))
			continue
		}
		rs := []rune(text)
		var got []string
		for i, h := range r.Tables[0].Head {
			got = append(got, string(rs[h.Start:h.End]))
			for _, c := range r.Tables[0].Cells[i] {
				got = append(got, string(rs[c.Start:c.End]))
			}
		}
		if want := []string{"Name", "Zoë", "Quorn", "Pay", "10", "20", "Note", "a, b", "c"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, text := range map[string]string{
		"prose": "First, we went out, then home.\nLater, we ate, and slept.\nThen, it rained, a lot.\n",
		"code":  "f(a, b, c)\ng(a, b, c)\nh(a, b, c)\n",
	} {
		if r := ask(t, s, request{Op: "find", Text: text}); len(r.Tables) != 0 {
			t.Errorf("%s read as a table", name)
		}
	}
}

func TestRestoreHoldsAndReports(t *testing.T) {
	s := open(t, private(t))
	ask(t, s, request{Op: "swap", Text: "hunter2x a@b.example", Spans: []Span{{Start: 0, End: 8, Category: "KEY"}, {Start: 9, End: 20, Category: "EMAIL"}}})
	r := ask(t, s, request{Op: "restore", Text: "[KEY_1] [EMAIL_1] https://x.example/?q=[EMAIL_1] [FIRST_9] [COLUMN_2]", Hold: []string{"KEY"}})
	if *r.Text != "[KEY_1] a@b.example https://x.example/?q=[EMAIL_1] [FIRST_9] [COLUMN_2]" ||
		!reflect.DeepEqual(r.Left, []string{"[KEY_1]", "[EMAIL_1]", "[FIRST_9]"}) {
		t.Errorf("%q %v", *r.Text, r.Left)
	}
}

func TestSeesAChangedMapping(t *testing.T) {
	dir := private(t)
	s := open(t, dir)
	m := mapping.New()
	m.Get("ORG", "Harbourline")
	if err := store.WriteAll([]store.Out{{Path: filepath.Join(dir, store.MappingFile), Data: m.Marshal(), Perm: 0o600, Root: dir}}); err != nil {
		t.Fatal(err)
	}
	if r := ask(t, s, request{Op: "find", Text: "at harbourline"}); len(r.Spans) != 1 || r.Spans[0].Standin != "[ORG_1]" {
		t.Errorf("%+v", r.Spans)
	}
	if err := os.Remove(filepath.Join(dir, store.MappingFile)); err != nil {
		t.Fatal(err)
	}
	if r := ask(t, s, request{Op: "find", Text: "x"}); r.Code != "mapping-missing" {
		t.Errorf("%+v", r)
	}
}

func TestBadRequestsNeverEchoTheText(t *testing.T) {
	s := open(t, private(t))
	for _, line := range []string{`{"op":"Quorn"}`, `{"op":"find","Quorn":1}`, `Quorn`, `{"op":"find","text":7}`} {
		var out bytes.Buffer
		if err := s.Serve(strings.NewReader(line+"\n"), &out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "Quorn") || !strings.Contains(out.String(), `"error"`) {
			t.Errorf("%s -> %s", line, out.String())
		}
	}
}

func TestFindNumbersDatesAndKeys(t *testing.T) {
	s := open(t, private(t))
	text := "Student number 1008472296, born 1998-04-17. Paid 12345678.90 on 2026-04-17. DOB: March 3, 2001. Card 4821-774-903-KV. password: hunter2-Maple!"
	got := map[string]string{}
	for _, sp := range ask(t, s, request{Op: "find", Text: text}).Spans {
		if sp.Category != "NAME" {
			got[string([]rune(text)[sp.Start:sp.End])] = sp.Category
		}
	}
	want := map[string]string{"1008472296": "ID", "1998-04-17": "ID", "March 3, 2001": "ID", "4821-774-903-KV": "ID", "hunter2-Maple!": "KEY"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}
