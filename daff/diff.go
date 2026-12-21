package daff

import "strings"

// Diff is a diff expressed as a table in the Tabular Diff Format.
type Diff struct {
	Rows      [][]string // schema row (optional), header row, then data rows
	Identical bool       // true if the tables have no differences (Rows is empty)
}

// escapeNull encodes a literal "NULL" (or an already escaped one) so that it
// is not mistaken for a null: NULL -> _NULL, _NULL -> __NULL, ...
func escapeNull(s string) string {
	if strings.TrimLeft(s, "_") == "NULL" {
		return "_" + s
	}
	return s
}

// separator picks the shortest "->", "-->", "--->" ... that occurs in none of
// the given cells, so that "old<sep>new" can always be split unambiguously.
func separator(cells []string) string {
	for n := 1; ; n++ {
		sep := strings.Repeat("-", n) + ">"
		clash := false
		for _, c := range cells {
			if strings.Contains(c, sep) {
				clash = true
				break
			}
		}
		if !clash {
			return sep
		}
	}
}

// Diff renders the alignment as a tabular diff. context is the number of
// unchanged rows kept around each change; a negative value keeps every row.
func (a *Alignment) Diff(context int) *Diff {
	l, r := a.Local, a.Remote
	schema := a.SchemaChanged()
	insertedCols := false
	for _, c := range a.Cols {
		if c.L < 0 {
			insertedCols = true
		}
	}

	type outRow struct {
		cells   []string
		changed bool
	}
	rows := make([]outRow, len(a.Rows))
	anyChange := false
	for k, p := range a.Rows {
		cells := make([]string, len(a.Cols)+1)
		var action string
		modified := a.RowModified(p)
		switch {
		case p.L < 0:
			action = "+++"
		case p.R < 0:
			action = "---"
		}
		var raw []string // unescaped values, used to choose a separator
		for ci, c := range a.Cols {
			var lv, rv string
			if p.L >= 0 && c.L >= 0 {
				lv = escapeNull(l.Rows[p.L][c.L])
			}
			if p.R >= 0 && c.R >= 0 {
				rv = escapeNull(r.Rows[p.R][c.R])
			}
			raw = append(raw, lv, rv)
			if p.R >= 0 && c.R >= 0 {
				cells[ci+1] = rv // current value
			} else {
				cells[ci+1] = lv // deleted row or deleted column: the old value
			}
		}
		if modified {
			sep := separator(raw)
			action = sep
			for ci, c := range a.Cols {
				if c.L >= 0 && c.R >= 0 && !a.cellsEqual(l.Rows[p.L][c.L], r.Rows[p.R][c.R]) {
					cells[ci+1] = escapeNull(l.Rows[p.L][c.L]) + sep + escapeNull(r.Rows[p.R][c.R])
				}
			}
		} else if action == "" {
			switch {
			case p.Moved:
				action = ":"
			case insertedCols:
				action = "+"
			}
		}
		cells[0] = action
		changed := p.L < 0 || p.R < 0 || modified || p.Moved
		anyChange = anyChange || changed
		rows[k] = outRow{cells, changed}
	}
	if !anyChange && !schema {
		return &Diff{Identical: true}
	}

	// Decide which rows to show.
	show := make([]bool, len(rows))
	if context < 0 {
		for i := range show {
			show[i] = true
		}
	} else {
		for i, row := range rows {
			if !row.changed {
				continue
			}
			for j := i - context; j <= i+context; j++ {
				if j >= 0 && j < len(rows) {
					show[j] = true
				}
			}
		}
		if !anyChange { // only the columns changed: show a few rows for orientation
			for i := 0; i < len(rows) && i < max(context, 1); i++ {
				show[i] = true
			}
		}
	}

	width := len(a.Cols) + 1
	ellipsis := func() []string {
		e := make([]string, width)
		for i := range e {
			e[i] = "..."
		}
		return e
	}
	d := &Diff{}
	if schema {
		s := make([]string, width)
		s[0] = "!"
		for ci, c := range a.Cols {
			switch {
			case c.L < 0:
				s[ci+1] = "+++"
			case c.R < 0:
				s[ci+1] = "---"
			case !a.cellsEqual(l.Header[c.L], r.Header[c.R]):
				s[ci+1] = "(" + l.Header[c.L] + ")"
			case c.Moved:
				s[ci+1] = ":"
			}
		}
		d.Rows = append(d.Rows, s)
	}
	h := make([]string, width)
	h[0] = "@@"
	for ci, c := range a.Cols {
		if c.R >= 0 {
			h[ci+1] = r.Header[c.R]
		} else {
			h[ci+1] = l.Header[c.L]
		}
	}
	d.Rows = append(d.Rows, h)
	skipping := false
	for i, row := range rows {
		if show[i] {
			d.Rows = append(d.Rows, row.cells)
			skipping = false
		} else if !skipping {
			d.Rows = append(d.Rows, ellipsis())
			skipping = true
		}
	}
	return d
}
