package accounts

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

// ErrInvalidServerNames reports a Settings.ServerNames entry that is no
// host name, nor "*." and one, or more than MaxServerNames entries.
var ErrInvalidServerNames = errors.New("invalid server names")

// MaxServerNames is how many entries Settings.ServerNames holds at most.
const MaxServerNames = 64

// canonicalServerNames checks the other names of the server, and returns
// them in lower case, without a final dot, each once. An entry may start
// with "*.", which stands for every name under the rest, such as *.ts.net,
// or *.home for the names a router gives the local network.
func canonicalServerNames(names []string) ([]string, error) {
	if len(names) > MaxServerNames {
		return nil, ErrInvalidServerNames
	}
	canonical := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
		if !validHostName(strings.TrimPrefix(name, "*.")) {
			return nil, ErrInvalidServerNames
		}
		if !slices.Contains(canonical, name) {
			canonical = append(canonical, name)
		}
	}
	return canonical, nil
}

// workedOutNames is what HostNames worked out for one version of the
// settings.
type workedOutNames struct {
	of    *Settings
	names []string
}

// HostNames returns the names the server answers to besides IP addresses,
// localhost and the local network's, in lower case: the hosts of
// PublicAddress and LocalAddress, ACMEHosts, and ServerNames, where "*."
// stands for every name under the rest. They are worked out once for each
// change of the settings.
func (s *Store) HostNames() []string {
	settings := s.settings.Load()
	if known := s.hostNames.Load(); known != nil && known.of == settings {
		return known.names
	}
	names := make([]string, 0, 2+len(settings.ACMEHosts)+len(settings.ServerNames))
	for _, address := range []string{settings.PublicAddress, settings.LocalAddress} {
		if parsed, err := url.Parse(address); err == nil && parsed.Hostname() != "" {
			names = append(names, strings.TrimSuffix(strings.ToLower(parsed.Hostname()), "."))
		}
	}
	names = append(append(names, settings.ACMEHosts...), settings.ServerNames...)
	s.hostNames.Store(&workedOutNames{of: settings, names: names})
	return names
}
