// Package daff aligns and compares tables and renders the differences using
// the Tabular Diff Format (https://specs.frictionlessdata.io/tabular-diff/).
package daff

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"io"
)

// Table is an in-memory table. Every row has exactly len(Header) cells.
type Table struct {
	Header    []string
	Rows      [][]string
	HasHeader bool // false when Header holds generated names (A, B, C ...)
}

// ColName returns a spreadsheet-style column name: A, B, ... Z, AA, AB, ...
func ColName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// ReadTable parses delimited text. If hasHeader is false the first record is
// treated as data and column names are generated. Ragged rows are padded.
func ReadTable(r io.Reader, delim rune, hasHeader bool) (*Table, error) {
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && bytes.Equal(b, []byte{0xEF, 0xBB, 0xBF}) {
		br.Discard(3) // UTF-8 byte order mark
	}
	cr := csv.NewReader(br)
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	return buildTable(recs, hasHeader), nil
}

// buildTable turns raw records into a Table: it splits off the header (or
// generates column names) and pads ragged rows to a common width.
func buildTable(recs [][]string, hasHeader bool) *Table {
	t := &Table{HasHeader: hasHeader && len(recs) > 0}
	width := 0
	for _, rec := range recs {
		if len(rec) > width {
			width = len(rec)
		}
	}
	if t.HasHeader {
		t.Header = recs[0]
		recs = recs[1:]
	}
	for len(t.Header) < width {
		t.Header = append(t.Header, ColName(len(t.Header)))
	}
	for _, rec := range recs {
		row := make([]string, len(t.Header))
		copy(row, rec)
		t.Rows = append(t.Rows, row)
	}
	return t
}
