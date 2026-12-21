package daff

import (
	"bytes"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func tbl(t *testing.T, s string) *Table {
	t.Helper()
	tb, err := ReadTable(strings.NewReader(s), ',', true)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func diffOf(t *testing.T, a, b string, opts Options, ctx int) [][]string {
	t.Helper()
	al, err := Align(tbl(t, a), tbl(t, b), opts)
	if err != nil {
		t.Fatal(err)
	}
	return al.Diff(ctx).Rows
}

func check(t *testing.T, got, want [][]string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}
}

func TestIdentical(t *testing.T) {
	al, _ := Align(tbl(t, "a,b\n1,2\n"), tbl(t, "a,b\n1,2\n"), Options{})
	if d := al.Diff(3); !d.Identical || len(d.Rows) != 0 {
		t.Fatalf("expected identical, got %v", d.Rows)
	}
}

func TestRowInsertDeleteModify(t *testing.T) {
	got := diffOf(t, "id,v\n1,a\n2,b\n3,c\n", "id,v\n1,a\n2,B\n4,d\n", Options{}, -1)
	check(t, got, [][]string{
		{"@@", "id", "v"},
		{"", "1", "a"},
		{"->", "2", "b->B"},
		{"---", "3", "c"},
		{"+++", "4", "d"},
	})
}

func TestContextEllipsis(t *testing.T) {
	var a, b strings.Builder
	a.WriteString("n\n")
	b.WriteString("n\n")
	for i := 0; i < 20; i++ {
		a.WriteString("r" + string(rune('a'+i)) + "\n")
		if i == 10 {
			b.WriteString("new\n")
		}
		b.WriteString("r" + string(rune('a'+i)) + "\n")
	}
	got := diffOf(t, a.String(), b.String(), Options{}, 1)
	check(t, got, [][]string{
		{"@@", "n"},
		{"...", "..."},
		{"", "rj"},
		{"+++", "new"},
		{"", "rk"},
		{"...", "..."},
	})
}

func TestColumnChanges(t *testing.T) {
	got := diffOf(t,
		"bridge,designer,length\nBrooklyn,Roebling,1595\nManhattan,Lindenthal,1470\n",
		"bridge,opened,lead designer\nBrooklyn,1883,Roebling\nManhattan,1909,Lindenthal\n",
		Options{}, -1)
	check(t, got, [][]string{
		{"!", "", "+++", "(designer)", "---"},
		{"@@", "bridge", "opened", "lead designer", "length"},
		{"+", "Brooklyn", "1883", "Roebling", "1595"},
		{"+", "Manhattan", "1909", "Lindenthal", "1470"},
	})
}

func TestMovedColumn(t *testing.T) {
	got := diffOf(t, "a,b,c\n1,2,3\n", "b,c,a\n2,3,1\n", Options{}, -1)
	check(t, got, [][]string{
		{"!", "", "", ":"},
		{"@@", "b", "c", "a"},
		{"", "2", "3", "1"},
	})
}

func TestKeyedMovedAndDeleted(t *testing.T) {
	got := diffOf(t, "id,v\n1,a\n2,b\n3,c\n", "id,v\n3,c\n1,a\n", Options{Keys: []string{"id"}}, -1)
	// 1 stays in the longest in-order run; 3 moved before it, 2 was deleted.
	check(t, got, [][]string{
		{"@@", "id", "v"},
		{":", "3", "c"},
		{"", "1", "a"},
		{"---", "2", "b"},
	})
}

func TestKeyedModifiedSurvivesReorder(t *testing.T) {
	got := diffOf(t, "id,v\n1,a\n2,b\n", "id,v\n2,x\n1,a\n", Options{Keys: []string{"id"}}, -1)
	check(t, got, [][]string{
		{"@@", "id", "v"},
		{"->", "2", "b->x"},
		{"", "1", "a"},
	})
}

func TestSeparatorEscalation(t *testing.T) {
	got := diffOf(t, "k,v\n1,a->b\n", "k,v\n1,White-->Pale\n", Options{}, -1)
	check(t, got, [][]string{
		{"@@", "k", "v"},
		{"--->", "1", "a->b--->White-->Pale"},
	})
}

func TestNullEscaping(t *testing.T) {
	got := diffOf(t, "k,v\n1,NULL\n2,_NULL\n", "k,v\n1,NULL\n2,_NULL\n3,x\n", Options{}, -1)
	check(t, got, [][]string{
		{"@@", "k", "v"},
		{"", "1", "_NULL"},
		{"", "2", "__NULL"},
		{"+++", "3", "x"},
	})
}

func TestIgnoreFlags(t *testing.T) {
	al, _ := Align(tbl(t, "a,b\nHello  World,x\n"), tbl(t, "a,b\nhello world,x\n"),
		Options{IgnoreCase: true, IgnoreSpaceChange: true})
	if !al.Diff(3).Identical {
		t.Error("expected identical with -i -b")
	}
	al, _ = Align(tbl(t, "a\nHello\n"), tbl(t, "a\nhello\n"), Options{})
	if al.Diff(3).Identical {
		t.Error("expected a difference without -i")
	}
}

func TestDuplicateRowsAndEmptyTables(t *testing.T) {
	got := diffOf(t, "a\nx\nx\nx\n", "a\nx\nx\n", Options{}, -1)
	check(t, got, [][]string{{"@@", "a"}, {"", "x"}, {"", "x"}, {"---", "x"}})
	got = diffOf(t, "a,b\n", "a,b\n1,2\n", Options{}, -1)
	check(t, got, [][]string{{"@@", "a", "b"}, {"+++", "1", "2"}})
}

func TestMissingKey(t *testing.T) {
	_, err := Align(tbl(t, "a\n1\n"), tbl(t, "a\n1\n"), Options{Keys: []string{"zzz"}})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestNoHeaderAndRagged(t *testing.T) {
	tb, err := ReadTable(strings.NewReader("1,2\n3\n4,5,6\n"), ',', false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tb.Header, []string{"A", "B", "C"}) || len(tb.Rows) != 3 || tb.Rows[1][1] != "" {
		t.Errorf("unexpected table %+v", tb)
	}
}

func TestLargeInputUsesPatience(t *testing.T) {
	// First and last rows differ so trimming can't shrink the problem; the
	// middle (5000x5001 > lcsDPLimit) must go through patience anchoring.
	var a, b strings.Builder
	a.WriteString("id\nfirst-old\n")
	b.WriteString("id\nfirst-new\n")
	for i := 0; i < 5000; i++ {
		s := "row-" + strconv.Itoa(i) + "\n"
		a.WriteString(s)
		if i == 2500 {
			b.WriteString("inserted\n")
		}
		b.WriteString(s)
	}
	a.WriteString("last-old\n")
	b.WriteString("last-new\n")
	al, err := Align(tbl(t, a.String()), tbl(t, b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var ins, del, mod int
	for _, p := range al.Rows {
		switch {
		case p.L < 0:
			ins++
		case p.R < 0:
			del++
		case al.RowModified(p):
			mod++
		}
	}
	// "first-old"/"first-new" share no cells, so they are a delete + insert.
	if ins != 3 || del != 2 || mod != 0 {
		t.Errorf("ins=%d del=%d mod=%d, want 3/2/0", ins, del, mod)
	}
}

func TestUnified(t *testing.T) {
	al, _ := Align(tbl(t, "id,v\n1,a\n2,b\n3,c\n"), tbl(t, "id,v\n1,a\n2,B\n3,c\n"), Options{})
	var buf bytes.Buffer
	differs, err := al.WriteUnified(&buf, "old", "new", 1, ',', false)
	if err != nil || !differs {
		t.Fatal(differs, err)
	}
	want := "--- old\n+++ new\n@@ -2,3 +2,3 @@\n 1,a\n-2,b\n+2,B\n 3,c\n"
	if buf.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}
