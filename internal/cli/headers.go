package cli

import (
	"bufio"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/RKelln/standin/internal/dataset"
	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/scan"
	"github.com/RKelln/standin/internal/shape"
	"github.com/RKelln/standin/internal/store"
)

// installReleasedHeaders lets the header check skip headers the person
// released. It runs before every command that reads a project. A missing
// private folder means nothing is released; a damaged file stops the run.
// It takes no lock and does not check the folder is ready: headers.json is
// written whole by one rename, and another run may be mid-save.
func (c *ctx) installReleasedHeaders() error {
	scan.SetReleasedHeader(nil)
	if c.cmd == "init" {
		return nil
	}
	dir, err := store.PrivateDir(c.project, c.private, c.env.Getenv("STANDIN_HOME"))
	if err != nil || !store.Exists(dir) {
		return nil
	}
	set, err := store.LoadReleasedHeaders(dir)
	if err != nil {
		return err
	}
	if len(set) > 0 {
		scan.SetReleasedHeader(func(name string) bool { return set[store.HeaderKey(name)] })
	}
	return nil
}

type hiddenHeader struct {
	text string
	what string
}

// hiddenHeaders lists the headers shape hides, once each, in file order.
func (c *ctx) hiddenHeaders() ([]hiddenHeader, error) {
	files, err := c.rawFiles()
	if err != nil {
		return nil, err
	}
	var out []hiddenHeader
	seen := map[string]bool{}
	for _, f := range files {
		d, err := c.load(f)
		if err != nil {
			return nil, err
		}
		for _, ci := range shape.Columns(d) {
			if ci.HeaderFlag == "" || ci.HeaderFlag == "empty" {
				continue
			}
			name := d.Columns[ci.Index]
			if name == dataset.KeyColumn || seen[store.HeaderKey(name)] {
				continue
			}
			seen[store.HeaderKey(name)] = true
			out = append(out, hiddenHeader{name, ci.HeaderFlag})
		}
	}
	return out, nil
}

// runHeaders shows the person the headers Standin hides, on their screen, and
// lets them release the ones that are labels. One answer releases them all.
func runHeaders(c *ctx) error {
	if !c.env.StdinIsTerminal() || !c.env.StdoutIsTerminal() {
		return fail.New("no-terminal", "headers shows real header text, so a person must run it in a terminal, not an AI or a script. Open a terminal, go to the project folder, and run `standin headers`.")
	}
	hidden, err := c.hiddenHeaders()
	if err != nil {
		return err
	}
	out := c.env.Stdout
	if len(hidden) == 0 {
		_, _ = fmt.Fprintln(out, "No headers are hidden. Nothing to release.")
		return nil
	}
	privDir, err := c.privateDir(false)
	if err != nil {
		return err
	}
	lease, err := store.Lock(privDir)
	if err != nil {
		return err
	}
	defer func() {
		if lease.Close() != nil {
			c.warn("I could not unlock the private folder after this run. Ask the person to check it before running Standin again.")
		}
	}()
	set, err := store.LoadReleasedHeaders(privDir)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\nStandin hides these %d column headers from the AI because each looks like private data\n(a name, an email, a number). Look at them. A question or a label is safe to show.\n\n", len(hidden))
	for i, h := range hidden {
		_, _ = fmt.Fprintf(out, "  %d. %s   [looks like: %s]\n", i+1, h.text, h.what)
	}
	_, _ = fmt.Fprint(out, "\nShow them all to the AI? Press Enter or type yes to show all.\nTo keep some hidden, type their numbers (like 2 5). Type no to keep all hidden: ")
	line, err := bufio.NewReader(c.env.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return fail.New("no-answer", "I got no answer, so I released nothing.")
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	keepHidden := map[int]bool{}
	switch answer {
	case "", "y", "yes":
	case "n", "no":
		return fail.New("not-approved", "Nothing released. Every listed header stays hidden.")
	default:
		for _, f := range strings.FieldsFunc(answer, func(r rune) bool { return r == ' ' || r == ',' }) {
			n, err := strconv.Atoi(f)
			if err != nil || n < 1 || n > len(hidden) {
				return fail.New("usage", "%q is not one of the numbers above. I released nothing. Run `standin headers` again.", f)
			}
			keepHidden[n] = true
		}
	}
	released := 0
	for i, h := range hidden {
		if !keepHidden[i+1] {
			set[store.HeaderKey(h.text)] = true
			released++
		}
	}
	if err := store.Ensure(privDir); err != nil {
		return err
	}
	if err := store.WriteAll([]store.Out{{Path: filepath.Join(privDir, store.HeadersFile), Data: store.MarshalReleasedHeaders(set), Perm: 0o600, Root: privDir}}); err != nil {
		return err
	}
	c.msg("Released %d of %d headers. Run `standin shape` again so the AI can read them. If the config already names a hidden column as [COLUMN_n], rename it to the header.", released, len(hidden))
	return nil
}
