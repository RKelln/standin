// Package live hides and restores text held in memory: a chat message, a tool
// result, a reply. It answers one JSON request a line, over stdin and stdout,
// for a program on the same computer that the person runs.
//
// It shares everything with the file commands: the same patterns and word
// check, the same mapping, the same strict restore. It does not decide what is
// private. `find` says what Standin would look at, the caller chooses, and
// `swap` hides exactly those places.
//
// The answers hold real values. Nothing an AI can call may reach this command;
// the agent hooks refuse it, like `standin restore`.
package live

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/RKelln/standin/internal/dataset"
	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/mapping"
	"github.com/RKelln/standin/internal/restore"
	"github.com/RKelln/standin/internal/scan"
	"github.com/RKelln/standin/internal/store"
	"github.com/RKelln/standin/internal/words"
)

// MaxRequest is the longest request line, in bytes.
const MaxRequest = 64 << 20

// Span is a place in the text, counted in characters (code points), not bytes.
type Span struct {
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Category string `json:"category,omitempty"`
	// Why is "known value", a pattern's name, or a word group: "unusual",
	// "name-like" or "calendar".
	Why string `json:"why,omitempty"`
	// Standin: from find, the stand-in a known value has. For swap, the person
	// this is a part of, when Part is set.
	Standin string `json:"standin,omitempty"`
	// Part is FIRST, LAST, NICK or FULL: this is that part of Standin's name.
	Part string `json:"part,omitempty"`
}

// Table is a table in the text, as places.
type Table struct {
	Kind  string   `json:"kind"`
	Head  []Span   `json:"head"`
	Cells [][]Span `json:"cells"`
}

// Person is a listed person, for the caller to link short names to.
type Person struct {
	Standin string         `json:"standin"`
	Name    string         `json:"name"`
	Forms   []mapping.Form `json:"forms"`
}

type request struct {
	Op    string   `json:"op"`
	Text  string   `json:"text"`
	Spans []Span   `json:"spans"`
	Hold  []string `json:"hold"` // restore: categories to leave as stand-ins
	Words []string `json:"words"`
}

type response struct {
	Error    string   `json:"error,omitempty"`
	Code     string   `json:"code,omitempty"`
	Text     *string  `json:"text,omitempty"`
	Spans    []Span   `json:"spans,omitempty"`
	Tables   []Table  `json:"tables,omitempty"`
	Standins []string `json:"standins,omitempty"` // swap: one for each span, in order
	People   []Person `json:"people,omitempty"`
	Left     []string `json:"left,omitempty"`   // restore: stand-ins not put back
	Common   []bool   `json:"common,omitempty"` // common: an English word, one answer for each word, in order
	First    []bool   `json:"first,omitempty"`  // common: on the first-name list
}

// Session is one run of the command.
type Session struct {
	dir string // private folder
	raw []byte
	m   *mapping.Mapping
}

// New opens the mapping in the private folder dir, or starts an empty one.
func New(dir string) (*Session, error) {
	if err := words.Load(); err != nil {
		return nil, err
	}
	s := &Session{dir: dir}
	return s, s.load()
}

// load reads the mapping again if the file changed: scrub may have run.
func (s *Session) load() error {
	if err := store.CheckReady(s.dir); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(s.dir, store.MappingFile))
	if errors.Is(err, fs.ErrNotExist) {
		if s.raw != nil {
			return fail.New("mapping-missing", "The mapping file is gone, so I stopped. Restore the private folder from a backup.")
		}
		s.m = mapping.New()
		return nil
	}
	if err != nil {
		return fail.New("mapping-read", "I could not read the mapping file: %s", fail.Reason(err))
	}
	if s.m != nil && s.raw != nil && bytes.Equal(b, s.raw) {
		return nil
	}
	m, err := mapping.Parse(b)
	if err != nil {
		return err
	}
	s.m, s.raw = m, b
	return nil
}

// Serve answers requests until in ends.
func (s *Session) Serve(in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 1<<16), MaxRequest)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		if err := enc.Encode(s.answer(sc.Bytes())); err != nil {
			return err
		}
	}
	if sc.Err() != nil {
		return fail.New("request", "A request was too long or could not be read, so I stopped.")
	}
	return nil
}

func (s *Session) answer(line []byte) response {
	var q request
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var r response
	err := dec.Decode(&q)
	switch {
	case err != nil:
		// The message could quote the text, so it is not passed on.
		err = fail.New("request", "The request is not one I know.")
	case q.Op == "find":
		r, err = s.find(q.Text)
	case q.Op == "swap":
		r, err = s.swap(q.Text, q.Spans)
	case q.Op == "restore":
		r, err = s.restore(q.Text, q.Hold)
	case q.Op == "common":
		for _, w := range q.Words {
			r.Common = append(r.Common, words.InDict(w))
			r.First = append(r.First, words.IsFirstName(w))
		}
		err = nil
	case q.Op == "people":
		r, err = s.people()
	default:
		err = fail.New("request", "The request is not one I know.")
	}
	if err != nil {
		return response{Error: err.Error(), Code: fail.Code(err)}
	}
	return r
}

// counter turns rising byte offsets into character offsets.
type counter struct {
	s          string
	byte, rune int
}

func (c *counter) at(b int) int {
	if b < c.byte {
		c.byte, c.rune = 0, 0
	}
	c.rune += utf8.RuneCountInString(c.s[c.byte:b])
	c.byte = b
	return c.rune
}

func (s *Session) find(text string) (response, error) {
	if err := s.load(); err != nil {
		return response{}, err
	}
	known := scan.NewKnown(s.m)
	lines := strings.Split(text, "\n")
	f := words.NewFinder(known)
	f.AddLines(lines)
	c := counter{s: text}
	var r response
	base := 0
	for _, l := range lines {
		for _, h := range words.Spans(l, known, func(k string) bool { return f.Get(k) != nil }, false) {
			if scan.InsideStandin(l, h.Start, h.End) {
				continue
			}
			sp := Span{Start: c.at(base + h.Start), End: c.at(base + h.End), Category: h.Category, Why: h.Kind, Standin: h.Standin}
			if h.Kind == scan.KindCredential {
				sp.Category = "KEY"
			}
			if h.Kind == "word" {
				sp.Why = f.Get(words.Key(l[h.Start:h.End])).Group()
			}
			r.Spans = append(r.Spans, sp)
		}
		base += len(l) + 1
	}
	place := func(at [2]int) Span { return Span{Start: c.at(at[0]), End: c.at(at[1])} }
	for _, t := range dataset.Tables(text) {
		out := Table{Kind: t.Kind}
		for i, h := range t.Head {
			out.Head = append(out.Head, place(h))
			var cells []Span
			for _, v := range t.Cells[i] {
				cells = append(cells, place(v))
			}
			out.Cells = append(out.Cells, cells)
		}
		r.Tables = append(r.Tables, out)
	}
	return r, nil
}

func (s *Session) swap(text string, spans []Span) (r response, err error) {
	bad := fail.New("spans", "The places to swap are out of order, overlap, are blank, or are not in the text. I swapped nothing.")
	hits := make([]scan.Hit, 0, len(spans))
	at, char := 0, 0 // byte and character position
	step := func(to int) bool {
		for ; char < to && at < len(text); char++ {
			_, size := utf8.DecodeRuneInString(text[at:])
			at += size
		}
		return char == to
	}
	for _, sp := range spans {
		if sp.Start < char || sp.End <= sp.Start || !step(sp.Start) {
			return r, bad
		}
		h := scan.Hit{Start: at, Category: sp.Category, Standin: sp.Standin, Kind: sp.Part}
		if !step(sp.End) || strings.TrimSpace(text[h.Start:at]) == "" || scan.HasStandin(text[h.Start:at]) {
			return r, bad
		}
		if sp.Part == "" && !mapping.ValidCategory(sp.Category) {
			return r, fail.New("category", "A place to swap has a category I do not know. I swapped nothing.")
		}
		h.End = at
		hits = append(hits, h)
	}
	if len(hits) == 0 {
		return response{Text: &text}, s.load()
	}
	lease, err := store.Lock(s.dir)
	if err != nil {
		return r, err
	}
	defer func() {
		if lease.Close() != nil && err == nil {
			r, err = response{}, fail.New("lock", "I could not unlock the private folder, so I stopped.")
		}
	}()
	if err := s.load(); err != nil {
		return r, err
	}
	before := s.m.Added()
	for i := range hits {
		h := &hits[i]
		value := text[h.Start:h.End]
		if h.Kind == "" {
			h.Standin = s.m.Exact(h.Category, value)
		} else {
			st, ok := s.m.Part(h.Standin, h.Kind, value)
			if !ok {
				s.m = nil // forget what this request added
				s.raw = nil
				return r, fail.New("part", "A name part points to a person who is not listed. I swapped nothing.")
			}
			h.Standin = st
		}
		r.Standins = append(r.Standins, h.Standin)
	}
	if s.m.Added() != before {
		b := s.m.Marshal()
		if err := store.WriteAll([]store.Out{{Path: filepath.Join(s.dir, store.MappingFile), Data: b, Perm: 0o600, Root: s.dir}}); err != nil {
			s.m, s.raw = nil, nil
			return response{}, err
		}
		s.raw = b
	}
	out := scan.Swap(text, hits, s.m)
	r.Text = &out
	return r, nil
}

func (s *Session) restore(text string, hold []string) (response, error) {
	if err := s.load(); err != nil {
		return response{}, err
	}
	m := s.m
	if len(hold) > 0 {
		m = m.Without(hold)
	}
	res, err := restore.Restore(text, m, restore.Text)
	if err != nil {
		return response{}, err
	}
	r := response{Text: &res.Out}
	// Everything that still looks like one of our stand-ins was left.
	for _, st := range mapping.StandinPattern.FindAllString(res.Out, -1) {
		if _, ok := s.m.Lookup(st); ok || mapping.LooksLikeOurs(st) {
			r.Left = append(r.Left, st)
		}
	}
	return r, nil
}

func (s *Session) people() (response, error) {
	if err := s.load(); err != nil {
		return response{}, err
	}
	var r response
	for _, e := range s.m.Entries {
		if e.Category == "PERSON" {
			r.People = append(r.People, Person{e.Standin, e.Value(), append([]mapping.Form{}, e.Forms...)})
		}
	}
	return r, nil
}
