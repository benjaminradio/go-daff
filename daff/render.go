package daff

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
	ansiFaint   = "\x1b[2m"
)

func paint(on bool, code, s string) string {
	if !on {
		return s
	}
	return code + s + ansiReset
}

func encodeRow(cells []string, delim rune) string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = delim
	w.Write(cells)
	w.Flush()
	return strings.TrimSuffix(buf.String(), "\n")
}

// WriteTable writes the diff as delimited text (CSV by default). With color
// enabled each row is tinted by its action.
func (d *Diff) WriteTable(w io.Writer, delim rune, color bool) error {
	for _, row := range d.Rows {
		line := encodeRow(row, delim)
		switch act := row[0]; {
		case act == "+++":
			line = paint(color, ansiGreen, line)
		case act == "---":
			line = paint(color, ansiRed, line)
		case strings.HasSuffix(act, ">") && strings.HasPrefix(act, "-"):
			line = paint(color, ansiYellow, line)
		case act == ":" || act == "+":
			line = paint(color, ansiMagenta, line)
		case act == "@@" || act == "!":
			line = paint(color, ansiBold, line)
		case act == "...":
			line = paint(color, ansiFaint, line)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

type uline struct {
	tag  byte // ' ', '-' or '+'
	text string
}

// WriteUnified writes a line-oriented diff in the style of `diff -u`: rows
// removed or changed are prefixed with '-', rows added or changed with '+'.
// Line numbers are record numbers (the header is record 1). It returns
// whether any difference was found.
func (a *Alignment) WriteUnified(w io.Writer, labelL, labelR string, context int, delim rune, color bool) (bool, error) {
	l, r := a.Local, a.Remote
	textsame := !a.SchemaChanged() // all rows render identically unless the columns changed
	var lines []uline
	var minus, plus []string
	flush := func() {
		for _, s := range minus {
			lines = append(lines, uline{'-', s})
		}
		for _, s := range plus {
			lines = append(lines, uline{'+', s})
		}
		minus, plus = nil, nil
	}
	if r.HasHeader || l.HasHeader {
		if textsame {
			lines = append(lines, uline{' ', encodeRow(r.Header, delim)})
		} else {
			minus = append(minus, encodeRow(l.Header, delim))
			plus = append(plus, encodeRow(r.Header, delim))
		}
	}
	for _, p := range a.Rows {
		switch {
		case p.R < 0:
			minus = append(minus, encodeRow(l.Rows[p.L], delim))
		case p.L < 0:
			plus = append(plus, encodeRow(r.Rows[p.R], delim))
		case !textsame || p.Moved || a.RowModified(p):
			minus = append(minus, encodeRow(l.Rows[p.L], delim))
			plus = append(plus, encodeRow(r.Rows[p.R], delim))
		default:
			flush()
			lines = append(lines, uline{' ', encodeRow(r.Rows[p.R], delim)})
		}
	}
	flush()

	// Running counts of old/new lines consumed before each line.
	oldBefore := make([]int, len(lines)+1)
	newBefore := make([]int, len(lines)+1)
	for i, ln := range lines {
		oldBefore[i+1], newBefore[i+1] = oldBefore[i], newBefore[i]
		if ln.tag != '+' {
			oldBefore[i+1]++
		}
		if ln.tag != '-' {
			newBefore[i+1]++
		}
	}
	var changes []int
	for i, ln := range lines {
		if ln.tag != ' ' {
			changes = append(changes, i)
		}
	}
	if len(changes) == 0 {
		return false, nil
	}
	if context < 0 {
		context = len(lines)
	}
	fmt.Fprintln(w, paint(color, ansiBold, "--- "+labelL))
	fmt.Fprintln(w, paint(color, ansiBold, "+++ "+labelR))
	for k := 0; k < len(changes); {
		start := max(changes[k]-context, 0)
		end := min(changes[k]+context+1, len(lines))
		k++
		for k < len(changes) && changes[k]-context <= end {
			end = min(changes[k]+context+1, len(lines))
			k++
		}
		oc, nc := oldBefore[end]-oldBefore[start], newBefore[end]-newBefore[start]
		os, ns := oldBefore[start]+1, newBefore[start]+1
		if oc == 0 {
			os--
		}
		if nc == 0 {
			ns--
		}
		fmt.Fprintln(w, paint(color, ansiCyan, fmt.Sprintf("@@ -%s +%s @@", rng(os, oc), rng(ns, nc))))
		for _, ln := range lines[start:end] {
			s := string(ln.tag) + ln.text
			switch ln.tag {
			case '-':
				s = paint(color, ansiRed, s)
			case '+':
				s = paint(color, ansiGreen, s)
			}
			if _, err := fmt.Fprintln(w, s); err != nil {
				return true, err
			}
		}
	}
	return true, nil
}

func rng(start, count int) string {
	if count == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}
