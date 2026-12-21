package daff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// Format names a table serialization.
type Format string

const (
	CSV      Format = "csv"
	TSV      Format = "tsv"
	JSON     Format = "json"  // array of objects or array of arrays
	JSONL    Format = "jsonl" // one object or array per line
	Markdown Format = "markdown"
)

// ParseFormat resolves a user-supplied format name (with common aliases).
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(s) {
	case "csv":
		return CSV, nil
	case "tsv", "tab":
		return TSV, nil
	case "json":
		return JSON, nil
	case "jsonl", "ndjson", "jsonlines":
		return JSONL, nil
	case "markdown", "md":
		return Markdown, nil
	}
	return "", fmt.Errorf("unknown format %q (expected csv, tsv, json, jsonl or markdown)", s)
}

// DetectFormat guesses a format from the file extension and, failing that,
// from the content.
func DetectFormat(name string, data []byte) Format {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv":
		return CSV
	case ".tsv", ".tab":
		return TSV
	case ".json":
		return JSON
	case ".jsonl", ".ndjson":
		return JSONL
	case ".md", ".markdown":
		return Markdown
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return CSV
	}
	switch trimmed[0] {
	case '{', '[':
		return JSON
	case '|':
		return Markdown
	}
	first, _, _ := bytes.Cut(trimmed, []byte("\n"))
	if bytes.Contains(first, []byte("\t")) && !bytes.Contains(first, []byte(",")) {
		return TSV
	}
	return CSV
}

// Read parses data in the given format. delim overrides the field delimiter
// of CSV/TSV (0 means the format's default). hasHeader=false treats the first
// row as data; it has no effect on JSON objects, whose keys are the header.
func Read(data []byte, f Format, delim rune, hasHeader bool) (*Table, error) {
	switch f {
	case JSON, JSONL:
		return readJSON(data, hasHeader)
	case Markdown:
		return readMarkdown(data, hasHeader), nil
	case TSV:
		if delim == 0 {
			delim = '\t'
		}
	default:
		if delim == 0 {
			delim = ','
		}
	}
	return ReadTable(bytes.NewReader(data), delim, hasHeader)
}

// --- JSON / JSON Lines ---------------------------------------------------

// readJSON accepts any of: an array of objects, an array of arrays, or a
// stream of whitespace/newline separated objects or arrays (JSON Lines). With
// objects the header is the union of keys in first-seen order; with arrays the
// first array is the header unless hasHeader is false. null becomes an empty
// cell; nested arrays/objects become compact JSON text.
func readJSON(data []byte, hasHeader bool) (*Table, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var vals []json.RawMessage
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("invalid JSON: %v", err)
		}
		vals = append(vals, bytes.TrimSpace(raw))
	}
	rows := vals
	if len(vals) == 1 && vals[0][0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(vals[0], &elems); err != nil {
			return nil, fmt.Errorf("invalid JSON: %v", err)
		}
		// An array of rows, versus a single row (JSON Lines with one array).
		isTable := true
		for _, e := range elems {
			if c := bytes.TrimSpace(e)[0]; c != '{' && c != '[' {
				isTable = false
				break
			}
		}
		if isTable {
			rows = rows[:0]
			for _, e := range elems {
				rows = append(rows, bytes.TrimSpace(e))
			}
		}
	}

	objs, arrs := 0, 0
	for i, r := range rows {
		switch r[0] {
		case '{':
			objs++
		case '[':
			arrs++
		default:
			return nil, fmt.Errorf("row %d is not a JSON object or array", i+1)
		}
	}
	if objs > 0 && arrs > 0 {
		return nil, fmt.Errorf("cannot mix JSON objects and arrays as rows")
	}

	var recs [][]string
	if objs > 0 {
		var header []string
		col := map[string]int{}
		type obj struct {
			keys []string
			vals []json.RawMessage
		}
		parsed := make([]obj, len(rows))
		for i, r := range rows {
			keys, vs, err := parseObject(r)
			if err != nil {
				return nil, fmt.Errorf("row %d: %v", i+1, err)
			}
			parsed[i] = obj{keys, vs}
			for _, k := range keys {
				if _, ok := col[k]; !ok {
					col[k] = len(header)
					header = append(header, k)
				}
			}
		}
		recs = append(recs, header)
		for _, o := range parsed {
			rec := make([]string, len(header))
			for i, k := range o.keys {
				rec[col[k]] = jsonCell(o.vals[i])
			}
			recs = append(recs, rec)
		}
		return buildTable(recs, true), nil
	}
	for i, r := range rows {
		var cells []json.RawMessage
		if err := json.Unmarshal(r, &cells); err != nil {
			return nil, fmt.Errorf("row %d: %v", i+1, err)
		}
		rec := make([]string, len(cells))
		for j, c := range cells {
			rec[j] = jsonCell(c)
		}
		recs = append(recs, rec)
	}
	return buildTable(recs, hasHeader), nil
}

// parseObject returns an object's keys and values in document order (a Go map
// would lose the column order). A repeated key keeps its last value.
func parseObject(raw json.RawMessage) ([]string, []json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	var keys []string
	var vals []json.RawMessage
	seen := map[string]int{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		k := t.(string)
		if i, dup := seen[k]; dup {
			vals[i] = v
			continue
		}
		seen[k] = len(keys)
		keys = append(keys, k)
		vals = append(vals, v)
	}
	return keys, vals, nil
}

func jsonCell(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	case 'n':
		return ""
	case '{', '[':
		var b bytes.Buffer
		if json.Compact(&b, raw) == nil {
			return b.String()
		}
	}
	return string(raw) // numbers (text preserved, e.g. 1.50) and true/false
}

// --- Markdown ------------------------------------------------------------

var mdSeparator = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$`)

// readMarkdown reads the first pipe table in data. The |---|---| line under
// the header is dropped; \| and <br> in cells are unescaped.
func readMarkdown(data []byte, hasHeader bool) *Table {
	var recs [][]string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "|") {
			if len(recs) > 0 {
				break // end of the table
			}
			continue
		}
		if len(recs) == 1 && mdSeparator.MatchString(line) {
			continue
		}
		recs = append(recs, splitMarkdownRow(line))
	}
	return buildTable(recs, hasHeader)
}

func splitMarkdownRow(line string) []string {
	line = strings.TrimPrefix(line, "|")
	if strings.HasSuffix(line, "|") && !strings.HasSuffix(line, `\|`) {
		line = line[:len(line)-1]
	}
	var cells []string
	var cur strings.Builder
	flush := func() {
		s := strings.TrimSpace(cur.String())
		cells = append(cells, strings.ReplaceAll(s, "<br>", "\n"))
		cur.Reset()
	}
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cur.WriteByte('|')
			i++
		case line[i] == '|':
			flush()
		default:
			cur.WriteByte(line[i])
		}
	}
	flush()
	return cells
}
