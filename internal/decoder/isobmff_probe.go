package decoder

import (
	"bytes"
	"encoding/binary"
)

// walkISOBMFFTopBoxes walks top-level ISOBMFF boxes by size, skipping 'mdat', 'free', and 'skip'
// payloads so probing never scans megabytes of compressed bitstream bytes.
func walkISOBMFFTopBoxes(data []byte, fn func(boxType string, payload []byte) bool) {
	walkISOBMFFChildBoxes(data, func(boxType string, payload []byte) bool {
		if boxType == "mdat" || boxType == "free" || boxType == "skip" {
			return true
		}
		return fn(boxType, payload)
	})
}

func walkISOBMFFChildBoxes(data []byte, fn func(boxType string, payload []byte) bool) {
	size := uint64(len(data))
	var pos uint64
	for range 1024 {
		if pos+8 > size {
			return
		}
		boxSz := uint64(binary.BigEndian.Uint32(data[pos : pos+4]))
		boxTyp := string(data[pos+4 : pos+8])
		hdrLen := uint64(8)
		if boxSz == 1 {
			if pos+16 > size {
				return
			}
			boxSz = binary.BigEndian.Uint64(data[pos+8 : pos+16])
			hdrLen = 16
		} else if boxSz == 0 {
			boxSz = size - pos
		}
		if boxSz < hdrLen || boxSz > size-pos {
			return
		}
		if !fn(boxTyp, data[pos+hdrLen:pos+boxSz]) {
			return
		}
		pos += boxSz
	}
}

// isHDRISOBMFFContainer reports whether an ISOBMFF container signals PQ/HLG transfer or an HDR gain map.
func isHDRISOBMFFContainer(data []byte) bool {
	hdr := false
	walkISOBMFFTopBoxes(data, func(boxType string, payload []byte) bool {
		if boxType != "meta" && boxType != "moov" {
			return true
		}
		if bytes.Contains(payload, []byte("tmap")) ||
			bytes.Contains(payload, []byte("hdrgainmap")) ||
			bytes.Contains(payload, []byte("urn:iso:std:iso:ts:21496")) {
			hdr = true
			return false
		}
		off := 0
		for off < len(payload) {
			idx := bytes.Index(payload[off:], []byte("nclx"))
			if idx < 0 {
				break
			}
			pos := off + idx + 4
			if pos+4 <= len(payload) {
				tr := binary.BigEndian.Uint16(payload[pos+2 : pos+4])
				if tr == 16 || tr == 18 {
					hdr = true
					return false
				}
			}
			off = pos
		}
		return true
	})
	return hdr
}

// isAnimatedISOBMFFContainer reports whether an ISOBMFF container holds a multi-frame movie/sequence.
func isAnimatedISOBMFFContainer(data []byte) bool {
	anim := false
	walkISOBMFFTopBoxes(data, func(boxType string, payload []byte) bool {
		if boxType == "moov" {
			anim = true
			return false
		}
		if boxType == "ftyp" && bytes.Contains(payload, []byte("avis")) {
			anim = true
			return false
		}
		return true
	})
	return anim
}

// parseHVCCBitDepth parses an ISO/IEC 14496-15 HEVCDecoderConfigurationRecord ('hvcC') payload
// and returns max(lumaBitDepth, chromaBitDepth) in O(1) without decoding HEVC NALUs.
func parseHVCCBitDepth(payload []byte) (int, bool) {
	if len(payload) < 23 || payload[0] != 1 {
		return 0, false
	}
	luma := 8 + int(payload[17]&0x07)
	chroma := 8 + int(payload[18]&0x07)
	depth := max(luma, chroma)
	if depth < 8 || depth > 16 {
		return 0, false
	}
	return depth, true
}

// parseAV1CBitDepth parses an AV1 ISO BMFF Codec Configuration Box ('av1C') payload
// and returns the declared sample bit depth (8, 10, or 12) in O(1) without decoding AV1 OBUs.
func parseAV1CBitDepth(payload []byte) (int, bool) {
	if len(payload) < 4 || (payload[0]&0x80) == 0 || (payload[0]&0x7F) != 1 {
		return 0, false
	}
	profile := (payload[1] >> 5) & 0x07
	highBitDepth := (payload[2] >> 6) & 0x01
	twelveBit := (payload[2] >> 5) & 0x01
	if profile == 2 && highBitDepth == 1 && twelveBit == 1 {
		return 12, true
	}
	if highBitDepth == 1 {
		return 10, true
	}
	return 8, true
}

// parsePIXIBitDepth parses an ISO/IEC 23008-12 PixelInformationProperty ('pixi') FullBox payload
// and returns the maximum bits-per-channel value across declared channels.
func parsePIXIBitDepth(payload []byte) (int, bool) {
	if len(payload) < 6 {
		return 0, false
	}
	numCh := int(payload[4])
	if numCh <= 0 || 5+numCh > len(payload) {
		return 0, false
	}
	maxBits := 0
	for i := 0; i < numCh; i++ {
		if b := int(payload[5+i]); b > maxBits {
			maxBits = b
		}
	}
	if maxBits <= 0 {
		return 0, false
	}
	return maxBits, true
}

type ipcoProp struct {
	typ     string
	payload []byte
}

func parsePITMPrimaryID(payload []byte) (uint32, bool) {
	if len(payload) < 6 {
		return 0, false
	}
	ver := payload[0]
	if ver == 0 {
		return uint32(binary.BigEndian.Uint16(payload[4:6])), true
	}
	if len(payload) < 8 {
		return 0, false
	}
	return binary.BigEndian.Uint32(payload[4:8]), true
}

// parseIPMAPropsForItem returns the 1-based ipco property indices associated with targetItemID.
func parseIPMAPropsForItem(payload []byte, targetItemID uint32) []int {
	if len(payload) < 8 {
		return nil
	}
	ver := payload[0]
	flags := uint32(payload[1])<<16 | uint32(payload[2])<<8 | uint32(payload[3])
	entryCount := int(binary.BigEndian.Uint32(payload[4:8]))
	pos := 8
	largePropIdx := (flags & 1) != 0

	for i := 0; i < entryCount && pos < len(payload); i++ {
		var itemID uint32
		if ver < 1 {
			if pos+2 > len(payload) {
				break
			}
			itemID = uint32(binary.BigEndian.Uint16(payload[pos : pos+2]))
			pos += 2
		} else {
			if pos+4 > len(payload) {
				break
			}
			itemID = binary.BigEndian.Uint32(payload[pos : pos+4])
			pos += 4
		}
		if pos >= len(payload) {
			break
		}
		assocCount := int(payload[pos])
		pos++
		var matched []int
		if itemID == targetItemID {
			matched = make([]int, 0, assocCount)
		}
		for j := 0; j < assocCount; j++ {
			var idx int
			if largePropIdx {
				if pos+2 > len(payload) {
					return matched
				}
				idx = int(binary.BigEndian.Uint16(payload[pos:pos+2]) & 0x7FFF)
				pos += 2
			} else {
				if pos >= len(payload) {
					return matched
				}
				idx = int(payload[pos] & 0x7F)
				pos++
			}
			if itemID == targetItemID && idx > 0 {
				matched = append(matched, idx)
			}
		}
		if itemID == targetItemID {
			return matched
		}
	}
	return nil
}

// probeISOBMFFBitDepth inspects meta -> pitm / iprp -> (ipco, ipma) to extract the primary item's
// bit depth directly from 'hvcC' (HEIC) or 'av1C' (AVIF) (cross-checked with 'pixi') in O(header)
// bytes without invoking full codec container/bitstream parsers such as heic.DecodeConfig.
func probeISOBMFFBitDepth(data []byte, format Format) (int, bool) {
	if len(data) < 24 {
		return 0, false
	}
	wantCodecBox := ""
	switch format {
	case FormatHEIC:
		wantCodecBox = "hvcC"
	case FormatAVIF:
		wantCodecBox = "av1C"
	}

	var (
		hasPrimaryID bool
		primaryID    uint32
		props        []ipcoProp
		ipmaPayloads [][]byte
	)

	walkISOBMFFTopBoxes(data, func(boxType string, payload []byte) bool {
		if boxType != "meta" || len(payload) < 12 {
			return true
		}
		// 'meta' is a FullBox: 4 bytes version+flags followed by child boxes.
		walkISOBMFFChildBoxes(payload[4:], func(chType string, chPayload []byte) bool {
			switch chType {
			case "pitm":
				if id, ok := parsePITMPrimaryID(chPayload); ok {
					primaryID = id
					hasPrimaryID = true
				}
			case "iprp":
				walkISOBMFFChildBoxes(chPayload, func(ipType string, ipPayload []byte) bool {
					switch ipType {
					case "ipco":
						walkISOBMFFChildBoxes(ipPayload, func(pType string, pPayload []byte) bool {
							props = append(props, ipcoProp{typ: pType, payload: pPayload})
							return len(props) < 512
						})
					case "ipma":
						ipmaPayloads = append(ipmaPayloads, ipPayload)
					}
					return true
				})
			}
			return true
		})
		return len(props) == 0
	})

	if len(props) == 0 {
		return 0, false
	}

	evalProp := func(p ipcoProp) (codecBits int, pixiBits int) {
		switch p.typ {
		case "hvcC":
			if wantCodecBox == "" || wantCodecBox == "hvcC" {
				if d, ok := parseHVCCBitDepth(p.payload); ok {
					return d, 0
				}
			}
		case "av1C":
			if wantCodecBox == "" || wantCodecBox == "av1C" {
				if d, ok := parseAV1CBitDepth(p.payload); ok {
					return d, 0
				}
			}
		case "pixi":
			if d, ok := parsePIXIBitDepth(p.payload); ok {
				return 0, d
			}
		}
		return 0, 0
	}

	// Prefer the exact properties associated with the primary item (pitm -> ipma -> ipco)
	// so auxiliary 8-bit alpha / 10-bit gain-map items do not distort the primary item's bit depth.
	if hasPrimaryID && len(ipmaPayloads) > 0 {
		bestCodec := 0
		bestPixi := 0
		for _, ipma := range ipmaPayloads {
			for _, idx1 := range parseIPMAPropsForItem(ipma, primaryID) {
				if idx1 >= 1 && idx1 <= len(props) {
					cb, pb := evalProp(props[idx1-1])
					if cb > bestCodec {
						bestCodec = cb
					}
					if pb > bestPixi {
						bestPixi = pb
					}
				}
			}
		}
		if bestCodec > 0 || bestPixi > 0 {
			return max(bestCodec, bestPixi), true
		}
	}

	// Fallback when pitm/ipma is absent or grid-derived: conservatively return the maximum depth
	// declared across matching codec/pixi properties in ipco so >8-bit streams are never truncated.
	bestCodec := 0
	bestPixi := 0
	for _, p := range props {
		cb, pb := evalProp(p)
		if cb > bestCodec {
			bestCodec = cb
		}
		if pb > bestPixi {
			bestPixi = pb
		}
	}
	if bestCodec > 0 || bestPixi > 0 {
		return max(bestCodec, bestPixi), true
	}
	return 0, false
}

// isISOBMFF8Bit returns true strictly when the lightweight ISOBMFF header probe proves the
// primary HEIC/AVIF item is 8-bit SDR (returning false on 10/12-bit or unidentifiable headers).
func isISOBMFF8Bit(data []byte, format Format) bool {
	depth, ok := probeISOBMFFBitDepth(data, format)
	return ok && depth == 8
}
