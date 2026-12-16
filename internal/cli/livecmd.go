package cli

import (
	"os"
	"path/filepath"

	"github.com/RKelln/standin/internal/fail"
	"github.com/RKelln/standin/internal/live"
	"github.com/RKelln/standin/internal/store"
)

// checkOrphans stops a new mapping from starting while scrubbed files from an
// old one are still there: their stand-ins would come to mean other values.
func (c *ctx) checkOrphans() error {
	entries, err := os.ReadDir(filepath.Join(c.project, "scrubbed"))
	if err != nil && !os.IsNotExist(err) {
		return fail.New("read", "I could not check the old scrubbed files safely.")
	}
	if len(entries) > 0 {
		return fail.New("mapping-missing", "Scrubbed files exist, but their mapping is missing. I stopped so old stand-ins are not given to different values. Ask the person to restore the matching private folder from a backup, or move the old scrubbed files away before starting a new mapping.")
	}
	return nil
}

func runLive(c *ctx) error {
	if len(c.args) > 0 {
		return fail.New("usage", "standin live reads requests from another program and takes no file names.")
	}
	if c.env.StdinIsTerminal() || c.env.StdoutIsTerminal() {
		return fail.New("usage", "standin live talks to another program, not to a person. See docs/LIVE.md.")
	}
	dir, err := c.privateDir(true)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, store.MappingFile)); os.IsNotExist(err) {
		if err := c.checkOrphans(); err != nil {
			return err
		}
	}
	s, err := live.New(dir)
	if err != nil {
		return err
	}
	return s.Serve(c.env.Stdin, c.env.Stdout)
}
