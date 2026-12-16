package words

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/jsonsafe"
	"github.com/RKelln/standin/internal/mapping"
	"github.com/RKelln/standin/internal/scan"
	"github.com/RKelln/standin/internal/store"
)

// Category is the stand-in category for a swapped word.
const Category = "NAME"

// Replace swaps, in one line of free text: known values and patterns (as
// scan does), then every word whose key swap says yes to. A word is swapped
// where it is capitalised or in a script with no capitals, and also in lower
// case when it is not an English word ("thx oksana" is caught; "rich" and
// "grace period" stay). A trailing 's stays outside the stand-in. In a word
// joined by hyphens ("oksana-vantreeck"), each part swap says yes to is
// swapped too. keepCal: the file's rule keeps day and month names.
func Replace(line string, known *scan.Known, m *mapping.Mapping, swap func(key string) bool, keepCal bool) string {
	return scan.Swap(line, Spans(line, known, swap, keepCal), m)
}

// Spans finds what Replace swaps, and changes nothing. A word hit has the
// category NAME and no stand-in yet.
func Spans(line string, known *scan.Known, swap func(key string) bool, keepCal bool) []scan.Hit {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	var out []scan.Hit
	ok := func(w string) bool {
		return utf8.RuneCountInString(w) >= 2 && (IsCapitalised(w) || IsUncased(w) || !InDict(w)) && swap(Key(w))
	}
	var words func(from, to int)
	words = func(from, to int) {
		for _, t := range Tokens(line[from:to]) {
			a, b := from+t[0], from+t[1]
			w := line[a:b]
			if !ok(w) {
				if strings.Contains(w, "-") {
					for _, p := range strings.Split(w, "-") {
						if p != "" && ok(p) {
							words(a, a+len(p))
						}
						a += len(p) + 1
					}
				}
				continue
			}
			if lw := strings.ToLower(strings.ReplaceAll(w, "’", "'")); strings.HasSuffix(lw, "'s") {
				_, size := utf8.DecodeLastRuneInString(w[:len(w)-1])
				b -= 1 + size
			}
			out = append(out, scan.Hit{Start: a, End: b, Kind: "word", Category: Category})
		}
	}
	last := 0
	for _, h := range Hits(line, known, keepCal) {
		words(last, h.Start)
		out = append(out, h)
		last = h.End
	}
	words(last, len(line))
	return out
}

// Choices are the person's word decisions for a project: words to keep as
// they are, and words to swap. They live in words.json in the private folder.
// The swap list is mostly names, so the file is as secret as the mapping.
type Choices struct {
	Keep map[string]bool
	Swap map[string]bool
}

type choicesFile struct {
	Version int      `json:"version"`
	Note    string   `json:"note"`
	Keep    []string `json:"keep"`
	Swap    []string `json:"swap"`
}

// NewChoices is an empty set of decisions.
func NewChoices() *Choices { return &Choices{Keep: map[string]bool{}, Swap: map[string]bool{}} }

// LoadChoices reads words.json. A missing file gives empty choices and exists=false.
func LoadChoices(path string) (ch *Choices, raw []byte, exists bool, err error) {
	if err := store.CheckReady(filepath.Dir(path)); err != nil {
		return nil, nil, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return NewChoices(), nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fail.New("words-read", "I could not read the word choices file (%s).", fail.Reason(err))
	}
	var f choicesFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil || f.Version != 1 || jsonsafe.Validate(b) != nil {
		return nil, nil, true, fail.New("words-bad", "The word choices file (words.json, in the private folder) is damaged. Fix it, or delete it and run `standin approve` again.")
	}
	ch = NewChoices()
	for _, w := range f.Keep {
		k := Key(w)
		if strings.TrimSpace(k) == "" || ch.Keep[k] {
			return nil, nil, true, fail.New("words-bad", "The word choices file (words.json) has a blank word or the same word twice. Fix it, then run `standin approve` again.")
		}
		ch.Keep[k] = true
	}
	for _, w := range f.Swap {
		k := Key(w)
		if strings.TrimSpace(k) == "" || ch.Swap[k] {
			return nil, nil, true, fail.New("words-bad", "The word choices file (words.json) has a blank word or the same word twice. Fix it, then run `standin approve` again.")
		}
		if !ch.Keep[k] {
			ch.Swap[k] = true
		}
	}
	return ch, b, true, nil
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Marshal writes the choices as JSON a person can read and edit.
func (ch *Choices) Marshal() []byte {
	f := choicesFile{
		Version: 1,
		Note: "SECRET: the swap list holds names. Never give this file to an AI. " +
			"Words in keep stay as they are in the text the AI reads; words in swap become stand-ins like [NAME_1]. " +
			"If you change this file, run standin approve again.",
		Keep: sorted(ch.Keep),
		Swap: sorted(ch.Swap),
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(f)
	return buf.Bytes()
}
