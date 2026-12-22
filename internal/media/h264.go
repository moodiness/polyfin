package media

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
)

// H264References reads the decoder configuration of one H.264 stream.
// Asking for -show_data in the normal probe would also dump every
// attachment (including whole fonts) on every play. Only a client that
// requires a missing count needs this, through the same file cache.
func (p Prober) H264References(ctx context.Context, in Input, index int) int {
	size := strconv.Itoa(probeRequest)
	data, err := p.run(ctx, in, false, "-select_streams", strconv.Itoa(index),
		"-show_entries", "stream=codec_name,extradata", "-show_data",
		"-probesize", "65536", "-analyzeduration", "10000",
		"-initial_request_size", size, "-request_size", size)
	var result struct {
		Streams []struct {
			Codec string `json:"codec_name"`
			Data  string `json:"extradata"`
		} `json:"streams"`
	}
	if err != nil || json.Unmarshal(data, &result) != nil || len(result.Streams) != 1 || result.Streams[0].Codec != "h264" {
		return 0
	}
	return h264References(result.Streams[0].Data)
}

// ffprobe prints sixteen bytes per line, then their ASCII rendering.
// For sources with several sequence parameter sets, the player must
// support the largest count. Leave a missing or malformed set unknown.
func h264References(dump string) int {
	if len(dump) > 256<<10 {
		return 0
	}
	var data []byte
	for line := range strings.Lines(strings.TrimSpace(dump)) {
		address, columns, ok := strings.Cut(line, ": ")
		offset, err := strconv.ParseUint(address, 16, 32)
		if !ok || err != nil || int(offset) != len(data) {
			return 0
		}
		raw, _, _ := strings.Cut(columns, "  ")
		data, err = hex.AppendDecode(data, []byte(strings.ReplaceAll(raw, " ", "")))
		if err != nil {
			return 0
		}
	}
	var sets h264.AnnexB
	if len(data) >= 6 && data[0] == 1 {
		// AVCDecoderConfigurationRecord, as in MP4 and Matroska.
		count := data[5] & 31
		data = data[6:]
		for range count {
			if len(data) < 2 {
				return 0
			}
			n := int(binary.BigEndian.Uint16(data))
			data = data[2:]
			if n == 0 || n > len(data) || h264.NALUType(data[0]&31) != h264.NALUTypeSPS {
				return 0
			}
			sets = append(sets, data[:n])
			data = data[n:]
		}
	} else if err := sets.Unmarshal(data); err != nil {
		return 0
	}
	refs := 0
	for _, nalu := range sets {
		if len(nalu) == 0 || h264.NALUType(nalu[0]&31) != h264.NALUTypeSPS {
			continue
		}
		var sps h264.SPS
		if sps.Unmarshal(nalu) != nil || sps.MaxNumRefFrames > 16 {
			return 0
		}
		refs = max(refs, int(sps.MaxNumRefFrames))
	}
	return refs
}
