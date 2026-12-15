package hls

import (
	"runtime"
	"sync"
)

// audioConversionsAtOnce are how many tracks FFmpeg converts at once for
// players, on the server and for one user: four per processor, eight at
// least, a quarter of them for one user, four at least. Each takes little
// processing, but a request starting one costs nothing.
func audioConversionsAtOnce() (server, user int) {
	server = max(8, 4*runtime.NumCPU())
	return server, max(4, server/4)
}

// audioPool counts the conversions of tracks under way, by user.
type audioPool struct {
	mu    sync.Mutex
	total int
	users map[string]int
}

// take takes a place for a conversion of user's, false when the server,
// or the user, converts as many tracks as they may.
func (p *audioPool) take(user string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	server, each := audioConversionsAtOnce()
	if p.total >= server || p.users[user] >= each {
		return false
	}
	if p.users == nil {
		p.users = map[string]int{}
	}
	p.total++
	p.users[user]++
	return true
}

// give gives back a place user took.
func (p *audioPool) give(user string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.total--
	if p.users[user]--; p.users[user] <= 0 {
		delete(p.users, user)
	}
}
