package server

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/logs"
)

// localSuffixes end the names of the local network, which its own resolver
// answers, and localhost's: no site on the internet points them anywhere.
var localSuffixes = []string{".local", ".lan", ".home.arpa", ".internal", ".localhost"}

// answered reports whether host, a request's Host, names the server: an IP
// address, localhost, a name of the local network, of one label or under
// localSuffixes, or one of names, where "*." stands for every name under
// the rest. Any other name may be a site's own, pointed at the server's
// address after its page opened, DNS rebinding: its page would count as
// the server's, and read the answers of its users' browsers. A request
// without Host names nothing.
func answered(host string, names []string) bool {
	host = hostOnly(host)
	if host == "" || host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	for _, suffix := range localSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	for _, name := range names {
		if rest, wildcard := strings.CutPrefix(name, "*."); wildcard {
			if strings.HasSuffix(host, "."+rest) {
				return true
			}
		} else if host == name {
			return true
		}
	}
	return false
}

// hostOnly returns the name or address a Host names, without its port nor
// the brackets of an IPv6 address, in lower case and without a final dot.
func hostOnly(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// refusedHostPage tells whoever opened the server at a name it does not
// answer to which name it was, and where an administrator adds it; %s is
// the name.
var refusedHostPage = i18n.Text{
	"This Polyfin server does not answer to the name %s, which may be another site's. If it is the server's, an administrator adds it to Other server names, under Settings › Security, opening Polyfin at an address it answers to, such as its IP address.\n",
	"Ce serveur Polyfin ne répond pas au nom %s, qui peut être celui d’un autre site. S’il est le sien, un administrateur l’ajoute aux Autres noms du serveur, dans Paramètres › Sécurité, en ouvrant Polyfin à une adresse à laquelle il répond, comme son adresse IP.\n",
	"Dieser Polyfin-Server antwortet nicht auf den Namen %s, der der einer anderen Website sein kann. Ist es seiner, fügt ein Administrator ihn unter Einstellungen › Sicherheit zu „Weitere Servernamen“ hinzu und öffnet Polyfin dafür unter einer Adresse, auf die er antwortet, etwa seiner IP-Adresse.\n",
	"Este servidor Polyfin no responde al nombre %s, que puede ser el de otro sitio. Si es el suyo, un administrador lo añade a Otros nombres del servidor, en Ajustes › Seguridad, abriendo Polyfin en una dirección a la que responde, como su dirección IP.\n",
	"Questo server Polyfin non risponde al nome %s, che può essere quello di un altro sito. Se è il suo, un amministratore lo aggiunge agli Altri nomi del server, in Impostazioni › Sicurezza, aprendo Polyfin a un indirizzo a cui risponde, come il suo indirizzo IP.\n",
	"Este servidor Polyfin não responde ao nome %s, que pode ser de outro site. Se for o dele, um administrador o adiciona a Outros nomes do servidor, em Configurações › Segurança, abrindo o Polyfin em um endereço ao qual ele responde, como seu endereço IP.\n",
}

// maxShownHost is how much of a refused name the page and the log show.
const maxShownHost = 253

// answeredHosts refuses a request whose Host is a name the server does not
// answer to (see answered) with 403 and a page that names it, in the
// server's language. Each name refused is logged, at most once an hour.
func answeredHosts(next http.Handler, names func() []string, language func() string, logger *slog.Logger) http.Handler {
	logged := refusedHosts{at: map[string]time.Time{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answered(r.Host, names()) {
			next.ServeHTTP(w, r)
			return
		}
		host := hostOnly(r.Host)
		if len(host) > maxShownHost {
			host = host[:maxShownHost]
		}
		if logged.first(host, time.Now()) {
			logger.Warn("Refused requests for a host name the server does not answer to: if it is the server's, add it to Other server names under Settings › Security",
				"host", host, "client", forwarded.Client(r), "path", logs.Route(r))
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(strings.Replace(refusedHostPage.In(language()), "%s", host, 1)))
	})
}

// refusedHosts remembers when each refused name was last logged, 256 of
// them at most: past them, it starts again.
type refusedHosts struct {
	mu sync.Mutex
	at map[string]time.Time
}

// first reports whether host was not logged within the last hour, and
// counts it as logged now.
func (h *refusedHosts) first(host string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if at, ok := h.at[host]; ok && now.Sub(at) < time.Hour {
		return false
	}
	if len(h.at) >= 256 {
		clear(h.at)
	}
	h.at[host] = now
	return true
}
