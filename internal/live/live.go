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
	"regexp"
	"sort"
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
	// "name-like", "calendar" or "encoded" (a machine-written run: a hash, an id).
	// "code" is a password's place that holds program text or prose:
	// password: string.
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
	// Only, when present, lists the stand-ins restore may put back: those this
	// conversation was given. An empty list puts back none.
	Only *[]string `json:"only"`
	// Plain restores with no check for links or web-page code: every letter of a
	// file, or text the caller only reads itself. The caller takes the risk that a
	// link planted in the text carries a value out when somebody opens it.
	Plain bool     `json:"plain"`
	Words []string `json:"words"`
	Keep  []string `json:"keep"` // forget: stand-ins that are still in use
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
	Count    int      `json:"count,omitempty"`  // forget: how many values were taken out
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
		r, err = s.restore(q)
	case q.Op == "common":
		for _, w := range q.Words {
			r.Common = append(r.Common, words.InDict(w))
			r.First = append(r.First, words.IsFirstName(w))
		}
		err = nil
	case q.Op == "forget":
		r, err = s.forget(q)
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
			value := l[h.Start:h.End]
			switch {
			case h.Kind == scan.KindCredential:
				sp.Category = "KEY"
				if scan.LooksLikeCode(l, h.Start, h.End) {
					sp.Why = whyCode
				}
			case h.Standin != "" && h.Category != "KEY" && s.isSecret(l, h):
				// Listed as something else first (a table column, a file), but it is a
				// password: it must not be put back as an ordinary value.
				sp.Category, sp.Why, sp.Standin = "KEY", scan.KindCredential, ""
			case h.Kind == "word":
				c := f.Get(words.Key(value))
				if sp.Why = c.Group(); c.Reasons&words.MachineText != 0 {
					sp.Why = "encoded"
				}
			}
			r.Spans = append(r.Spans, sp)
		}
		base += len(l) + 1
	}
	r.Spans = keyBlocks(text, r.Spans)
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

const whyCode = "code"

// isSecret reports whether a listed value is a password: on the list as a KEY
// too, or in a password's place in this line.
func (s *Session) isSecret(line string, h scan.Hit) bool {
	if _, ok := s.m.Listed("KEY", line[h.Start:h.End]); ok {
		return true
	}
	for _, c := range scan.Credentials(line) {
		if c.Start < h.End && c.End > h.Start && !scan.LooksLikeCode(line, c.Start, c.End) {
			return true
		}
	}
	return false
}

// keyBlock is a private key as OpenSSL and OpenSSH write it. One cut off before
// its last line still counts.
var keyBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(.*?)(?:-----END |\z)`)

// keyBlocks adds the body of each private key, which runs over many lines, and
// takes out what the line checks found inside it.
func keyBlocks(text string, spans []Span) []Span {
	c := counter{s: text}
	for _, loc := range keyBlock.FindAllStringSubmatchIndex(text, -1) {
		body := text[loc[2]:loc[3]]
		a := loc[2] + len(body) - len(strings.TrimLeft(body, " \t\r\n"))
		b := loc[2] + len(strings.TrimRight(body, " \t\r\n"))
		if a >= b || scan.HasStandin(text[a:b]) {
			continue
		}
		key := Span{Start: c.at(a), End: c.at(b), Category: "KEY", Why: "private key"}
		var out []Span
		for _, sp := range spans {
			if sp.End <= key.Start || sp.Start >= key.End {
				out = append(out, sp)
			}
		}
		spans = append(out, key)
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	return spans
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

// forget takes real values out of the mapping for good.
func (s *Session) forget(q request) (r response, err error) {
	if q.Only == nil {
		return r, fail.New("request", "Say which stand-ins to forget. I forgot nothing.")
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
	m, count, err := s.m.Forget(*q.Only, q.Keep)
	if err != nil || count == 0 {
		return r, err
	}
	b := m.Marshal()
	// Twice: each save keeps the file from before it as .standin-previous-*, and
	// after the first one that still holds what we forget.
	for range 2 {
		if err := store.WriteAll([]store.Out{{Path: filepath.Join(s.dir, store.MappingFile), Data: b, Perm: 0o600, Root: s.dir}}); err != nil {
			s.m, s.raw = nil, nil
			return r, err
		}
	}
	s.m, s.raw = m, b
	return response{Count: count}, nil
}

func (s *Session) restore(q request) (response, error) {
	if err := s.load(); err != nil {
		return response{}, err
	}
	m := s.m
	if q.Only != nil {
		m = m.Only(*q.Only)
	}
	if len(q.Hold) > 0 {
		m = m.Without(q.Hold)
	}
	var out string
	if q.Plain {
		out = mapping.StandinPattern.ReplaceAllStringFunc(q.Text, func(st string) string {
			if e, ok := m.Lookup(st); ok {
				return e.Value()
			}
			return st
		})
	} else {
		res, err := restore.Restore(q.Text, m, restore.Text)
		if err != nil {
			return response{}, err
		}
		out = res.Out
	}
	r := response{Text: &out}
	// Everything that still looks like one of our stand-ins was left.
	for _, st := range mapping.StandinPattern.FindAllString(out, -1) {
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
