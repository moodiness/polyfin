package library

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Match order must preserve the order of the sources, including when
// the same record would be interleaved with a title from another addon.
func TestSearchRanksKeepTheOrderWithinEachMatch(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 1, 2, 19, 1000} {
		for _, stride := range []int{0, 1, 3} {
			items := make([]int, size)
			rank := func(i int) match { return match((i*stride + 3) % int(matchNone+1)) }
			for i := range items {
				items[i] = i
			}
			want := slices.Clone(items)
			slices.SortStableFunc(want, func(a, b int) int { return int(rank(a) - rank(b)) })
			calls := 0
			got := ranked(items, func(i int) match { calls++; return rank(i) })
			if len(got) != size || calls != size || !slices.Equal(items, want) {
				t.Fatalf("unstable order or repeated ranking at size %d, stride %d", size, stride)
			}
			for i, v := range items {
				if got[i] != rank(v) {
					t.Fatalf("wrong rank for %d at %d", v, i)
				}
			}
		}
	}
}

func BenchmarkSearchRanking(b *testing.B) {
	names := []string{"Harbor lights", "A haven by the harbor", "Habrour lights", "The northern harbour", "Harbor light", "On the heights", "The light of the harbour", "Harbour nights", "Port et lumière", "灯りの港", "Harbor", "Harbor lights revisited"}
	for _, size := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			order := make([]int, size)
			b.ReportAllocs()
			for b.Loop() {
				term := newSearchTerm("harbor lights")
				for i := range order {
					order[i] = i
				}
				ranked(order, func(i int) match { return term.match(names[i%len(names)]) })
			}
		})
	}
}

func BenchmarkMisspeltWord(b *testing.B) {
	for _, n := range []int{8, 24, 256} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := strings.Repeat("a", n)
			other := a[:n-2] + "ab"
			b.ReportAllocs()
			for b.Loop() {
				near(a, other)
			}
		})
	}
}

// Compare both edit budgets with a full distance table. The two sides
// of the band admit insertions and deletions as well as transpositions.
func TestSearchTyposMatchFullDistance(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"caféx", "летящий", "αβγδεζηθι", "lighthouse"} {
		a := []rune(word)
		budget := 1
		if len(a) >= 2*minNearWord-1 {
			budget = 2
		}
		for _, miss := range misspellings(word, 2) {
			b := []rune(miss)
			want := b[0] == a[0] && fullDistance(a, b) <= budget
			if got := near(word, miss); got != want {
				t.Fatalf("near(%q, %q) = %t, want %t", word, miss, got, want)
			}
		}
	}
}

func fullDistance(a, b []rune) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i, x := range a {
		for j, y := range b {
			cost := 1
			if x == y {
				cost = 0
			}
			d[i+1][j+1] = min(d[i][j+1]+1, d[i+1][j]+1, d[i][j]+cost)
			if i > 0 && j > 0 && a[i-1] == y && b[j-1] == x {
				d[i+1][j+1] = min(d[i+1][j+1], d[i-1][j-1]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}
