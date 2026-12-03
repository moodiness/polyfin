package rtsp

import "encoding/binary"

// mpegTS is RTP's payload type of MPEG-TS (RFC 3551).
const mpegTS = 33

// tsPacket is the size of an MPEG-TS packet.
const tsPacket = 188

// payload returns the MPEG-TS an RTP packet carries, after its header,
// its contributing sources and its extension, without its padding: false
// for a packet that is not RTP version 2 of payload type 33 or of a
// dynamic type (96 to 127), which a description may give MPEG-TS, or
// whose payload is not whole MPEG-TS packets. A packet of no payload,
// which servers send while they have nothing, carries nothing.
func payload(packet []byte) ([]byte, bool) {
	if len(packet) < 12 || packet[0]>>6 != 2 || packet[1]&0x7f != mpegTS && packet[1]&0x7f < 96 {
		return nil, false
	}
	offset := 12 + 4*int(packet[0]&0x0f)
	if packet[0]&0x10 != 0 {
		if len(packet) < offset+4 {
			return nil, false
		}
		offset += 4 + 4*int(binary.BigEndian.Uint16(packet[offset+2:]))
	}
	end := len(packet)
	if packet[0]&0x20 != 0 {
		padding := int(packet[end-1])
		if padding == 0 {
			return nil, false
		}
		end -= padding
	}
	if offset > end || (end-offset)%tsPacket != 0 {
		return nil, false
	}
	return packet[offset:end], true
}

// punch is the RTP packet sent to the server before PLAY, so that a NAT
// on the way lets its packets in: a header of payload type 33, nothing
// else.
var punch = []byte{0x80, mpegTS, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
