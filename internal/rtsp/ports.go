package rtsp

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
)

// Ports are the UDP ports RTP is received on, First to Last: each stream
// takes a pair, an even port for RTP and the next for RTCP. The zero
// value takes any free pair.
type Ports struct {
	First, Last int
}

// ParsePorts reads a range of ports written first-last, such as
// 40000-40019: from an even port to an odd one, within 1024-65535.
func ParsePorts(text string) (Ports, error) {
	first, last, ok := strings.Cut(strings.TrimSpace(text), "-")
	a, errA := strconv.Atoi(strings.TrimSpace(first))
	b, errB := strconv.Atoi(strings.TrimSpace(last))
	if !ok || errA != nil || errB != nil || a < 1024 || b > 65535 || a%2 != 0 || b%2 != 1 || b < a {
		return Ports{}, fmt.Errorf("%q is not a range of ports from an even one to an odd one, within 1024-65535, such as 40000-40019", text)
	}
	return Ports{First: a, Last: b}, nil
}

func (p Ports) String() string {
	if p == (Ports{}) {
		return ""
	}
	return fmt.Sprintf("%d-%d", p.First, p.Last)
}

// ErrNoPorts reports every pair of Ports taken.
var ErrNoPorts = errors.New("every UDP port of POLYFIN_RTSP_PORTS is taken")

// next spreads the pairs streams start from, so that a stream does not
// take the ports another just left, which the server may still send to.
var next atomic.Uint32

// listenPair listens on a pair of UDP ports of ip: within ports when set,
// any free pair otherwise.
func listenPair(ip netip.Addr, ports Ports) (*net.UDPConn, *net.UDPConn, error) {
	if ports == (Ports{}) {
		for range 64 {
			rtp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 0)))
			if err != nil {
				return nil, nil, err
			}
			port := rtp.LocalAddr().(*net.UDPAddr).Port
			if port%2 == 0 && port < 65535 {
				rtcp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, uint16(port+1))))
				if err == nil {
					return rtp, rtcp, nil
				}
			}
			_ = rtp.Close()
		}
		return nil, nil, errors.New("no free pair of UDP ports")
	}
	pairs := (ports.Last - ports.First + 1) / 2
	start := int(next.Add(1))
	for i := range pairs {
		port := ports.First + 2*((start+i)%pairs)
		rtp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, uint16(port))))
		if err != nil {
			continue
		}
		rtcp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, uint16(port+1))))
		if err != nil {
			_ = rtp.Close()
			continue
		}
		return rtp, rtcp, nil
	}
	return nil, nil, ErrNoPorts
}
