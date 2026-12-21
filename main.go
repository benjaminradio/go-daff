// Command daff compares two CSV/TSV tables the way diff(1) compares text
// files, producing output in the Tabular Diff Format.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/benjaminradio/go-daff/daff"
)

const version = "0.1.0"

const usage = `Usage: daff [OPTION]... FILE1 FILE2
Compare two tables by rows and columns and print the differences in the
Tabular Diff Format (https://specs.frictionlessdata.io/tabular-diff/).
Reads CSV, TSV, JSON (array of objects or of arrays), JSON Lines (objects or
arrays) and Markdown tables; the format is detected from the file extension or
content, and the two files may use different formats. Use '-' for standard
input.

Output format
  -f, --format=FMT           csv (default), tsv, json, markdown or unified
  -u                         same as --format=unified
  -U, --unified[=NUM]        --format=unified, with NUM rows of context
  -C, --context=NUM          rows of unchanged context to show (default 3)
      --full                 show every row, with no '...' elisions
      --color[=WHEN]         colorize: auto (default), always, never
  -L, --label=LABEL          label for FILE1 / FILE2 in unified output (repeatable)
  -o, --output=FILE          write to FILE instead of standard output

Comparison
  -k, --key=COLS             align rows by these key columns (comma separated,
                             repeatable) instead of by content
  -i, --ignore-case          ignore case differences in cells
  -b, --ignore-space-change  ignore changes in the amount of white space
  -w, --ignore-all-space     ignore all white space

Input
      --input-format=FMT     csv, tsv, json, jsonl or markdown (default: detect)
  -d, --delimiter=CHAR       field delimiter for delimited text (also used for
                             csv/unified output); implies --input-format=csv
      --tsv                  tab-separated input and output
      --no-header            the first row/array is data, not column names
                             (JSON objects always use their keys as columns)

Reporting
  -q, --brief                report only whether the tables differ
  -s, --report-identical-files  report when the tables are the same

  -v, --version              output version information
  -h, --help                 display this help

Exit status is 0 if the tables are the same, 1 if they differ, 2 if trouble.

Tabular diff cheat sheet: the first column holds the row action ('@@' header,
'!' schema, '+++' inserted, '---' deleted, '->' modified, ':' moved, '...'
rows omitted). A modified cell is written 'old->new'. In the schema row '+++'
and '---' mark inserted and deleted columns and '(old)' a renamed column.
`

type argKind int

const (
	argNone argKind = iota
	argRequired
	argOptional // long options only: --name[=value]
)

type optSpec struct {
	short byte
	long  string
	arg   argKind
	name  string
}

var optSpecs = []optSpec{
	{'u', "", argNone, "unified"},
	{'U', "", argRequired, "unified"},
	{0, "unified", argOptional, "unified"},
	{'f', "format", argRequired, "format"},
	{0, "input-format", argRequired, "input-format"},
	{'C', "context", argRequired, "context"},
	{0, "full", argNone, "full"},
	{0, "color", argOptional, "color"},
	{'L', "label", argRequired, "label"},
	{'o', "output", argRequired, "output"},
	{'k', "key", argRequired, "key"},
	{'i', "ignore-case", argNone, "ignore-case"},
	{'b', "ignore-space-change", argNone, "ignore-space-change"},
	{'w', "ignore-all-space", argNone, "ignore-all-space"},
	{'d', "delimiter", argRequired, "delimiter"},
	{0, "tsv", argNone, "tsv"},
	{0, "no-header", argNone, "no-header"},
	{'q', "brief", argNone, "brief"},
	{'s', "report-identical-files", argNone, "report-identical-files"},
	{'v', "version", argNone, "version"},
	{'h', "help", argNone, "help"},
}

type config struct {
	format      string // output: "" (csv, or tsv if the first input is), csv, tsv, json, markdown, unified
	inFormat    daff.Format
	context     int // -1: everything
	color       string
	labels      []string
	output      string
	keys        []string
	opts        daff.Options
	delim       string
	tsv         bool
	noHeader    bool
	brief       bool
	reportSame  bool
	showVersion bool
	showHelp    bool
	files       []string
}

type usageError string

func (e usageError) Error() string { return string(e) }

func findLong(name string) (optSpec, error) {
	var hits []optSpec
	for _, o := range optSpecs {
		if o.long == name {
			return o, nil
		}
		if o.long != "" && strings.HasPrefix(o.long, name) {
			hits = append(hits, o)
		}
	}
	switch len(hits) {
	case 0:
		return optSpec{}, usageError(fmt.Sprintf("unrecognized option '--%s'", name))
	case 1:
		return hits[0], nil
	}
	names := make([]string, len(hits))
	for i, h := range hits {
		names[i] = "--" + h.long
	}
	return optSpec{}, usageError(fmt.Sprintf("option '--%s' is ambiguous; possibilities: %s", name, strings.Join(names, " ")))
}

func findShort(c byte) (optSpec, error) {
	for _, o := range optSpecs {
		if o.short == c {
			return o, nil
		}
	}
	return optSpec{}, usageError(fmt.Sprintf("invalid option -- '%c'", c))
}

func parseArgs(args []string) (*config, error) {
	cfg := &config{context: 3, color: "auto"}
	apply := func(o optSpec, val string, hasVal bool) error {
		switch o.name {
		case "unified":
			cfg.format = "unified"
			if hasVal {
				n, err := strconv.Atoi(val)
				if err != nil || n < 0 {
					return usageError(fmt.Sprintf("invalid context length '%s'", val))
				}
				cfg.context = n
			}
		case "format":
			switch v := strings.ToLower(val); v {
			case "csv", "tsv", "json", "markdown", "unified":
				cfg.format = v
			case "md":
				cfg.format = "markdown"
			default:
				return usageError(fmt.Sprintf("invalid format '%s' (expected csv, tsv, json, markdown or unified)", val))
			}
		case "input-format":
			f, err := daff.ParseFormat(val)
			if err != nil {
				return usageError(err.Error())
			}
			cfg.inFormat = f
		case "context":
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				return usageError(fmt.Sprintf("invalid context length '%s'", val))
			}
			cfg.context = n
		case "full":
			cfg.context = -1
		case "color":
			if !hasVal {
				val = "always"
			}
			switch val {
			case "auto", "always", "never":
				cfg.color = val
			case "yes", "force":
				cfg.color = "always"
			case "no", "none":
				cfg.color = "never"
			default:
				return usageError(fmt.Sprintf("invalid argument '%s' for '--color' (expected auto, always or never)", val))
			}
		case "label":
			if len(cfg.labels) == 2 {
				return usageError("too many file label options")
			}
			cfg.labels = append(cfg.labels, val)
		case "output":
			cfg.output = val
		case "key":
			for _, k := range strings.Split(val, ",") {
				if k = strings.TrimSpace(k); k != "" {
					cfg.keys = append(cfg.keys, k)
				}
			}
		case "ignore-case":
			cfg.opts.IgnoreCase = true
		case "ignore-space-change":
			cfg.opts.IgnoreSpaceChange = true
		case "ignore-all-space":
			cfg.opts.IgnoreAllSpace = true
		case "delimiter":
			cfg.delim = val
		case "tsv":
			cfg.tsv = true
		case "no-header":
			cfg.noHeader = true
		case "brief":
			cfg.brief = true
		case "report-identical-files":
			cfg.reportSame = true
		case "version":
			cfg.showVersion = true
		case "help":
			cfg.showHelp = true
		}
		return nil
	}

	onlyFiles := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case onlyFiles || a == "-" || !strings.HasPrefix(a, "-"):
			cfg.files = append(cfg.files, a)
		case a == "--":
			onlyFiles = true
		case strings.HasPrefix(a, "--"):
			name, val, hasVal := strings.Cut(a[2:], "=")
			o, err := findLong(name)
			if err != nil {
				return nil, err
			}
			switch o.arg {
			case argNone:
				if hasVal {
					return nil, usageError(fmt.Sprintf("option '--%s' doesn't allow an argument", o.long))
				}
			case argRequired:
				if !hasVal {
					if i+1 >= len(args) {
						return nil, usageError(fmt.Sprintf("option '--%s' requires an argument", o.long))
					}
					i++
					val, hasVal = args[i], true
				}
			}
			if err := apply(o, val, hasVal); err != nil {
				return nil, err
			}
		default: // cluster of short options, e.g. -qi or -U5
			for k := 1; k < len(a); k++ {
				o, err := findShort(a[k])
				if err != nil {
					return nil, err
				}
				if o.arg == argNone {
					if err := apply(o, "", false); err != nil {
						return nil, err
					}
					continue
				}
				val := a[k+1:]
				if val == "" {
					if i+1 >= len(args) {
						return nil, usageError(fmt.Sprintf("option requires an argument -- '%c'", o.short))
					}
					i++
					val = args[i]
				}
				if err := apply(o, val, true); err != nil {
					return nil, err
				}
				break
			}
		}
	}
	return cfg, nil
}

func parseDelim(s string) (rune, error) {
	switch strings.ToLower(s) {
	case "\\t", "tab":
		return '\t', nil
	case "comma":
		return ',', nil
	case "semicolon":
		return ';', nil
	case "pipe":
		return '|', nil
	}
	rs := []rune(s)
	if len(rs) != 1 || rs[0] == '"' || rs[0] == '\n' || rs[0] == '\r' {
		return 0, usageError(fmt.Sprintf("invalid delimiter '%s'", s))
	}
	return rs[0], nil
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cfg, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "daff: %v\nTry 'daff --help' for more information.\n", err)
		return 2
	}
	if cfg.showHelp {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if cfg.showVersion {
		fmt.Fprintf(stdout, "daff (go-daff) %s\n", version)
		return 0
	}
	if len(cfg.files) != 2 {
		if len(cfg.files) < 2 {
			fmt.Fprintf(stderr, "daff: missing operand after '%s'\n", append([]string{"daff"}, cfg.files...)[len(cfg.files)])
		} else {
			fmt.Fprintf(stderr, "daff: extra operand '%s'\n", cfg.files[2])
		}
		fmt.Fprintln(stderr, "Try 'daff --help' for more information.")
		return 2
	}
	if cfg.files[0] == "-" && cfg.files[1] == "-" {
		return report(stderr, "daff: only one input can be standard input")
	}

	// Delimiter: explicit flag > --tsv > the format's default.
	var explicit rune
	switch {
	case cfg.delim != "":
		if explicit, err = parseDelim(cfg.delim); err != nil {
			return report(stderr, "daff: %v", err)
		}
	case cfg.tsv:
		explicit = '\t'
	}
	var leftFormat daff.Format
	load := func(path string, first bool) (*daff.Table, error) {
		var data []byte
		if path == "-" {
			data, err = io.ReadAll(stdin)
		} else {
			var st os.FileInfo
			if st, err = os.Stat(path); err == nil && st.IsDir() {
				return nil, fmt.Errorf("%s: Is a directory", path)
			}
			if err == nil {
				data, err = os.ReadFile(path)
			}
		}
		if err != nil {
			var pe *os.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			return nil, fmt.Errorf("%s: %v", path, err)
		}
		format, detected := cfg.inFormat, false
		switch {
		case format != "":
		case explicit != 0:
			format = daff.CSV // -d / --tsv: delimited text
		default:
			format, detected = daff.DetectFormat(path, data), true
		}
		if first {
			leftFormat = format
		}
		t, err := daff.Read(data, format, explicit, !cfg.noHeader)
		if err != nil {
			hint := ""
			if detected {
				hint = fmt.Sprintf(" (read as %s; use --input-format to override)", format)
			}
			return nil, fmt.Errorf("%s: %v%s", path, err, hint)
		}
		return t, nil
	}
	local, err := load(cfg.files[0], true)
	if err != nil {
		return report(stderr, "daff: %v", err)
	}
	remote, err := load(cfg.files[1], false)
	if err != nil {
		return report(stderr, "daff: %v", err)
	}
	// Output delimiter for csv/tsv/unified output.
	outFormat, outDelim := cfg.format, ','
	switch {
	case outFormat == "tsv":
		outFormat, outDelim = "csv", '\t'
	case explicit != 0:
		outDelim = explicit
	case leftFormat == daff.TSV:
		outDelim = '\t'
	}
	cfg.opts.Keys = cfg.keys
	al, err := daff.Align(local, remote, cfg.opts)
	if err != nil {
		return report(stderr, "daff: %v", err)
	}

	out := stdout
	var outFile *os.File
	if cfg.output != "" {
		if outFile, err = os.Create(cfg.output); err != nil {
			return report(stderr, "daff: %v", err)
		}
		defer outFile.Close()
		out = outFile
	}
	bw := bufio.NewWriter(out)
	color := cfg.color == "always"
	if cfg.color == "auto" && cfg.output == "" && os.Getenv("NO_COLOR") == "" {
		if f, ok := stdout.(*os.File); ok {
			color = isTerminal(f)
		}
	}

	differs := false
	switch {
	case cfg.brief:
		d := al.Diff(0)
		differs = !d.Identical
	case outFormat == "unified":
		labels := append([]string(nil), cfg.labels...)
		for len(labels) < 2 {
			labels = append(labels, cfg.files[len(labels)])
		}
		differs, err = al.WriteUnified(bw, labels[0], labels[1], cfg.context, outDelim, color)
	default:
		d := al.Diff(cfg.context)
		differs = !d.Identical
		switch outFormat {
		case "json":
			err = d.WriteJSON(bw, color)
		case "markdown":
			err = d.WriteMarkdown(bw, color)
		default:
			err = d.WriteTable(bw, outDelim, color)
		}
	}
	if err == nil {
		err = bw.Flush()
	}
	if err != nil {
		return report(stderr, "daff: write error: %v", err)
	}
	if differs {
		if cfg.brief {
			fmt.Fprintf(stdout, "Tables %s and %s differ\n", cfg.files[0], cfg.files[1])
		}
		return 1
	}
	if cfg.reportSame {
		fmt.Fprintf(stdout, "Tables %s and %s are identical\n", cfg.files[0], cfg.files[1])
	}
	return 0
}

func report(w io.Writer, format string, args ...any) int {
	fmt.Fprintf(w, format+"\n", args...)
	return 2
}
