# go-daff

A `diff`-style command line tool that aligns and compares tables (CSV, TSV,
JSON, JSON Lines, Markdown).
Pure Go, standard library only. Output follows the
[Tabular Diff Format](https://specs.frictionlessdata.io/tabular-diff/)
([daff spec](https://paulfitz.github.io/daff-doc/spec.html)).

```
go build -o daff .
daff old.csv new.csv
```

```
$ daff -C1 old.csv new.csv
@@,bridge,designer,length
,Brooklyn,J. A. Roebling,1595
+++,Manhattan,G. Lindenthal,1470
->,Williamsburg,D. Duck->L. L. Buck,1600
,Queensborough,Palmer & Hornbostel,1182
...,...,...,...
,George Washington,O. H. Ammann,3500
---,Spamspan,S. Spamington,10000
```

## Formats

Input is detected from the file extension, or from the content when reading
standard input or an unknown extension; override with `--input-format`. The two
files may be in different formats, so `daff old.csv new.json` works.

| Format | Extensions | Notes |
|---|---|---|
| CSV / TSV | `.csv`, `.tsv`, `.tab` | any delimiter with `-d` (`;`, `\|`, `tab`, ...) |
| JSON | `.json` | array of objects (columns = union of keys, in first-seen order) or array of arrays (first array is the header unless `--no-header`) |
| JSON Lines | `.jsonl`, `.ndjson` | one object or one array per line; same rules as JSON |
| Markdown | `.md`, `.markdown` | the first pipe table; `\|` and `<br>` in cells are unescaped |

JSON details: `null` and missing keys are empty cells, numbers keep their
original text (`1.50` stays `1.50`), nested arrays/objects become compact JSON
text in a single cell, and objects and arrays can't be mixed as rows.

Output (`-f`) can be `csv` (default), `tsv`, `json` (the diff table as an array
of string arrays), `markdown`, or `unified`. With no `-f`, output is TSV if the
first input is TSV, else CSV. `unified` prints rows as CSV/TSV lines.

## Reading the output

The first column is the row action: `@@` header, `!` schema, `+++` inserted row,
`---` deleted row, `->` row with modified cells (written `old->new`; the arrow
gets longer, `-->`, `--->`, if the data itself contains `->`), `:` moved row,
`+` row in a table that gained columns, `...` rows omitted. The schema row
(only present when columns differ) marks `+++` inserted, `---` deleted,
`(oldname)` renamed and `:` moved columns. A literal cell `NULL` is escaped as
`_NULL` as the spec requires.

## Options

Modelled on `diff(1)`; short options can be combined (`-qi`, `-U5`) and long
options can be abbreviated (`--brief` → `--bri`).

| Option | Meaning |
|---|---|
| `-u`, `-U NUM`, `--unified[=NUM]` | line-oriented `diff -u` style output (`-`/`+` rows, `@@` hunks) |
| `-f`, `--format=FMT` | output: `csv` (default, the tabular diff), `tsv`, `json`, `markdown`, `unified` |
| `--input-format=FMT` | `csv`, `tsv`, `json`, `jsonl`, `markdown` (default: detect) |
| `-C NUM`, `--context=NUM` | unchanged rows of context (default 3) |
| `--full` | show every row, no `...` |
| `-k`, `--key=COLS` | align rows by key column(s) instead of by content; also detects moved rows |
| `-i`, `-b`, `-w` | ignore case / change in whitespace / all whitespace |
| `-d`, `--delimiter=C`, `--tsv` | delimiter for delimited text; implies `--input-format=csv` |
| `--no-header` | first row/array is data; columns are named A, B, C… (not for JSON objects) |
| `-q`, `-s` | brief report / report identical |
| `-L`, `--label` | labels for unified output |
| `-o`, `--output=FILE` | write to a file |
| `--color[=auto\|always\|never]` | colorize (auto = on a terminal, honours `NO_COLOR`) |

Use `-` for standard input. Exit status: `0` identical, `1` different, `2` error.

## How tables are aligned

* **Columns** match by name (duplicates match in order). Leftover columns whose
  values mostly overlap are reported as a rename, not a delete plus insert.
* **Rows** (no `--key`): longest common subsequence of rows over the shared
  columns; between exact matches, rows sharing at least half their non-empty
  cells are paired as a modified row, otherwise they are deleted/inserted.
  Reordered rows therefore show up as delete + insert; use `--key` to get `:`.
* **Rows** (`--key`): matched by key value (duplicates in order); the rest of
  the row may change freely. Rows are listed in the new file's order.

Not implemented: omitting unchanged *columns* (`...` in the schema row), and
applying a diff as a patch.

## Tests

```
go test ./...
```
