// Package mapping keeps the secret table: each stand-in and the real value it
// takes the place of.
//
// A stand-in looks like [PERSON_1]. The same category plus normalised value
// always gets the same stand-in. The table keeps every spelling it has seen
// for a stand-in, first one first; restore uses the first.
package mapping

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/jsonsafe"
	"github.com/RKelln/standin/internal/store"
)

const CategoryName = "NAME"

// Categories are the stand-in categories Standin knows.
// NAME is a word from free text (a .md or .txt file) that the word check swapped.
var Categories = []string{"PERSON", "ORG", "EMAIL", "USERNAME", "PHONE", "ACCOUNT", "ID", "ADDRESS", "POSTAL", "KEY", "VALUE", CategoryName}

// ValidCategory reports whether c is a known category.
func ValidCategory(c string) bool {
	for _, k := range Categories {
		if k == c {
			return true
		}
	}
	return false
}

// StandinPattern matches a stand-in, such as [PERSON_12].
var StandinPattern = regexp.MustCompile(`\[([A-Z]+)_([1-9][0-9]*)\]`)

// Entry is one row of the table.
type Entry struct {
	Standin   string   `json:"standin"`
	Category  string   `json:"category"`
	Key       string   `json:"key"`
	Spellings []string `json:"spellings"`
	// Kept is set on a NAME word the person later chose to keep. Its stand-in
	// still restores, but scans no longer look for it.
	Kept bool `json:"kept,omitempty"`
	// Forms are other ways the same value is written, each with a stand-in of
	// its own that has the same number: [FIRST_1] is "Leila" when [PERSON_1] is
	// "Leila Haddad". Live text uses them so every mention restores exactly.
	Forms []Form `json:"forms,omitempty"`
}

// Form is one other written form of an entry.
type Form struct {
	Standin string `json:"standin"`
	Text    string `json:"text"`
}

// Parts of a person's name a form can stand for. A letter added to a part or a
// category ([FIRSTB_1], [PERSONB_1]) means: the same thing, written another way.
const (
	PartFirst = "FIRST"
	PartLast  = "LAST"
	PartNick  = "NICK"
	// PartFull is the full name of a person first listed by a short one.
	PartFull = "FULL"
)

var nameParts = []string{PartFirst, PartLast, PartNick, PartFull}

// Value is the spelling restore puts back: the first one seen.
func (e Entry) Value() string { return e.Spellings[0] }

type file struct {
	Version int     `json:"version"`
	Note    string  `json:"note"`
	Entries []Entry `json:"standins"`
	// Forgotten lists the numbers whose rows Forget took out, by category. They
	// are never given out again, and a row that is missing for any other reason
	// still counts as damage.
	Forgotten map[string][]int `json:"forgotten,omitempty"`
}

// Mapping is the table in memory.
type Mapping struct {
	Entries   []Entry
	byKey     map[string]int
	byStandin map[string]int
	byForm    map[string][2]int // entry, form
	next      map[string]int
	added     int
	forgotten map[string][]int
}

// New returns an empty table.
func New() *Mapping {
	return &Mapping{byKey: map[string]int{}, byStandin: map[string]int{}, byForm: map[string][2]int{}, next: map[string]int{}}
}

// Load reads the table from path. A missing file gives an empty table and exists=false.
func Load(path string) (m *Mapping, exists bool, err error) {
	if err := store.CheckReady(filepath.Dir(path)); err != nil {
		return nil, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return New(), false, nil
	}
	if err != nil {
		return nil, false, fail.New("mapping-read", "I could not read the mapping file (%s): %s", path, fail.Reason(err))
	}
	m, err = Parse(b)
	return m, true, err
}

// Parse reads a table from JSON and checks it.
func Parse(b []byte) (*Mapping, error) {
	if jsonsafe.Validate(b) != nil {
		return nil, fail.New("mapping-bad", "The mapping file is damaged, so I stopped. Restore it from a backup.")
	}
	var f file
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fail.New("mapping-bad", "The mapping file is damaged, so I stopped. Restore it from a backup.")
	}
	if f.Version != 1 {
		return nil, fail.New("mapping-bad", "The mapping file has a version I do not know (%d).", f.Version)
	}
	m := New()
	counts := map[string]int{}
	rows := len(f.Entries)
	gone := map[string]bool{}
	for category, numbers := range f.Forgotten {
		for _, n := range numbers {
			st := "[" + category + "_" + strconv.Itoa(n) + "]"
			if !ValidCategory(category) || n <= 0 || gone[st] {
				return nil, fail.New("mapping-bad", "The mapping file is damaged (a bad row), so I stopped.")
			}
			gone[st] = true
			m.next[category] = max(m.next[category], n)
			counts[category]++
			rows++
		}
	}
	m.forgotten = f.Forgotten
	for _, e := range f.Entries {
		sm := StandinPattern.FindStringSubmatch(e.Standin)
		if sm == nil || sm[0] != e.Standin || sm[1] != e.Category || !ValidCategory(e.Category) || len(e.Spellings) == 0 {
			return nil, fail.New("mapping-bad", "The mapping file is damaged (a bad row), so I stopped.")
		}
		if _, dup := m.byStandin[e.Standin]; dup || gone[e.Standin] {
			return nil, fail.New("mapping-bad", "The mapping file is damaged (a stand-in is listed twice), so I stopped.")
		}
		k := e.Category + "\x00" + e.Key
		if _, dup := m.byKey[k]; dup {
			return nil, fail.New("mapping-bad", "The mapping file is damaged (a value is listed twice), so I stopped.")
		}
		n, err := strconv.Atoi(sm[2])
		if err != nil || n <= 0 || n > rows || (e.Kept && e.Category != CategoryName) {
			return nil, fail.New("mapping-bad", "The mapping file is damaged (a bad row), so I stopped.")
		}
		for _, spelling := range e.Spellings {
			if strings.TrimSpace(spelling) == "" || valueKey(spelling) != e.Key {
				return nil, fail.New("mapping-bad", "The mapping file is damaged (a value does not match its key), so I stopped.")
			}
		}
		if n > m.next[e.Category] {
			m.next[e.Category] = n
		}
		m.byKey[k] = len(m.Entries)
		m.byStandin[e.Standin] = len(m.Entries)
		m.Entries = append(m.Entries, e)
		counts[e.Category]++
		for j, fm := range e.Forms {
			if !goodForm(e, sm[2], fm) {
				return nil, fail.New("mapping-bad", "The mapping file is damaged (a bad written form), so I stopped.")
			}
			if _, dup := m.byForm[fm.Standin]; dup {
				return nil, fail.New("mapping-bad", "The mapping file is damaged (a stand-in is listed twice), so I stopped.")
			}
			m.byForm[fm.Standin] = [2]int{len(m.Entries) - 1, j}
		}
	}
	for category, count := range counts {
		if m.next[category] != count {
			return nil, fail.New("mapping-bad", "The mapping file is damaged (some stand-ins are missing), so I stopped. Restore it from a backup.")
		}
	}
	return m, nil
}

// Marshal writes the table as JSON a person can read.
func (m *Mapping) Marshal() []byte {
	f := file{
		Version: 1,
		Note:    "SECRET. This file links each stand-in to the real value. Never give it to an AI or put it in a shared folder.",
		Entries: m.Entries,

		Forgotten: m.forgotten,
	}
	if f.Entries == nil {
		f.Entries = []Entry{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(f)
	return buf.Bytes()
}

// Normalize gives the key used to match values: lower case, trimmed, inner
// spaces collapsed, trailing . , ; : removed.
func Normalize(s string) string {
	s = strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
	s = strings.TrimRight(s, ".,;: ")
	s = strings.ToLower(s)
	return s
}

// Get returns the stand-in for value in category, adding one if needed.
// The caller must not pass an empty value.
func (m *Mapping) Get(category, value string) string {
	key := valueKey(value)
	k := category + "\x00" + key
	if i, ok := m.byKey[k]; ok {
		e := &m.Entries[i]
		seen := false
		for _, s := range e.Spellings {
			if s == value {
				seen = true
				break
			}
		}
		if !seen {
			e.Spellings = append(e.Spellings, value)
		}
		return e.Standin
	}
	m.next[category]++
	st := "[" + category + "_" + strconv.Itoa(m.next[category]) + "]"
	m.byKey[k] = len(m.Entries)
	m.byStandin[st] = len(m.Entries)
	m.Entries = append(m.Entries, Entry{Standin: st, Category: category, Key: key, Spellings: []string{value}})
	m.added++
	return st
}

func valueKey(value string) string {
	key := Normalize(value)
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(value))
	}
	return key
}

// goodForm checks a form read from the file against its entry, whose number is n.
func goodForm(e Entry, n string, f Form) bool {
	sm := StandinPattern.FindStringSubmatch(f.Standin)
	if sm == nil || sm[0] != f.Standin || sm[2] != n || ValidCategory(sm[1]) || strings.TrimSpace(f.Text) == "" {
		return false
	}
	if strings.HasPrefix(sm[1], e.Category) {
		return valueKey(f.Text) == e.Key
	}
	return e.Category == "PERSON" && namePart(sm[1])
}

// form returns the stand-in for text under tag (a category or a name part) on
// entry i, adding it if needed: [FIRST_1], then [FIRSTB_1], [FIRSTC_1] ...
func (m *Mapping) form(i int, tag, text string) string {
	e := &m.Entries[i]
	for _, f := range e.Forms {
		if f.Text == text && strings.HasPrefix(f.Standin, "["+tag) {
			return f.Standin
		}
	}
	n := e.Standin[len(e.Category)+1:] // "_1]"
	st := "[" + tag + n
	for k := 1; ; k++ {
		_, usedForm := m.byForm[st]
		if !usedForm && !ValidCategory(st[1:len(st)-len(n)]) {
			break
		}
		suffix := ""
		for x := k; x > 0; x /= 26 {
			suffix = string(rune('A'+x%26)) + suffix
		}
		st = "[" + tag + suffix + n
	}
	m.byForm[st] = [2]int{i, len(e.Forms)}
	e.Forms = append(e.Forms, Form{Standin: st, Text: text})
	m.added++
	return st
}

// Exact is Get for text that must come back letter for letter: a value already
// listed with another spelling gets a form of its own.
func (m *Mapping) Exact(category, value string) string {
	i, ok := m.byKey[category+"\x00"+valueKey(value)]
	if !ok || m.Entries[i].Value() == value {
		return m.Get(category, value)
	}
	return m.form(i, category, value)
}

// Part gives the stand-in for a part of a listed person's name.
func (m *Mapping) Part(person, part, text string) (string, bool) {
	i, ok := m.byStandin[person]
	if !ok || m.Entries[i].Category != "PERSON" || strings.TrimSpace(text) == "" ||
		!slices.Contains(nameParts, part) {
		return "", false
	}
	return m.form(i, part, text), true
}

// Lookup finds the row for a stand-in. For a form, the row holds that form's
// text as its only spelling.
func (m *Mapping) Lookup(standin string) (Entry, bool) {
	if at, ok := m.byForm[standin]; ok {
		e := m.Entries[at[0]]
		return Entry{Standin: standin, Category: e.Category, Key: e.Key, Spellings: []string{e.Forms[at[1]].Text}}, true
	}
	i, ok := m.byStandin[standin]
	if !ok {
		return Entry{}, false
	}
	return m.Entries[i], true
}

// LooksLikeOurs reports whether text shaped like a stand-in has a category or
// name part Standin gives out. [COLUMN_2] does not.
func LooksLikeOurs(standin string) bool {
	sm := StandinPattern.FindStringSubmatch(standin)
	return sm != nil && (ValidCategory(sm[1]) || namePart(sm[1]))
}

func namePart(tag string) bool {
	for _, p := range nameParts {
		if strings.HasPrefix(tag, p) {
			return true
		}
	}
	return false
}

// Listed gives the stand-in value already has in category, if any, without adding one.
func (m *Mapping) Listed(category, value string) (string, bool) {
	i, ok := m.byKey[category+"\x00"+valueKey(value)]
	if !ok {
		return "", false
	}
	return m.Entries[i].Standin, true
}

// Only is a view of m that can look up just these stand-ins. It is for
// restoring only: it shares m's rows.
func (m *Mapping) Only(standins []string) *Mapping {
	out := &Mapping{Entries: m.Entries, byStandin: map[string]int{}, byForm: map[string][2]int{}}
	for _, st := range standins {
		if i, ok := m.byStandin[st]; ok {
			out.byStandin[st] = i
		}
		if at, ok := m.byForm[st]; ok {
			out.byForm[st] = at
		}
	}
	return out
}

// Without is a view of m that cannot look up stand-ins in these categories.
// It is for restoring only: it shares m's rows.
func (m *Mapping) Without(categories []string) *Mapping {
	out := &Mapping{Entries: m.Entries, byStandin: map[string]int{}, byForm: map[string][2]int{}}
	held := map[string]bool{}
	for _, c := range categories {
		held[c] = true
	}
	for st, i := range m.byStandin {
		if !held[m.Entries[i].Category] {
			out.byStandin[st] = i
		}
	}
	for st, at := range m.byForm {
		if !held[m.Entries[at[0]].Category] {
			out.byForm[st] = at
		}
	}
	return out
}

// Forget gives a table without the rows that have a stand-in in these, and how
// many rows that is. A row stays if any of its stand-ins, forms included, is in
// keep. The numbers are not used again: an old text with [PERSON_3] in it must
// never come to mean somebody else.
func (m *Mapping) Forget(these, keep []string) (*Mapping, int, error) {
	drop, stay := map[string]bool{}, map[string]bool{}
	for _, st := range these {
		drop[st] = true
	}
	for _, st := range keep {
		stay[st] = true
	}
	out := &Mapping{forgotten: map[string][]int{}}
	for c, numbers := range m.forgotten {
		out.forgotten[c] = slices.Clone(numbers)
	}
	count := 0
	for _, e := range m.Entries {
		in := func(set map[string]bool) bool {
			return set[e.Standin] || slices.ContainsFunc(e.Forms, func(f Form) bool { return set[f.Standin] })
		}
		if !in(drop) || in(stay) {
			out.Entries = append(out.Entries, e)
			continue
		}
		n, err := strconv.Atoi(StandinPattern.FindStringSubmatch(e.Standin)[2])
		if err != nil {
			return nil, 0, fail.New("mapping-bad", "The mapping file is damaged (a bad row), so I stopped.")
		}
		out.forgotten[e.Category] = append(out.forgotten[e.Category], n)
		count++
	}
	parsed, err := Parse(out.Marshal())
	return parsed, count, err
}

// Added is how many new stand-ins were made since the table was loaded.
func (m *Mapping) Added() int { return m.added }

// CountByCategory returns how many stand-ins each category has, sorted by category.
func (m *Mapping) CountByCategory() []struct {
	Category string
	Count    int
} {
	counts := map[string]int{}
	for _, e := range m.Entries {
		counts[e.Category]++
	}
	if len(counts) == 0 {
		return nil
	}
	out := make([]struct {
		Category string
		Count    int
	}, 0, len(counts))
	for c, n := range counts {
		out = append(out, struct {
			Category string
			Count    int
		}{c, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out
}

// SetKept marks each NAME row whose word is kept (keep says yes), and
// unmarks the others.
func (m *Mapping) SetKept(keep func(key string) bool) {
	for i := range m.Entries {
		if m.Entries[i].Category == CategoryName {
			m.Entries[i].Kept = keep(m.Entries[i].Key)
		}
	}
}

// FindValue finds a row whose normalised value equals value's, in any
// category (the earliest row wins). Kept words are not found.
func (m *Mapping) FindValue(value string) (Entry, bool) {
	key := Normalize(value)
	best := -1
	for _, c := range Categories {
		if i, ok := m.byKey[c+"\x00"+key]; ok && !m.Entries[i].Kept && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return Entry{}, false
	}
	return m.Entries[best], true
}
