package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) string {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func exec(stdin string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestCLI(t *testing.T) {
	d := t.TempDir()
	a := write(t, d, "a.csv", "id,v\n1,a\n2,b\n")
	b := write(t, d, "b.csv", "id,v\n1,a\n2,c\n")
	same := write(t, d, "same.csv", "id,v\n1,a\n2,b\n")
	tsv1 := write(t, d, "x.tsv", "id\tv\n1\ta\n")
	tsv2 := write(t, d, "y.tsv", "id\tv\n1\tb\n")

	cases := []struct {
		name   string
		stdin  string
		args   []string
		code   int
		stdout string // substring
		stderr string // substring
	}{
		{"identical", "", []string{a, same}, 0, "", ""},
		{"identical -s", "", []string{"-s", a, same}, 0, "are identical", ""},
		{"differ", "", []string{a, b}, 1, "@@,id,v\n,1,a\n->,2,b->c\n", ""},
		{"brief", "", []string{"-q", a, b}, 1, "differ", ""},
		{"unified", "", []string{"-u", "--label=old", "-L", "new", a, b}, 1, "--- old\n+++ new\n@@ -1,3 +1,3 @@\n id,v\n 1,a\n-2,b\n+2,c\n", ""},
		{"-U0", "", []string{"-U0", a, b}, 1, "@@ -3 +3 @@\n-2,b\n+2,c\n", ""},
		{"-U 0", "", []string{"-U", "0", a, b}, 1, "@@ -3 +3 @@", ""},
		{"stdin", "id,v\n1,a\n2,c\n", []string{a, "-"}, 1, "b->c", ""},
		{"stdin identical", "id,v\n1,a\n2,b\n", []string{"-", a}, 0, "", ""},
		{"tsv by extension", "", []string{tsv1, tsv2}, 1, "->\t", ""}, // modified row, tab separated
		{"delimiter", "", []string{"-d", ";", a, b}, 1, "", ""},
		{"key", "", []string{"-k", "id", a, b}, 1, "->,2,b->c", ""},
		{"bad key", "", []string{"-k", "nope", a, b}, 2, "", "not present in both"},
		{"missing file", "", []string{a, filepath.Join(d, "nope.csv")}, 2, "", "no such file"},
		{"one operand", "", []string{a}, 2, "", "missing operand"},
		{"three operands", "", []string{a, b, a}, 2, "", "extra operand"},
		{"bad option", "", []string{"--bogus", a, b}, 2, "", "unrecognized option"},
		{"abbrev long option", "", []string{"--brie", a, b}, 1, "differ", ""},
		{"-- terminator", "", []string{"--", a, b}, 1, "->", ""},
		{"help", "", []string{"--help"}, 0, "Usage:", ""},
		{"version", "", []string{"-v"}, 0, "go-daff", ""},
		{"no-header", "", []string{"--no-header", a, b}, 1, "@@,A,B", ""},
		{"color always", "", []string{"--color", a, b}, 1, "\x1b[33m", ""},
		{"two stdin", "", []string{"-", "-"}, 2, "", "only one input"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := exec(c.stdin, c.args...)
			if code != c.code {
				t.Errorf("exit %d, want %d\nstdout=%q stderr=%q", code, c.code, out, errs)
			}
			if !strings.Contains(out, c.stdout) {
				t.Errorf("stdout %q lacks %q", out, c.stdout)
			}
			if !strings.Contains(errs, c.stderr) {
				t.Errorf("stderr %q lacks %q", errs, c.stderr)
			}
		})
	}
}

func TestOutputFile(t *testing.T) {
	d := t.TempDir()
	a := write(t, d, "a.csv", "id\n1\n")
	b := write(t, d, "b.csv", "id\n2\n")
	o := filepath.Join(d, "out.csv")
	if code, out, _ := exec("", "-o", o, a, b); code != 1 || out != "" {
		t.Fatalf("code=%d out=%q", code, out)
	}
	got, _ := os.ReadFile(o)
	if !strings.Contains(string(got), "+++,2") {
		t.Errorf("unexpected file: %s", got)
	}
}
