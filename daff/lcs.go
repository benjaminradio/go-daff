package daff

import "sort"

// lis returns indices into seq of a longest strictly increasing subsequence.
func lis(seq []int) []int {
	var tails []int // tails[k] = index of the smallest tail of an increasing run of length k+1
	prev := make([]int, len(seq))
	for i, v := range seq {
		k := sort.Search(len(tails), func(k int) bool { return seq[tails[k]] >= v })
		if k > 0 {
			prev[i] = tails[k-1]
		} else {
			prev[i] = -1
		}
		if k == len(tails) {
			tails = append(tails, i)
		} else {
			tails[k] = i
		}
	}
	if len(tails) == 0 {
		return nil
	}
	out := make([]int, len(tails))
	for i, k := len(tails)-1, tails[len(tails)-1]; i >= 0; i, k = i-1, prev[k] {
		out[i] = k
	}
	return out
}

const lcsDPLimit = 10_000_000

// lcs returns index pairs (into a and b) of a longest common subsequence.
// Common prefixes and suffixes are trimmed first. Large middles use a
// patience-style anchoring on elements unique to both sides, and whatever is
// left between anchors is recursed into; unanchored regions stay unmatched.
func lcs(a, b []int) [][2]int {
	var head, tail [][2]int
	lo := 0
	for lo < len(a) && lo < len(b) && a[lo] == b[lo] {
		head = append(head, [2]int{lo, lo})
		lo++
	}
	ha, hb := len(a), len(b)
	for ha > lo && hb > lo && a[ha-1] == b[hb-1] {
		ha--
		hb--
		tail = append(tail, [2]int{ha, hb})
	}
	res := head
	for _, p := range lcsMiddle(a[lo:ha], b[lo:hb]) {
		res = append(res, [2]int{p[0] + lo, p[1] + lo})
	}
	for k := len(tail) - 1; k >= 0; k-- {
		res = append(res, tail[k])
	}
	return res
}

func lcsMiddle(a, b []int) [][2]int {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return nil
	}
	if n*m <= lcsDPLimit {
		w := m + 1
		dp := make([]int32, (n+1)*w)
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if a[i] == b[j] {
					dp[i*w+j] = dp[(i+1)*w+j+1] + 1
				} else if dp[(i+1)*w+j] >= dp[i*w+j+1] {
					dp[i*w+j] = dp[(i+1)*w+j]
				} else {
					dp[i*w+j] = dp[i*w+j+1]
				}
			}
		}
		var res [][2]int
		for i, j := 0, 0; i < n && j < m; {
			switch {
			case a[i] == b[j]:
				res = append(res, [2]int{i, j})
				i++
				j++
			case dp[(i+1)*w+j] >= dp[i*w+j+1]:
				i++
			default:
				j++
			}
		}
		return res
	}
	// Patience anchoring.
	countA, countB := map[int]int{}, map[int]int{}
	posB := map[int]int{}
	for _, v := range a {
		countA[v]++
	}
	for j, v := range b {
		countB[v]++
		posB[v] = j
	}
	var anchorA, seq []int
	for i, v := range a {
		if countA[v] == 1 && countB[v] == 1 {
			anchorA = append(anchorA, i)
			seq = append(seq, posB[v])
		}
	}
	keep := lis(seq)
	if len(keep) == 0 {
		return nil
	}
	var res [][2]int
	pi, pj := 0, 0
	for _, k := range keep {
		ai, bj := anchorA[k], seq[k]
		for _, p := range lcs(a[pi:ai], b[pj:bj]) {
			res = append(res, [2]int{p[0] + pi, p[1] + pj})
		}
		res = append(res, [2]int{ai, bj})
		pi, pj = ai+1, bj+1
	}
	for _, p := range lcs(a[pi:], b[pj:]) {
		res = append(res, [2]int{p[0] + pi, p[1] + pj})
	}
	return res
}
