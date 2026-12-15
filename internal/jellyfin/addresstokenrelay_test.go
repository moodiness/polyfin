package jellyfin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A media request whose address holds a token, as ApiKey or api_key in
// any letter case, is relayed rather than sent to the source, whether or
// not a grant or a play session in the same address is what it plays
// for: a player following the redirect may send the whole address on to
// the source's host in the Referer, as Go's HTTP client does. An address
// with no token, or an empty one, and no token in a header, may be sent
// to the source.
func TestATokenInTheAddressIsRelayed(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	for target, relays := range map[string]bool{
		"/Videos/x/stream?static=true&ApiKey=made-up-token":                           true,
		"/Videos/x/stream?static=true&api_key=made-up-token":                          true,
		"/Videos/x/stream?static=true&APIKEY=made-up-token":                           true,
		"/Videos/x/stream?static=true&Api_Key=made-up-token":                          true,
		"/Videos/x/stream?static=true&" + grantParameter + "=g&api_key=made-up-token": true,
		"/Videos/x/stream?static=true&playSessionId=s&ApiKey=made-up-token":           true,
		"/Videos/x/stream?static=true&api_key=&ApiKey=made-up-token":                  true,
		"/Audio/x/stream?api%5Fkey=made-up-token":                                     true,
		"/Items/x/Download?ApiKey=made-up-token":                                      true,
		"/Videos/x/stream?static=true":                                                false,
		"/Videos/x/stream?static=true&api_key=":                                       false,
		"/Videos/x/stream?static=true&" + grantParameter + "=g":                       false,
		"/Videos/x/stream?static=true&playSessionId=s":                                false,
	} {
		r := httptest.NewRequest(http.MethodGet, "http://192.0.2.1:8096"+target, nil)
		if got := h.headerTokenRelay(r); got != relays {
			t.Errorf("%s: relayed %v, want %v", target, got, relays)
		}
	}
}
