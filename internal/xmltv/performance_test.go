package xmltv

import (
	"fmt"
	"testing"
)

func BenchmarkGuideMatch(b *testing.B) {
	const n = 5000
	guide := make([]Channel, n)
	for i := range guide {
		guide[i] = Channel{ID: fmt.Sprintf("Station%d.fr", i), Names: []string{fmt.Sprintf("Station %d", i)}}
	}
	for _, mode := range []string{"Identifiers", "Names", "SharedNames"} {
		b.Run(mode, func(b *testing.B) {
			names := make([]string, n)
			for i := range names {
				channel := i
				if mode == "SharedNames" {
					channel = i % 100
				}
				names[i] = fmt.Sprintf("FR | Station %d HD", channel)
			}
			for b.Loop() {
				m := NewMatcher("fr")
				for i, name := range names {
					var id string
					if mode == "Identifiers" {
						id = guide[i].ID
					}
					m.Add("", id, name)
				}
				for _, c := range guide {
					m.Declare(0, c)
				}
				chosen := m.Choose(func(Match) int { return 1 })
				if len(chosen) != n || chosen[n-1] == nil {
					b.Fatal("unmatched channel")
				}
			}
		})
	}
}
