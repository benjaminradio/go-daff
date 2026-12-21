package daff

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Options control how tables are compared.
type Options struct {
	Keys              []string // key columns; if empty rows are aligned by content
	IgnoreCase        bool
	IgnoreSpaceChange bool // treat runs of whitespace as one, ignore leading/trailing
	IgnoreAllSpace    bool
}

func (o Options) normalizer() func(string) string {
	return func(s string) string {
		if o.IgnoreAllSpace {
			s = strings.Join(strings.Fields(s), "")
		} else if o.IgnoreSpaceChange {
			s = strings.Join(strings.Fields(s), " ")
		}
		if o.IgnoreCase {
			s = strings.ToLower(s)
		}
		return s
	}
}

// Pair links an index in the local (old) table with one in the remote (new)
// table. L or R is -1 when the item exists on one side only.
type Pair struct {
	L, R  int
	Moved bool // present on both sides but in a different relative order
}

// Alignment is the result of matching the columns and rows of two tables.
// Cols and Rows are in output order: remote order, with local-only items
// placed after their nearest preceding local neighbour.
type Alignment struct {
	Local, Remote *Table
	Cols          []Pair
	Rows          []Pair

	opts Options
	norm func(string) string
}

// Align matches the columns and rows of local (old) against remote (new).
func Align(local, remote *Table, opts Options) (*Alignment, error) {
	a := &Alignment{Local: local, Remote: remote, opts: opts, norm: opts.normalizer()}
	a.alignColumns()
	if len(opts.Keys) > 0 {
		if err := a.alignRowsByKey(); err != nil {
			return nil, err
		}
	} else {
		a.alignRowsByContent()
	}
	return a, nil
}

// --- columns -------------------------------------------------------------

// Leftover columns whose distinct values overlap at least this much (Jaccard)
// are treated as a rename rather than a delete plus an insert.
const renameThreshold = 0.3

func (a *Alignment) alignColumns() {
	l, r := a.Local, a.Remote
	// Match by name; the n-th duplicate of a name matches the n-th duplicate.
	nameKey := func(seen map[string]int, h string) string {
		h = a.norm(h)
		n := seen[h]
		seen[h]++
		return h + "\x00" + strconv.Itoa(n)
	}
	byName := map[string]int{}
	seen := map[string]int{}
	for i, h := range l.Header {
		byName[nameKey(seen, h)] = i
	}
	rmatch := make([]int, len(r.Header)) // remote col -> local col
	lmatched := make([]bool, len(l.Header))
	seen = map[string]int{}
	for j, h := range r.Header {
		rmatch[j] = -1
		if i, ok := byName[nameKey(seen, h)]; ok {
			rmatch[j] = i
			lmatched[i] = true
		}
	}

	// Rename detection: pair leftover columns whose values mostly coincide.
	var ul, ur []int
	for i := range l.Header {
		if !lmatched[i] {
			ul = append(ul, i)
		}
	}
	for j := range r.Header {
		if rmatch[j] < 0 {
			ur = append(ur, j)
		}
	}
	if len(ul) > 0 && len(ur) > 0 {
		valueSet := func(rows [][]string, c int) map[string]bool {
			s := map[string]bool{}
			for _, row := range rows {
				if v := a.norm(row[c]); v != "" {
					s[v] = true
				}
			}
			return s
		}
		lsets := map[int]map[string]bool{}
		rsets := map[int]map[string]bool{}
		for _, i := range ul {
			lsets[i] = valueSet(l.Rows, i)
		}
		for _, j := range ur {
			rsets[j] = valueSet(r.Rows, j)
		}
		type cand struct {
			i, j  int
			score float64
		}
		var cands []cand
		for _, i := range ul {
			for _, j := range ur {
				inter := 0
				for v := range lsets[i] {
					if rsets[j][v] {
						inter++
					}
				}
				union := len(lsets[i]) + len(rsets[j]) - inter
				if union > 0 && float64(inter)/float64(union) >= renameThreshold {
					cands = append(cands, cand{i, j, float64(inter) / float64(union)})
				}
			}
		}
		sort.SliceStable(cands, func(x, y int) bool { return cands[x].score > cands[y].score })
		for _, c := range cands {
			if !lmatched[c.i] && rmatch[c.j] < 0 {
				lmatched[c.i] = true
				rmatch[c.j] = c.i
			}
		}
	}

	remoteOrder := make([]Pair, len(r.Header))
	for j := range r.Header {
		remoteOrder[j] = Pair{L: rmatch[j], R: j}
	}
	a.Cols = mergeLocalOnly(remoteOrder, len(l.Header))
	markMoved(a.Cols)
}

// mergeLocalOnly takes pairs in remote order and adds the local-only items,
// each directly after the nearest preceding local item.
func mergeLocalOnly(remoteOrder []Pair, nLocal int) []Pair {
	matched := make([]bool, nLocal)
	for _, p := range remoteOrder {
		if p.L >= 0 {
			matched[p.L] = true
		}
	}
	out := make([]Pair, 0, len(remoteOrder)+nLocal)
	i := 0
	for ; i < nLocal && !matched[i]; i++ {
		out = append(out, Pair{L: i, R: -1})
	}
	for _, p := range remoteOrder {
		out = append(out, p)
		if p.L >= 0 {
			for j := p.L + 1; j < nLocal && !matched[j]; j++ {
				out = append(out, Pair{L: j, R: -1})
			}
		}
	}
	return out
}

// markMoved flags matched pairs that are not part of the longest run keeping
// their original relative order.
func markMoved(ps []Pair) {
	var idx, seq []int
	for k, p := range ps {
		if p.L >= 0 && p.R >= 0 {
			idx = append(idx, k)
			seq = append(seq, p.L)
		}
	}
	stay := map[int]bool{}
	for _, k := range lis(seq) {
		stay[idx[k]] = true
	}
	for _, k := range idx {
		ps[k].Moved = !stay[k]
	}
}

// commonCols lists the column pairs present in both tables.
func (a *Alignment) commonCols() []Pair {
	var cp []Pair
	for _, c := range a.Cols {
		if c.L >= 0 && c.R >= 0 {
			cp = append(cp, c)
		}
	}
	return cp
}

// --- rows ----------------------------------------------------------------

func (a *Alignment) alignRowsByKey() error {
	cp := a.commonCols()
	var kc []Pair
	for _, name := range a.opts.Keys {
		n := a.norm(name)
		found := false
		for _, c := range cp {
			if a.norm(a.Local.Header[c.L]) == n || a.norm(a.Remote.Header[c.R]) == n {
				kc = append(kc, c)
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("key column %q is not present in both tables", name)
		}
	}
	l, r := a.Local, a.Remote
	lkeys := map[string][]int{}
	for i, row := range l.Rows {
		k := a.sig(row, kc, true)
		lkeys[k] = append(lkeys[k], i)
	}
	remoteOrder := make([]Pair, len(r.Rows))
	for j, row := range r.Rows {
		k := a.sig(row, kc, false)
		p := Pair{L: -1, R: j}
		if q := lkeys[k]; len(q) > 0 {
			p.L = q[0]
			lkeys[k] = q[1:]
		}
		remoteOrder[j] = p
	}
	a.Rows = mergeLocalOnly(remoteOrder, len(l.Rows))
	markMoved(a.Rows)
	return nil
}

// sig builds a collision-free signature of the given columns of a row.
func (a *Alignment) sig(row []string, cols []Pair, local bool) string {
	var sb strings.Builder
	for _, c := range cols {
		idx := c.R
		if local {
			idx = c.L
		}
		v := a.norm(row[idx])
		sb.WriteString(strconv.Itoa(len(v)))
		sb.WriteByte(':')
		sb.WriteString(v)
	}
	return sb.String()
}

const (
	rowMatchThreshold = 0.5
	gapDPLimit        = 2_000_000
	gapLookahead      = 8
)

func (a *Alignment) alignRowsByContent() {
	l, r := a.Local, a.Remote
	cp := a.commonCols()
	intern := map[string]int{}
	ids := func(rows [][]string, local bool) []int {
		out := make([]int, len(rows))
		for i, row := range rows {
			s := a.sig(row, cp, local)
			id, ok := intern[s]
			if !ok {
				id = len(intern)
				intern[s] = id
			}
			out[i] = id
		}
		return out
	}
	la, rb := ids(l.Rows, true), ids(r.Rows, false)
	anchors := lcs(la, rb)
	i, j := 0, 0
	for _, p := range append(anchors, [2]int{len(l.Rows), len(r.Rows)}) {
		a.pairGap(cp, i, p[0], j, p[1])
		if p[0] < len(l.Rows) {
			a.Rows = append(a.Rows, Pair{L: p[0], R: p[1]})
		}
		i, j = p[0]+1, p[1]+1
	}
}

// similarity is the share of non-empty cells that agree between two rows.
func (a *Alignment) similarity(cp []Pair, li, ri int) float64 {
	same, total := 0, 0
	lrow, rrow := a.Local.Rows[li], a.Remote.Rows[ri]
	for _, c := range cp {
		lv, rv := a.norm(lrow[c.L]), a.norm(rrow[c.R])
		if lv == "" && rv == "" {
			continue
		}
		total++
		if lv == rv {
			same++
		}
	}
	if total == 0 {
		return 1
	}
	return float64(same) / float64(total)
}

// pairGap aligns the unmatched local rows [i0,i1) with remote rows [j0,j1):
// sufficiently similar rows are paired (a modified row), the rest are
// reported as deleted or inserted.
func (a *Alignment) pairGap(cp []Pair, i0, i1, j0, j1 int) {
	del := func(i int) { a.Rows = append(a.Rows, Pair{L: i, R: -1}) }
	ins := func(j int) { a.Rows = append(a.Rows, Pair{L: -1, R: j}) }
	pair := func(i, j int) { a.Rows = append(a.Rows, Pair{L: i, R: j}) }
	n, m := i1-i0, j1-j0
	switch {
	case n == 0:
		for j := j0; j < j1; j++ {
			ins(j)
		}
		return
	case m == 0:
		for i := i0; i < i1; i++ {
			del(i)
		}
		return
	}
	if n*m <= gapDPLimit {
		w := m + 1
		dp := make([]float64, (n+1)*w)
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				best := dp[(i+1)*w+j]
				if v := dp[i*w+j+1]; v > best {
					best = v
				}
				if s := a.similarity(cp, i0+i, j0+j); s >= rowMatchThreshold {
					if v := s + dp[(i+1)*w+j+1]; v > best {
						best = v
					}
				}
				dp[i*w+j] = best
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			cur := dp[i*w+j]
			if s := a.similarity(cp, i0+i, j0+j); s >= rowMatchThreshold && s+dp[(i+1)*w+j+1] == cur {
				pair(i0+i, j0+j)
				i++
				j++
			} else if dp[(i+1)*w+j] == cur {
				del(i0 + i)
				i++
			} else {
				ins(j0 + j)
				j++
			}
		}
		for ; i < n; i++ {
			del(i0 + i)
		}
		for ; j < m; j++ {
			ins(j0 + j)
		}
		return
	}
	// Large gap: walk both sides in step, resynchronising within a short window.
	i, j := i0, j0
	for i < i1 && j < j1 {
		if a.similarity(cp, i, j) >= rowMatchThreshold {
			pair(i, j)
			i++
			j++
			continue
		}
		found := false
		for d := 1; d <= gapLookahead && !found; d++ {
			if j+d < j1 && a.similarity(cp, i, j+d) >= rowMatchThreshold {
				for k := 0; k < d; k++ {
					ins(j + k)
				}
				j += d
				found = true
			} else if i+d < i1 && a.similarity(cp, i+d, j) >= rowMatchThreshold {
				for k := 0; k < d; k++ {
					del(i + k)
				}
				i += d
				found = true
			}
		}
		if !found {
			del(i)
			ins(j)
			i++
			j++
		}
	}
	for ; i < i1; i++ {
		del(i)
	}
	for ; j < j1; j++ {
		ins(j)
	}
}

// --- shared helpers ------------------------------------------------------

func (a *Alignment) cellsEqual(x, y string) bool { return a.norm(x) == a.norm(y) }

// SchemaChanged reports whether the columns differ in any way: inserted,
// deleted, renamed or reordered.
func (a *Alignment) SchemaChanged() bool {
	for _, c := range a.Cols {
		if c.L < 0 || c.R < 0 || c.Moved || !a.cellsEqual(a.Local.Header[c.L], a.Remote.Header[c.R]) {
			return true
		}
	}
	return false
}

// RowModified reports whether a row present in both tables has any changed
// cell in a column present in both tables.
func (a *Alignment) RowModified(p Pair) bool {
	if p.L < 0 || p.R < 0 {
		return false
	}
	for _, c := range a.Cols {
		if c.L >= 0 && c.R >= 0 && !a.cellsEqual(a.Local.Rows[p.L][c.L], a.Remote.Rows[p.R][c.R]) {
			return true
		}
	}
	return false
}
