package daff

import (
	"bytes"
	"reflect"
	"testing"
)

func read(t *testing.T, f Format, s string, hasHeader bool) *Table {
	t.Helper()
	tb, err := Read([]byte(s), f, 0, hasHeader)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func TestReadJSONShapes(t *testing.T) {
	want := &Table{Header: []string{"id", "name"}, Rows: [][]string{{"1", "a"}, {"2", "b"}}, HasHeader: true}
	for name, in := range map[string]string{
		"array of objects": `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`,
		"jsonl objects":    "{\"id\":1,\"name\":\"a\"}\n{\"id\":2,\"name\":\"b\"}\n",
		"array of arrays":  `[["id","name"],[1,"a"],[2,"b"]]`,
		"jsonl arrays":     "[\"id\",\"name\"]\n[1,\"a\"]\n[2,\"b\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := read(t, JSON, in, true); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestReadJSONValues(t *testing.T) {
	got := read(t, JSON, `[{"b":1.50,"a":"x","n":null,"t":true,"l":[1, 2],"o":{"k": "v"}},{"z":"late"}]`, true)
	// Key order is document order, with new keys appended; values keep their text.
	if !reflect.DeepEqual(got.Header, []string{"b", "a", "n", "t", "l", "o", "z"}) {
		t.Fatalf("header %v", got.Header)
	}
	if !reflect.DeepEqual(got.Rows[0], []string{"1.50", "x", "", "true", "[1,2]", `{"k":"v"}`, ""}) {
		t.Errorf("row0 %v", got.Rows[0])
	}
	if got.Rows[1][6] != "late" || got.Rows[1][0] != "" {
		t.Errorf("row1 %v", got.Rows[1])
	}
}

func TestReadJSONEdgeCases(t *testing.T) {
	if tb := read(t, JSON, `[]`, true); len(tb.Rows) != 0 || len(tb.Header) != 0 {
		t.Errorf("empty array: %+v", tb)
	}
	if tb := read(t, JSON, ``, true); len(tb.Rows) != 0 {
		t.Errorf("empty input: %+v", tb)
	}
	// A lone array of scalars is a single row, not a table.
	if tb := read(t, JSON, `[1,2,3]`, false); len(tb.Rows) != 1 || len(tb.Header) != 3 {
		t.Errorf("single row: %+v", tb)
	}
	// Mixed scalars and containers are also a single row, with a nested cell.
	if tb := read(t, JSON, `[{"a":1}, 5]`, false); len(tb.Rows) != 1 || tb.Rows[0][0] != `{"a":1}` {
		t.Errorf("mixed row: %+v", tb)
	}
	// Arrays without a header row.
	if tb := read(t, JSON, `[[1,2],[3,4]]`, false); tb.HasHeader || len(tb.Rows) != 2 || tb.Header[1] != "B" {
		t.Errorf("no header: %+v", tb)
	}
	for _, bad := range []string{`[{"a":1}, [1]]`, `{"a":`, `"str"`} {
		if _, err := Read([]byte(bad), JSON, 0, true); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestReadMarkdown(t *testing.T) {
	in := "intro text\n\n| id | name |\n|:---|---:|\n| 1 | a\\|b |\n| 2 | x<br>y |\n\ntrailing\n| 9 | 9 |\n"
	got := read(t, Markdown, in, true)
	want := &Table{Header: []string{"id", "name"}, Rows: [][]string{{"1", "a|b"}, {"2", "x\ny"}}, HasHeader: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	// No outer pipes.
	got = read(t, Markdown, "a | b\n--- | ---\n1 | 2\n", true)
	if !reflect.DeepEqual(got.Rows, [][]string{{"1", "2"}}) {
		t.Errorf("got %+v", got)
	}
}

func TestDetectFormat(t *testing.T) {
	for _, c := range []struct {
		name, data string
		want       Format
	}{
		{"a.json", "", JSON}, {"a.JSONL", "", JSONL}, {"a.ndjson", "", JSONL}, {"a.tsv", "", TSV},
		{"a.md", "", Markdown}, {"a.csv", "[x", CSV},
		{"-", `  [{"a":1}]`, JSON}, {"-", "| a |\n", Markdown}, {"-", "a\tb\n1\t2\n", TSV},
		{"-", "a,b\n1,2\n", CSV}, {"-", "", CSV}, {"data.txt", "a\tb,c\n", CSV},
	} {
		if got := DetectFormat(c.name, []byte(c.data)); got != c.want {
			t.Errorf("DetectFormat(%q, %q) = %s, want %s", c.name, c.data, got, c.want)
		}
	}
}

func TestWriteJSONAndMarkdown(t *testing.T) {
	al, _ := Align(tbl(t, "k,v\n1,a|b\n"), tbl(t, "k,v\n1,a|c\n"), Options{})
	d := al.Diff(-1)
	var js, md bytes.Buffer
	if err := d.WriteJSON(&js, false); err != nil {
		t.Fatal(err)
	}
	if want := "[\n  [\"@@\",\"k\",\"v\"],\n  [\"->\",\"1\",\"a|b->a|c\"]\n]\n"; js.String() != want {
		t.Errorf("json:\n%s", js.String())
	}
	if err := d.WriteMarkdown(&md, false); err != nil {
		t.Fatal(err)
	}
	if want := "| @@ | k | v |\n| --- | --- | --- |\n| -> | 1 | a\\|b->a\\|c |\n"; md.String() != want {
		t.Errorf("markdown:\n%s", md.String())
	}
	// The Markdown we write reads back to the same diff table.
	back := read(t, Markdown, md.String(), false)
	if !reflect.DeepEqual(back.Rows[len(back.Rows)-1], d.Rows[1]) {
		t.Errorf("round trip: %v vs %v", back.Rows, d.Rows)
	}
}
