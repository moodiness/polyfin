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

// Several providers can carry regional stations under the same name.
// Each candidate ties until programme title counts distinguish them.
func BenchmarkGuideMatchTiedNames(b *testing.B) {
	const n = 1000
	guide := make([]Channel, n)
	for i := range guide {
		guide[i] = Channel{ID: fmt.Sprintf("Region%04d", i), Names: []string{"Local News"}}
	}
	for b.Loop() {
		m := NewMatcher("en")
		for range 8 {
			m.Add("", "", "Local News HD")
		}
		for _, c := range guide {
			m.Declare(0, c)
		}
		if len(m.Ties()[0]) != n {
			b.Fatal("not all stations tied")
		}
		chosen := m.Choose(func(match Match) int {
			if match.ID == guide[n-1].ID {
				return 2
			}
			return 1
		})
		if chosen[0] == nil || chosen[0].ID != guide[n-1].ID {
			b.Fatal("wrong winner")
		}
	}
}
