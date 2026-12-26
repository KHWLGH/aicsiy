package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/jpeg"
	"math"
	"strconv"
	"strings"

	"aicsiy/internal/radiance"

	"github.com/gen2brain/h265/heic"
)

const (
	iso21496APP2Prefix = "urn:iso:std:iso:ts:21496:-1\x00"
	appleGainMapURN    = "urn:com:apple:photo:2020:aux:hdrgainmap"
	isoGainMapURN      = "urn:iso:std:iso:ts:21496:-1"
)

// parseISO21496Metadata parses an ISO/IEC 21496-1 binary gain map metadata payload
// (used in JPEG APP2 "urn:iso:std:iso:ts:21496:-1\0" and ISOBMFF gain-map metadata).
func parseISO21496Metadata(payload []byte) (*GainMapSpec, bool) {
	// Minimum header: 2 (min_ver) + 2 (writer_ver) + 1 (flags) + 16 (headrooms) + 40 (1ch params) = 61 bytes.
	if len(payload) < 5 {
		return nil, false
	}
	minVer := binary.BigEndian.Uint16(payload[0:2])
	if minVer != 0 {
		return nil, false
	}
	// Version 0 minimal payload with only 4-byte version header (e.g. primary JPEG marker stub) has no parameters.
	if len(payload) < 61 {
		return nil, false
	}
	flags := payload[4]
	isMulti := (flags & 0x80) != 0
	useBaseCS := (flags & 0x40) != 0
	chCount := 1
	if isMulti {
		chCount = 3
	}
	need := 5 + 16 + chCount*40
	if len(payload) < need {
		return nil, false
	}
	pos := 5
	readURat := func() (float64, bool) {
		n := binary.BigEndian.Uint32(payload[pos : pos+4])
		d := binary.BigEndian.Uint32(payload[pos+4 : pos+8])
		pos += 8
		if d == 0 {
			return 0, false
		}
		v := float64(n) / float64(d)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	}
	readSRat := func() (float64, bool) {
		n := int32(binary.BigEndian.Uint32(payload[pos : pos+4]))
		d := binary.BigEndian.Uint32(payload[pos+4 : pos+8])
		pos += 8
		if d == 0 {
			return 0, false
		}
		v := float64(n) / float64(d)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	}

	baseHead, ok1 := readURat()
	altHead, ok2 := readURat()
	if !ok1 || !ok2 || math.Abs(altHead-baseHead) < 1e-4 {
		return nil, false
	}
	spec := &GainMapSpec{
		BaseHeadroom: float32(baseHead),
		AltHeadroom:  float32(altHead),
		BaseIsHDR:    baseHead > altHead,
	}
	if useBaseCS {
		spec.MathPrimaries = 0 // filled by caller from base primaries
	}
	for c := 0; c < chCount; c++ {
		mn, okA := readSRat()
		mx, okB := readSRat()
		gm, okC := readURat()
		bo, okD := readSRat()
		ao, okE := readSRat()
		if !okA || !okB || !okC || !okD || !okE || gm <= 0 {
			return nil, false
		}
		spec.Min[c] = float32(mn)
		spec.Max[c] = float32(mx)
		spec.GammaInv[c] = float32(1.0 / gm)
		spec.BaseOffset[c] = float32(bo)
		spec.AltOffset[c] = float32(ao)
	}
	if chCount == 1 {
		for c := 1; c < 3; c++ {
			spec.Min[c] = spec.Min[0]
			spec.Max[c] = spec.Max[0]
			spec.GammaInv[c] = spec.GammaInv[0]
			spec.BaseOffset[c] = spec.BaseOffset[0]
			spec.AltOffset[c] = spec.AltOffset[0]
		}
	}
	return spec, true
}

// parseXMPGainMapMetadata parses Google UltraHDR v1 XMP (hdrgm:*) or Apple HDRGainMap XMP metadata.
func parseXMPGainMapMetadata(xmp []byte) (*GainMapSpec, bool) {
	if len(xmp) == 0 {
		return nil, false
	}
	s := string(xmp)
	hasHDRGM := strings.Contains(s, "hdrgm:") || strings.Contains(s, "http://ns.adobe.com/hdr-gain-map/1.0/")
	if hasHDRGM {
		getVals := func(name string) ([]float64, bool) {
			return extractXMPFloatValues(s, "hdrgm:"+name)
		}
		maxVals, hasMax := getVals("GainMapMax")
		capMaxVals, hasCapMax := getVals("HDRCapacityMax")
		if !hasMax && !hasCapMax {
			return nil, false
		}
		minVals, _ := getVals("GainMapMin")
		gammaVals, _ := getVals("Gamma")
		offSDRVals, _ := getVals("OffsetSDR")
		offHDRVals, _ := getVals("OffsetHDR")
		capMinVals, _ := getVals("HDRCapacityMin")

		baseIsHDR := false
		if v, ok := extractXMPStringValue(s, "hdrgm:BaseRenditionIsHDR"); ok {
			baseIsHDR = strings.EqualFold(strings.TrimSpace(v), "true")
		}

		capMin := 0.0
		if len(capMinVals) > 0 {
			capMin = capMinVals[0]
		}
		capMax := 0.0
		if len(capMaxVals) > 0 {
			capMax = capMaxVals[0]
		} else if len(maxVals) > 0 {
			capMax = maxVals[0]
		}
		if capMax <= capMin+1e-4 {
			return nil, false
		}
		spec := &GainMapSpec{
			BaseIsHDR: baseIsHDR,
		}
		if baseIsHDR {
			spec.BaseHeadroom = float32(capMax)
			spec.AltHeadroom = float32(capMin)
		} else {
			spec.BaseHeadroom = float32(capMin)
			spec.AltHeadroom = float32(capMax)
		}
		pick3 := func(vals []float64, def float64) [3]float64 {
			if len(vals) == 0 {
				return [3]float64{def, def, def}
			}
			if len(vals) >= 3 {
				return [3]float64{vals[0], vals[1], vals[2]}
			}
			return [3]float64{vals[0], vals[0], vals[0]}
		}
		mn := pick3(minVals, 0.0)
		mx := pick3(maxVals, capMax)
		gm := pick3(gammaVals, 1.0)
		oSDR := pick3(offSDRVals, 1.0/64.0)
		oHDR := pick3(offHDRVals, 1.0/64.0)
		for c := 0; c < 3; c++ {
			if gm[c] <= 0 || math.IsNaN(gm[c]) || math.IsInf(gm[c], 0) {
				gm[c] = 1.0
			}
			spec.Min[c] = float32(mn[c])
			spec.Max[c] = float32(mx[c])
			spec.GammaInv[c] = float32(1.0 / gm[c])
			if baseIsHDR {
				spec.BaseOffset[c] = float32(oHDR[c])
				spec.AltOffset[c] = float32(oSDR[c])
			} else {
				spec.BaseOffset[c] = float32(oSDR[c])
				spec.AltOffset[c] = float32(oHDR[c])
			}
		}
		return spec, true
	}

	// Apple HDRGainMap XMP (HDRGainMap:HDRGainMapHeadroom, linear gain ratio >= 1.0)
	if strings.Contains(s, "HDRGainMapHeadroom") {
		if vals, ok := extractXMPFloatValues(s, "HDRGainMap:HDRGainMapHeadroom"); ok && len(vals) > 0 && vals[0] > 1.01 {
			return appleHeadroomGainMapSpec(math.Log2(vals[0])), true
		}
		if vals, ok := extractXMPFloatValues(s, "HDRGainMapHeadroom"); ok && len(vals) > 0 && vals[0] > 1.01 {
			return appleHeadroomGainMapSpec(math.Log2(vals[0])), true
		}
	}
	return nil, false
}

func appleHeadroomGainMapSpec(headStops float64) *GainMapSpec {
	if math.IsNaN(headStops) || math.IsInf(headStops, 0) || headStops <= 0.05 {
		headStops = 2.0
	}
	if headStops > 6.0 {
		headStops = 6.0
	}
	h := float32(headStops)
	return &GainMapSpec{
		Min:          [3]float32{0, 0, 0},
		Max:          [3]float32{h, h, h},
		GammaInv:     [3]float32{1, 1, 1},
		BaseOffset:   [3]float32{1.0 / 64.0, 1.0 / 64.0, 1.0 / 64.0},
		AltOffset:    [3]float32{1.0 / 64.0, 1.0 / 64.0, 1.0 / 64.0},
		BaseHeadroom: 0,
		AltHeadroom:  h,
		BaseIsHDR:    false,
	}
}

func extractXMPStringValue(xmp, key string) (string, bool) {
	// Attribute syntax: key="value" or key='value'
	for _, q := range []byte{'"', '\''} {
		pat := key + "=" + string(q)
		if idx := strings.Index(xmp, pat); idx >= 0 {
			rest := xmp[idx+len(pat):]
			if end := strings.IndexByte(rest, q); end >= 0 {
				return rest[:end], true
			}
		}
	}
	// Element syntax: <key>value</key>
	openTag := "<" + key + ">"
	if idx := strings.Index(xmp, openTag); idx >= 0 {
		rest := xmp[idx+len(openTag):]
		if end := strings.Index(rest, "</"+key+">"); end >= 0 {
			return strings.TrimSpace(rest[:end]), true
		}
	}
	return "", false
}

func extractXMPFloatValues(xmp, key string) ([]float64, bool) {
	if val, ok := extractXMPStringValue(xmp, key); ok {
		if strings.Contains(val, "<rdf:li") {
			return parseRDFListFloats(val)
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return []float64{f}, true
		}
	}
	// Element with attributes or whitespace: <key ...>...</key>
	openPrefix := "<" + key
	if idx := strings.Index(xmp, openPrefix); idx >= 0 {
		rest := xmp[idx+len(openPrefix):]
		if len(rest) > 0 && (rest[0] == '>' || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '\r') {
			if gt := strings.IndexByte(rest, '>'); gt >= 0 {
				inner := rest[gt+1:]
				if end := strings.Index(inner, "</"+key+">"); end >= 0 {
					body := inner[:end]
					if strings.Contains(body, "<rdf:li") {
						return parseRDFListFloats(body)
					}
					if f, err := strconv.ParseFloat(strings.TrimSpace(body), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
						return []float64{f}, true
					}
				}
			}
		}
	}
	return nil, false
}

func parseRDFListFloats(body string) ([]float64, bool) {
	var vals []float64
	rest := body
	for {
		idx := strings.Index(rest, "<rdf:li")
		if idx < 0 {
			break
		}
		rest = rest[idx+7:]
		gt := strings.IndexByte(rest, '>')
		if gt < 0 {
			break
		}
		rest = rest[gt+1:]
		end := strings.Index(rest, "</rdf:li>")
		if end < 0 {
			break
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(rest[:end]), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			vals = append(vals, f)
		}
		rest = rest[end+9:]
	}
	return vals, len(vals) > 0
}

// isUltraHDRJPEGCandidate performs a fast zero-allocation check before scanning JPEG segments.
func isUltraHDRJPEGCandidate(data []byte) bool {
	if len(data) < 64 || data[0] != 0xFF || data[1] != 0xD8 {
		return false
	}
	head := data[:min(len(data), 128<<10)]
	return bytes.Contains(head, []byte("MPF\x00")) ||
		bytes.Contains(head, []byte("hdrgm:")) ||
		bytes.Contains(head, []byte(iso21496APP2Prefix)) ||
		bytes.Contains(head, []byte("GainMap"))
}

// parseMPFSecondaryJPEG parses a CIPA DC-007 APP2 MPF\0 header (beginning at the TIFF byte order mark
// right after "MPF\0") and returns the byte slice of the first secondary JPEG (typically the Gain Map).
func parseMPFSecondaryJPEG(fullData []byte, tiffBase int) []byte {
	if tiffBase < 0 || tiffBase+8 > len(fullData) {
		return nil
	}
	b := fullData[tiffBase:]
	var bo binary.ByteOrder
	switch {
	case b[0] == 'I' && b[1] == 'I' && b[2] == 0x2A && b[3] == 0x00:
		bo = binary.LittleEndian
	case b[0] == 'M' && b[1] == 'M' && b[2] == 0x00 && b[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil
	}
	ifdOff := int(bo.Uint32(b[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(b) {
		return nil
	}
	count := int(bo.Uint16(b[ifdOff : ifdOff+2]))
	if count <= 0 || count > 64 || ifdOff+2+count*12 > len(b) {
		return nil
	}
	var mpEntryOff, mpEntryBytes int
	for i := 0; i < count; i++ {
		e := b[ifdOff+2+i*12 : ifdOff+2+(i+1)*12]
		tag := bo.Uint16(e[0:2])
		if tag == 0xB002 { // MPEntry
			mpEntryBytes = int(bo.Uint32(e[4:8]))
			mpEntryOff = int(bo.Uint32(e[8:12]))
			break
		}
	}
	if mpEntryOff < 8 || mpEntryBytes < 32 || mpEntryOff+mpEntryBytes > len(b) {
		return nil
	}
	nEntries := min(mpEntryBytes/16, 16)
	// Entry 0 is the primary JPEG; scan subsequent entries for the Gain Map secondary JPEG.
	for i := 1; i < nEntries; i++ {
		ent := b[mpEntryOff+i*16 : mpEntryOff+(i+1)*16]
		imgSize := int(bo.Uint32(ent[4:8]))
		imgOff := int(bo.Uint32(ent[8:12]))
		if imgSize < 32 || imgOff <= 0 {
			continue
		}
		absOff := tiffBase + imgOff
		if absOff >= 0 && absOff+imgSize <= len(fullData) &&
			fullData[absOff] == 0xFF && fullData[absOff+1] == 0xD8 {
			return fullData[absOff : absOff+imgSize]
		}
	}
	return nil
}

// scanJPEGSegments walks JPEG APP1/APP2 segments until SOS (0xFFDA) or EOI (0xFFD9).
func scanJPEGMetadata(jpegBytes []byte) (xmp []byte, isoPayload []byte, mpfTIFFBase int, eoiEnd int) {
	mpfTIFFBase = -1
	eoiEnd = -1
	if len(jpegBytes) < 4 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return
	}
	pos := 2
	for pos+4 <= len(jpegBytes) {
		for pos < len(jpegBytes) && jpegBytes[pos] != 0xFF {
			pos++
		}
		for pos < len(jpegBytes) && jpegBytes[pos] == 0xFF {
			pos++
		}
		if pos >= len(jpegBytes) {
			break
		}
		marker := jpegBytes[pos]
		pos++
		if marker == 0xD9 { // EOI
			eoiEnd = pos
			return
		}
		if marker == 0xDA { // SOS - stop header scan
			return
		}
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD8) || marker == 0x01 {
			continue
		}
		if pos+2 > len(jpegBytes) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(jpegBytes[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(jpegBytes) {
			break
		}
		segData := jpegBytes[pos+2 : pos+segLen]
		switch marker {
		case 0xE1: // APP1 XMP
			const xmpPrefix = "http://ns.adobe.com/xap/1.0/\x00"
			if len(segData) > len(xmpPrefix) && bytes.HasPrefix(segData, []byte(xmpPrefix)) {
				xmp = segData[len(xmpPrefix):]
			}
		case 0xE2: // APP2 MPF or ISO 21496-1
			if mpfTIFFBase < 0 && len(segData) > 12 && bytes.HasPrefix(segData, []byte("MPF\x00")) {
				mpfTIFFBase = pos + 2 + 4
			} else if len(segData) > len(iso21496APP2Prefix) && bytes.HasPrefix(segData, []byte(iso21496APP2Prefix)) {
				cand := segData[len(iso21496APP2Prefix):]
				if len(cand) > len(isoPayload) {
					isoPayload = cand
				}
			}
		}
		pos += segLen
	}
	return
}

// extractUltraHDRJPEG detects and decodes an UltraHDR JPEG (Google UltraHDR v1 XMP hdrgm:
// and/or ISO/IEC 21496-1 APP2 binary + MPF\0 secondary gain map JPEG).
func extractUltraHDRJPEG(data []byte, primaryOrient int, basePrimaries uint16) (*GainMapSpec, bool) {
	if !isUltraHDRJPEGCandidate(data) {
		return nil, false
	}
	primXMP, primISO, mpfTIFFBase, _ := scanJPEGMetadata(data)

	// Locate secondary gain-map JPEG via MPF\0 first, then GContainer tail length fallback.
	var gainJPEG []byte
	if mpfTIFFBase >= 0 {
		gainJPEG = parseMPFSecondaryJPEG(data, mpfTIFFBase)
	}
	if len(gainJPEG) == 0 && len(primXMP) > 0 {
		if gmLen := parseGContainerGainMapLength(string(primXMP)); gmLen >= 32 && gmLen < len(data) {
			cand := data[len(data)-gmLen:]
			if len(cand) >= 4 && cand[0] == 0xFF && cand[1] == 0xD8 {
				gainJPEG = cand
			}
		}
	}
	if len(gainJPEG) == 0 {
		return nil, false
	}

	secXMP, secISO, _, _ := scanJPEGMetadata(gainJPEG)
	var spec *GainMapSpec
	var ok bool
	if len(secISO) >= 61 {
		spec, ok = parseISO21496Metadata(secISO)
	}
	if !ok && len(secXMP) > 0 {
		spec, ok = parseXMPGainMapMetadata(secXMP)
	}
	if !ok && len(primISO) >= 61 {
		spec, ok = parseISO21496Metadata(primISO)
	}
	if !ok && len(primXMP) > 0 {
		spec, ok = parseXMPGainMapMetadata(primXMP)
	}
	if !ok || spec == nil {
		return nil, false
	}

	if err := checkImageConfigBounds(gainJPEG); err != nil {
		return nil, false
	}
	gmImg, err := jpeg.Decode(bytes.NewReader(gainJPEG))
	if err != nil || gmImg == nil {
		return nil, false
	}
	secOrient := readEXIFOrientation(gainJPEG)
	if secOrient > 1 {
		gmImg = orientImage(gmImg, secOrient)
	} else if primaryOrient > 1 {
		gmImg = orientImage(gmImg, primaryOrient)
	}

	if basePrimaries == 0 {
		basePrimaries = 1
	}
	spec.Image = gmImg
	spec.BasePrimaries = basePrimaries
	if spec.MathPrimaries == 0 {
		spec.MathPrimaries = basePrimaries
	}
	return spec, true
}

func parseGContainerGainMapLength(xmp string) int {
	// Look for GainMap semantic item with Item:Length="NNN" nearby in GContainer directory.
	idx := strings.Index(xmp, `Semantic="GainMap"`)
	if idx < 0 {
		idx = strings.Index(xmp, `>GainMap<`)
	}
	if idx < 0 {
		return 0
	}
	lo := max(0, idx-256)
	hi := min(len(xmp), idx+512)
	window := xmp[lo:hi]
	if v, ok := extractXMPStringValue(window, "Item:Length"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// isAppleHDRHEICCandidate quickly checks whether HEIC bytes mention Apple's HDR gain map auxiliary URN.
func isAppleHDRHEICCandidate(data []byte) bool {
	if len(data) < 64 {
		return false
	}
	limit := min(len(data), 512<<10)
	head := data[:limit]
	return bytes.Contains(head, []byte(appleGainMapURN)) ||
		bytes.Contains(head, []byte("hdrgainmap")) ||
		bytes.Contains(head, []byte(isoGainMapURN))
}

// extractAppleHDRHEIC parses an Apple HDR HEIC container's ISOBMFF meta box to locate the
// auxiliary item tagged with auxC = "urn:com:apple:photo:2020:aux:hdrgainmap" (or ISO 21496-1),
// decodes the gain map via h265/heic by repointing pitm on a copy, and extracts headroom metadata.
func extractAppleHDRHEIC(ctx context.Context, data []byte, basePrimaries uint16) (*GainMapSpec, bool) {
	if ctx.Err() != nil || !isAppleHDRHEICCandidate(data) {
		return nil, false
	}
	info, ok := parseHEICGainMapMeta(data)
	if !ok || info.gainItemID == 0 || info.pitmValOffset <= 0 {
		return nil, false
	}

	// Patch only the 2-byte or 4-byte primary item ID in pitm on a cloned container buffer so
	// heic.Decode natively decodes the auxiliary item (supporting both single hvc1 and tiled grid + irot/imir).
	patched := bytes.Clone(data)
	if info.pitmIs32 {
		if info.pitmValOffset+4 > len(patched) {
			return nil, false
		}
		binary.BigEndian.PutUint32(patched[info.pitmValOffset:info.pitmValOffset+4], info.gainItemID)
	} else {
		if info.pitmValOffset+2 > len(patched) || info.gainItemID > 0xFFFF {
			return nil, false
		}
		binary.BigEndian.PutUint16(patched[info.pitmValOffset:info.pitmValOffset+2], uint16(info.gainItemID))
	}

	gmImg, err := heic.Decode(bytes.NewReader(patched), heic.Options{
		AutoRotate:     true,
		FrameSizeLimit: maxDecodePixels,
	})
	if err != nil || gmImg == nil || ctx.Err() != nil {
		return nil, false
	}

	// Extract gain map metadata: ISO 21496-1 payload (if present) -> XMP HDRGainMapHeadroom -> default Apple headroom.
	var spec *GainMapSpec
	if len(info.isoPayload) >= 61 {
		spec, _ = parseISO21496Metadata(info.isoPayload)
	}
	if spec == nil && len(info.xmpPayload) > 0 {
		spec, _ = parseXMPGainMapMetadata(info.xmpPayload)
	}
	if spec == nil {
		// Scan raw container header/trailer for inline XMP HDRGainMapHeadroom if stored outside primary XMP item.
		if idx := bytes.Index(data, []byte("HDRGainMapHeadroom")); idx >= 0 {
			lo := max(0, idx-256)
			hi := min(len(data), idx+512)
			spec, _ = parseXMPGainMapMetadata(data[lo:hi])
		}
	}
	if spec == nil {
		spec = appleHeadroomGainMapSpec(2.0)
	}
	if basePrimaries == 0 {
		basePrimaries = 12 // Apple HDR HEIC photos default to Display P3 base
	}
	spec.Image = gmImg
	spec.BasePrimaries = basePrimaries
	if spec.MathPrimaries == 0 {
		spec.MathPrimaries = basePrimaries
	}
	return spec, true
}

type heicGainMapMeta struct {
	primaryID     uint32
	gainItemID    uint32
	pitmValOffset int
	pitmIs32      bool
	xmpPayload    []byte
	isoPayload    []byte
}

func parseHEICGainMapMeta(data []byte) (heicGainMapMeta, bool) {
	var out heicGainMapMeta
	// Find top-level "meta" box
	pos := 0
	var metaStart, metaEnd int
	for pos+8 <= len(data) {
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		hdr := 8
		if sz == 1 {
			if pos+16 > len(data) {
				break
			}
			sz64 := binary.BigEndian.Uint64(data[pos+8 : pos+16])
			if sz64 > uint64(len(data)-pos) {
				break
			}
			sz = int(sz64)
			hdr = 16
		} else if sz == 0 {
			sz = len(data) - pos
		}
		if sz < hdr || pos+sz > len(data) {
			break
		}
		if typ == "meta" && pos+hdr+4 <= pos+sz {
			metaStart = pos + hdr + 4 // fullbox version+flags
			metaEnd = pos + sz
			break
		}
		pos += sz
	}
	if metaStart == 0 || metaStart >= metaEnd {
		return out, false
	}

	var gainAuxPropIdx []int // 1-based property indices in ipco matching Apple/ISO gain map auxC
	itemProps := make(map[uint32][]int)
	auxlTargets := make(map[uint32]uint32) // auxItem -> primaryItem
	var xmpItemIDs []uint32
	var ilocPayload []byte

	// Walk child boxes of meta
	p := metaStart
	for p+8 <= metaEnd {
		sz := int(binary.BigEndian.Uint32(data[p : p+4]))
		typ := string(data[p+4 : p+8])
		hdr := 8
		if sz == 1 {
			if p+16 > metaEnd {
				break
			}
			sz64 := binary.BigEndian.Uint64(data[p+8 : p+16])
			if sz64 > uint64(metaEnd-p) {
				break
			}
			sz = int(sz64)
			hdr = 16
		} else if sz == 0 {
			sz = metaEnd - p
		}
		if sz < hdr || p+sz > metaEnd {
			break
		}
		boxStart := p + hdr
		boxEnd := p + sz
		payload := data[boxStart:boxEnd]

		switch typ {
		case "pitm":
			if len(payload) >= 6 {
				ver := payload[0]
				if ver == 0 {
					out.primaryID = uint32(binary.BigEndian.Uint16(payload[4:6]))
					out.pitmValOffset = boxStart + 4
					out.pitmIs32 = false
				} else if len(payload) >= 8 {
					out.primaryID = binary.BigEndian.Uint32(payload[4:8])
					out.pitmValOffset = boxStart + 4
					out.pitmIs32 = true
				}
			}
		case "iprp":
			parseHEICIPRP(payload, &gainAuxPropIdx, itemProps)
		case "iref":
			parseHEICIREF(payload, auxlTargets)
		case "iinf":
			xmpItemIDs = parseHEICXMPItemIDs(payload)
		case "iloc":
			ilocPayload = payload
		}
		p = boxEnd
	}

	if len(gainAuxPropIdx) == 0 || out.pitmValOffset == 0 {
		return out, false
	}
	propSet := make(map[int]bool, len(gainAuxPropIdx))
	for _, idx := range gainAuxPropIdx {
		propSet[idx] = true
	}

	// Pick the item associated with the gainmap auxC property (preferring one linked via auxl -> primaryID).
	var fallbackID uint32
	for itemID, props := range itemProps {
		if itemID == out.primaryID {
			continue
		}
		matched := false
		for _, pidx := range props {
			if propSet[pidx] {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if target, ok := auxlTargets[itemID]; ok && (target == out.primaryID || out.primaryID == 0) {
			out.gainItemID = itemID
			break
		}
		if fallbackID == 0 {
			fallbackID = itemID
		}
	}
	if out.gainItemID == 0 {
		out.gainItemID = fallbackID
	}
	if out.gainItemID == 0 {
		return out, false
	}

	// Extract XMP item payload via iloc if present (for HDRGainMapHeadroom / hdrgm:)
	if len(xmpItemIDs) > 0 && len(ilocPayload) > 0 {
		for _, xid := range xmpItemIDs {
			if xmp := readHEICItemBytes(data, ilocPayload, xid); len(xmp) > 0 {
				if bytes.Contains(xmp, []byte("HDRGainMap")) || bytes.Contains(xmp, []byte("hdrgm:")) {
					out.xmpPayload = xmp
					break
				}
			}
		}
	}
	return out, true
}

func parseHEICIPRP(iprp []byte, gainAuxIdx *[]int, itemProps map[uint32][]int) {
	pos := 0
	for pos+8 <= len(iprp) {
		sz := int(binary.BigEndian.Uint32(iprp[pos : pos+4]))
		typ := string(iprp[pos+4 : pos+8])
		if sz == 0 {
			sz = len(iprp) - pos
		}
		if sz < 8 || pos+sz > len(iprp) {
			break
		}
		payload := iprp[pos+8 : pos+sz]
		switch typ {
		case "ipco":
			cp := 0
			propIdx := 1 // 1-based per ISO 14496-12
			for cp+8 <= len(payload) {
				csz := int(binary.BigEndian.Uint32(payload[cp : cp+4]))
				ctyp := string(payload[cp+4 : cp+8])
				if csz == 0 {
					csz = len(payload) - cp
				}
				if csz < 8 || cp+csz > len(payload) {
					break
				}
				if ctyp == "auxC" && csz > 12 {
					auxData := payload[cp+12 : cp+csz]
					urn := string(bytes.SplitN(auxData, []byte{0}, 2)[0])
					if urn == appleGainMapURN || urn == isoGainMapURN || strings.Contains(strings.ToLower(urn), "hdrgainmap") {
						*gainAuxIdx = append(*gainAuxIdx, propIdx)
					}
				}
				propIdx++
				cp += csz
			}
		case "ipma":
			if len(payload) < 8 {
				break
			}
			ver := payload[0]
			flags := uint32(payload[1])<<16 | uint32(payload[2])<<8 | uint32(payload[3])
			entryCount := int(binary.BigEndian.Uint32(payload[4:8]))
			off := 8
			for i := 0; i < entryCount && off < len(payload); i++ {
				var itemID uint32
				if ver < 1 {
					if off+2 > len(payload) {
						break
					}
					itemID = uint32(binary.BigEndian.Uint16(payload[off : off+2]))
					off += 2
				} else {
					if off+4 > len(payload) {
						break
					}
					itemID = binary.BigEndian.Uint32(payload[off : off+4])
					off += 4
				}
				if off >= len(payload) {
					break
				}
				assocCount := int(payload[off])
				off++
				for j := 0; j < assocCount; j++ {
					if flags&1 != 0 {
						if off+2 > len(payload) {
							break
						}
						v := binary.BigEndian.Uint16(payload[off : off+2])
						off += 2
						itemProps[itemID] = append(itemProps[itemID], int(v&0x7FFF))
					} else {
						if off+1 > len(payload) {
							break
						}
						v := payload[off]
						off++
						itemProps[itemID] = append(itemProps[itemID], int(v&0x7F))
					}
				}
			}
		}
		pos += sz
	}
}

func parseHEICIREF(iref []byte, auxlTargets map[uint32]uint32) {
	if len(iref) < 4 {
		return
	}
	ver := iref[0]
	pos := 4
	for pos+8 <= len(iref) {
		sz := int(binary.BigEndian.Uint32(iref[pos : pos+4]))
		typ := string(iref[pos+4 : pos+8])
		if sz == 0 {
			sz = len(iref) - pos
		}
		if sz < 8 || pos+sz > len(iref) {
			break
		}
		if typ == "auxl" {
			p := iref[pos+8 : pos+sz]
			if ver == 0 && len(p) >= 6 {
				from := uint32(binary.BigEndian.Uint16(p[0:2]))
				cnt := int(binary.BigEndian.Uint16(p[2:4]))
				if cnt >= 1 && 4+2 <= len(p) {
					to := uint32(binary.BigEndian.Uint16(p[4:6]))
					auxlTargets[from] = to
				}
			} else if ver >= 1 && len(p) >= 10 {
				from := binary.BigEndian.Uint32(p[0:4])
				cnt := int(binary.BigEndian.Uint16(p[4:6]))
				if cnt >= 1 && 6+4 <= len(p) {
					to := binary.BigEndian.Uint32(p[6:10])
					auxlTargets[from] = to
				}
			}
		}
		pos += sz
	}
}

func parseHEICXMPItemIDs(iinf []byte) []uint32 {
	if len(iinf) < 6 {
		return nil
	}
	ver := iinf[0]
	off := 6
	if ver >= 1 {
		if len(iinf) < 8 {
			return nil
		}
		off = 8
	}
	var ids []uint32
	for off+8 <= len(iinf) {
		sz := int(binary.BigEndian.Uint32(iinf[off : off+4]))
		typ := string(iinf[off+4 : off+8])
		if sz < 8 || off+sz > len(iinf) {
			break
		}
		if typ == "infe" && sz >= 20 {
			p := iinf[off+8 : off+sz]
			iv := p[0]
			var id uint32
			var itemType string
			var rest []byte
			if iv == 2 && len(p) >= 12 {
				id = uint32(binary.BigEndian.Uint16(p[4:6]))
				itemType = string(p[8:12])
				rest = p[12:]
			} else if iv >= 3 && len(p) >= 14 {
				id = binary.BigEndian.Uint32(p[4:8])
				itemType = string(p[10:14])
				rest = p[14:]
			}
			if itemType == "mime" && bytes.Contains(rest, []byte("rdf+xml")) {
				ids = append(ids, id)
			}
		}
		off += sz
	}
	return ids
}

func readHEICItemBytes(fullData, iloc []byte, targetID uint32) []byte {
	if len(iloc) < 8 {
		return nil
	}
	ver := iloc[0]
	offSize := int(iloc[4] >> 4)
	lenSize := int(iloc[4] & 0x0F)
	baseOffSize := int(iloc[5] >> 4)
	idxSize := 0
	if ver == 1 || ver == 2 {
		idxSize = int(iloc[5] & 0x0F)
	}
	pos := 6
	var itemCount int
	if ver < 2 {
		if pos+2 > len(iloc) {
			return nil
		}
		itemCount = int(binary.BigEndian.Uint16(iloc[pos : pos+2]))
		pos += 2
	} else {
		if pos+4 > len(iloc) {
			return nil
		}
		itemCount = int(binary.BigEndian.Uint32(iloc[pos : pos+4]))
		pos += 4
	}
	readU := func(n int) (uint64, bool) {
		if n == 0 {
			return 0, true
		}
		if pos+n > len(iloc) {
			return 0, false
		}
		var v uint64
		for i := 0; i < n; i++ {
			v = (v << 8) | uint64(iloc[pos+i])
		}
		pos += n
		return v, true
	}
	for i := 0; i < itemCount && pos < len(iloc); i++ {
		var id uint64
		var ok bool
		if ver < 2 {
			id, ok = readU(2)
		} else {
			id, ok = readU(4)
		}
		if !ok {
			return nil
		}
		method := uint64(0)
		if ver == 1 || ver == 2 {
			m, ok := readU(2)
			if !ok {
				return nil
			}
			method = m & 0x0F
		}
		if _, ok := readU(2); !ok { // data_reference_index
			return nil
		}
		baseOff, ok := readU(baseOffSize)
		if !ok {
			return nil
		}
		extCount, ok := readU(2)
		if !ok {
			return nil
		}
		var out []byte
		for e := uint64(0); e < extCount; e++ {
			if _, ok := readU(idxSize); !ok {
				return nil
			}
			extOff, ok1 := readU(offSize)
			extLen, ok2 := readU(lenSize)
			if !ok1 || !ok2 {
				return nil
			}
			if uint32(id) == targetID && method == 0 && extLen > 0 && extLen <= 4<<20 {
				limit := uint64(len(fullData))
				if baseOff <= limit && extOff <= limit-baseOff {
					absOff := baseOff + extOff
					if extLen <= limit-absOff {
						out = append(out, fullData[absOff:absOff+extLen]...)
					}
				}
			}
		}
		if uint32(id) == targetID {
			return out
		}
	}
	return nil
}

// inferJPEGPrimaries guesses the CICP primary code (12=Display P3, 1=sRGB) for a JPEG's embedded ICC.
func inferJPEGPrimaries(icc []byte) uint16 {
	if len(icc) >= 132 {
		if p, ok := radiance.ParseICC(icc); ok && p != nil {
			desc := strings.ToLower(p.Description)
			if strings.Contains(desc, "p3") {
				return 12
			}
			if strings.Contains(desc, "2020") {
				return 9
			}
		}
	}
	return 1
}
