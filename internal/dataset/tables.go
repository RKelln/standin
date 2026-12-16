package dataset

import (
	"regexp"
	"strings"
)

// Table is a table found inside a longer text, such as a chat message or the
// output of a tool. Offsets are bytes in that text. Cells are trimmed and hold
// no quote marks; an empty cell has Start == End.
type Table struct {
	Kind  string // "markdown", "comma" or "tab"
	Head  [][2]int
	Cells [][][2]int // one list for each column, top to bottom
}

// numbered is a line number some tools put before each line they print.
var numbered = regexp.MustCompile(`^\s*\d+(?:\t|→)`)

type srcLine struct{ start, end int }

// Tables finds Markdown tables and pasted CSV or TSV rows. Unlike reading a
// file, it never refuses: rows that do not fit are left out, and the caller
// treats them as plain text.
func Tables(text string) []Table {
	var lines []srcLine
	for at := 0; at <= len(text); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			lines = append(lines, srcLine{at, len(text)})
			break
		}
		lines = append(lines, srcLine{at, at + end})
		at += end + 1
	}
	for i := range lines {
		if l := &lines[i]; l.end > l.start && text[l.end-1] == '\r' {
			l.end--
		}
	}
	// Line numbers count as such only when every line of a block has one.
	for i := 0; i < len(lines); {
		j := i
		for j < len(lines) && numbered.MatchString(text[lines[j].start:lines[j].end]) {
			j++
		}
		if j-i >= 2 {
			for k := i; k < j; k++ {
				lines[k].start += len(numbered.FindString(text[lines[k].start:lines[k].end]))
			}
		}
		i = j + 1
	}
	var out []Table
	for i := 0; i < len(lines); {
		t, n := markdownAt(text, lines[i:])
		if n == 0 {
			t, n = delimitedAt(text, lines[i:], ',', 3, "comma")
		}
		if n == 0 {
			t, n = delimitedAt(text, lines[i:], '\t', 2, "tab")
		}
		if n == 0 {
			i++
			continue
		}
		out = append(out, t)
		i += n
	}
	return out
}

func (t *Table) addRow(cells [][2]int) {
	for c, sp := range cells {
		t.Cells[c] = append(t.Cells[c], sp)
	}
}

func shift(spans [][2]int, by int) [][2]int {
	out := make([][2]int, len(spans))
	for i, s := range spans {
		out[i] = [2]int{s[0] + by, s[1] + by}
	}
	return out
}

func markdownAt(text string, lines []srcLine) (Table, int) {
	if len(lines) < 3 {
		return Table{}, 0
	}
	at := func(i int) string { return text[lines[i].start:lines[i].end] }
	if !hasPipe(at(0)) || !hasPipe(at(1)) || !sepRe.MatchString(at(1)) {
		return Table{}, 0
	}
	head := cellSpans(at(0))
	if len(cellSpans(at(1))) != len(head) {
		return Table{}, 0
	}
	t := Table{Kind: "markdown", Head: shift(head, lines[0].start), Cells: make([][][2]int, len(head))}
	n := 2
	for ; n < len(lines) && hasPipe(at(n)); n++ {
		row := cellSpans(at(n))
		if len(row) != len(head) {
			break
		}
		t.addRow(shift(row, lines[n].start))
	}
	if n == 2 {
		return Table{}, 0
	}
	return t, n
}

// delimitedAt reads a header and at least two rows, all with the same number
// of cells (minCols or more). A header cell that is empty, long or a sentence
// means prose with commas, not a table.
func delimitedAt(text string, lines []srcLine, sep byte, minCols int, kind string) (Table, int) {
	if len(lines) < 3 {
		return Table{}, 0
	}
	head, ok := splitCells(text, lines[0], sep)
	if !ok || len(head) < minCols {
		return Table{}, 0
	}
	for _, h := range head {
		name := text[h[0]:h[1]]
		if name == "" || len(name) > 40 || len(strings.Fields(name)) > 5 || strings.ContainsAny(name, "{}()[]=;<>") || strings.ContainsAny(name[len(name)-1:], ".!?") {
			return Table{}, 0
		}
	}
	t := Table{Kind: kind, Head: head, Cells: make([][][2]int, len(head))}
	n := 1
	for ; n < len(lines); n++ {
		row, ok := splitCells(text, lines[n], sep)
		if !ok || len(row) != len(head) {
			break
		}
		t.addRow(row)
	}
	if n < 3 {
		return Table{}, 0
	}
	return t, n
}

// splitCells splits one line on sep, minding "quoted, cells".
func splitCells(text string, l srcLine, sep byte) ([][2]int, bool) {
	var out [][2]int
	a, quoted := l.start, false
	cut := func(b int) {
		x, y := a, b
		for x < y && (text[x] == ' ' || text[x] == '\t') {
			x++
		}
		for y > x && (text[y-1] == ' ' || text[y-1] == '\t') {
			y--
		}
		if y-x >= 2 && text[x] == '"' && text[y-1] == '"' {
			x, y = x+1, y-1
		}
		out = append(out, [2]int{x, y})
		a = b + 1
	}
	for i := l.start; i < l.end; i++ {
		switch {
		case text[i] == '"':
			quoted = !quoted
		case text[i] == sep && !quoted:
			cut(i)
		}
	}
	cut(l.end)
	return out, !quoted
}
