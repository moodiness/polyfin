package accounts

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// The other names of the server are host names, or "*." and one, kept in
// lower case and once each; the names the server answers to add the hosts
// of the public and local addresses.
func TestTheServerAnswersToTheNamesOfItsSettings(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	settings := store.Settings()
	settings.PublicAddress = "https://Media.Example.org/polyfin"
	settings.LocalAddress = "http://nas.fritz.box:8096"
	settings.ServerNames = []string{" Other.Example.org. ", "*.TS.net", "other.example.org", "*.home"}
	saved, err := store.UpdateSettings(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"other.example.org", "*.ts.net", "*.home"}; !slices.Equal(saved.ServerNames, want) {
		t.Errorf("saved %q, want %q", saved.ServerNames, want)
	}
	if got, want := store.HostNames(), []string{"media.example.org", "nas.fritz.box", "other.example.org", "*.ts.net", "*.home"}; !slices.Equal(got,
		want) {
		t.Errorf("the server answers to %q, want %q", got, want)
	}
	many := make([]string, MaxServerNames+1)
	for i := range many {
		many[i] = fmt.Sprintf("name%d.example.org", i)
	}
	for _, names := range [][]string{{"*"}, {"*."}, {"http://media.example.org"}, {"media example"}, {"*.*.example.org"}, {"media.example.org:8096"},
		{"192.168.1.300"}, many} {
		settings.ServerNames = names
		if _, err := store.UpdateSettings(t.Context(), settings); !errors.Is(err, ErrInvalidServerNames) {
			t.Errorf("%q: %v", names, err)
		}
	}
}
