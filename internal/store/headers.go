package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/jsonsafe"
)

// HeadersFile holds the headers the person released: looked at on their own
// screen and said to be labels, not data. It holds the header text, so it is
// as secret as the mapping.
const HeadersFile = "headers.json"

type headersFile struct {
	Version  int      `json:"version"`
	Released []string `json:"released"`
}

// HeaderKey makes two spellings of a header the same: spaces collapsed.
func HeaderKey(s string) string { return strings.Join(strings.Fields(s), " ") }

// LoadReleasedHeaders reads headers.json. A missing file gives an empty set.
// It does not call CheckReady: it must work while another run is saving, and
// it reads only this one file.
func LoadReleasedHeaders(dir string) (map[string]bool, error) {
	set := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(dir, HeadersFile))
	if errors.Is(err, fs.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return nil, fail.New("headers-read", "I could not read the released headers file (%s).", fail.Reason(err))
	}
	var f headersFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil || f.Version != 1 || jsonsafe.Validate(b) != nil {
		return nil, fail.New("headers-bad", "The released headers file (headers.json, in the private folder) is damaged. Delete it and run `standin headers` again.")
	}
	for _, h := range f.Released {
		set[HeaderKey(h)] = true
	}
	return set, nil
}

// MarshalReleasedHeaders writes the set as JSON, sorted.
func MarshalReleasedHeaders(set map[string]bool) []byte {
	f := headersFile{Version: 1, Released: []string{}}
	for h := range set {
		f.Released = append(f.Released, h)
	}
	sort.Strings(f.Released)
	b, _ := json.MarshalIndent(f, "", "  ")
	return append(b, '\n')
}
