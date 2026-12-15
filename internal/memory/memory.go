// Package memory tells the memory Polyfin may count on, of which the
// budgets of the work it holds in memory take a share unless an
// administrator sets them.
package memory

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
)

// unknown is the memory counted on where none is told: that of a small
// server.
const unknown = 8 << 30

// total is the memory Polyfin may count on, 0 until SetTotal tells it.
var total atomic.Int64

// SetTotal tells the memory Polyfin may count on: the limit of the
// container it runs in when it has one, else the machine's. Polyfin sets
// it as it starts.
func SetTotal(n int64) {
	total.Store(max(n, 0))
}

// Total is the memory Polyfin may count on, as SetTotal told it, else that
// of a small server, 8 GiB.
func Total() int64 {
	if n := total.Load(); n > 0 {
		return n
	}
	return unknown
}

// Share is share of Total, least at least and most at most.
func Share(share float64, least, most int64) int64 {
	return min(max(int64(float64(Total())*share), least), most)
}

// Machine is the memory of the machine Polyfin runs on, as Linux tells it
// in /proc/meminfo, 0 where it does not.
func Machine() int64 {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		// "MemTotal:       16303208 kB"
		fields := strings.Fields(scanner.Text())
		if len(fields) == 3 && fields[0] == "MemTotal:" && fields[2] == "kB" {
			if kib, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				return kib << 10
			}
		}
	}
	return 0
}
