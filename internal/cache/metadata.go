package cache

import (
	"fmt"
	"image"
	"math"
	"os"
	"strings"
	"sync"

	"github.com/evanoberholster/imagemeta"
	"github.com/evanoberholster/imagemeta/meta"
)

// ImageMeta holds formatted EXIF, photography & file metadata for the Inspector sidebar.
type ImageMeta struct {
	Camera          string // e.g. "Sony ILCE-7M4"
	Lens            string // e.g. "FE 35mm F1.4 GM"
	ISO             string // e.g. "ISO 100"
	Aperture        string // e.g. "f/1.8"
	Shutter         string // e.g. "1/250s"
	FocalLength     string // e.g. "35mm"
	FocalLength35mm string // e.g. "52mm"
	ExposureBias    string // e.g. "+0.3 EV"
	WhiteBalance    string // "auto" / "manual"
	MeteringMode    string // e.g. "Multi-segment"
	Software        string // e.g. "Adobe Photoshop"
	Artist          string // e.g. "Photographer / Copyright"
	DPI             string // e.g. "300 DPI"
	GPS             string // e.g. "35.6895° N, 139.6917° E"
	DateTaken       string // e.g. "2026-11-29 21:42:10"
	ModTime         string // File modification timestamp from os.Stat
	ColorSpace      string // e.g. "sRGB" / "Adobe RGB"
	HasEXIF         bool
}

// ExposureLine returns a compact photography readout such as "ISO 100 · f/1.8 · 1/250s".
func (m ImageMeta) ExposureLine() string {
	parts := make([]string, 0, 4)
	if m.ISO != "" {
		parts = append(parts, m.ISO)
	}
	if m.Aperture != "" {
		parts = append(parts, m.Aperture)
	}
	if m.Shutter != "" {
		parts = append(parts, m.Shutter)
	}
	if m.FocalLength != "" && len(parts) < 3 {
		parts = append(parts, m.FocalLength)
	}
	return strings.Join(parts, " · ")
}

// MetaRecord bundles EXIF metadata, extracted Oklab color swatches, and 64-bin RGB/Luma histogram.
type MetaRecord struct {
	Meta     ImageMeta
	Swatches []Swatch
	Hist     Histogram
	MetaDone bool
	PalDone  bool
}

// MetaStore caches EXIF parsing and 5-color palette extraction asynchronously per path.
type MetaStore struct {
	mu       sync.Mutex
	records  map[string]*MetaRecord
	onUpdate func()
}

// NewMetaStore creates a new async metadata + palette cache.
func NewMetaStore(onUpdate func()) *MetaStore {
	return &MetaStore{
		records:  make(map[string]*MetaRecord),
		onUpdate: onUpdate,
	}
}

// Invalidate removes cached metadata and palette records for path so subsequent reads reload fresh data.
func (ms *MetaStore) Invalidate(path string) {
	if path == "" {
		return
	}
	ms.mu.Lock()
	delete(ms.records, path)
	ms.mu.Unlock()
}

// Clear drops all cached metadata and palette records.
func (ms *MetaStore) Clear() {
	ms.mu.Lock()
	ms.records = make(map[string]*MetaRecord)
	ms.mu.Unlock()
}

// Get returns the current snapshot for path and triggers async EXIF / palette extraction if needed.
func (ms *MetaStore) Get(path string, thumb image.Image) MetaRecord {
	if path == "" {
		return MetaRecord{}
	}
	ms.mu.Lock()
	rec, ok := ms.records[path]
	if !ok {
		rec = &MetaRecord{}
		ms.records[path] = rec
	}
	needMeta := !rec.MetaDone
	needPal := !rec.PalDone && thumb != nil
	if needMeta {
		rec.MetaDone = true // mark scheduled
	}
	if needPal {
		rec.PalDone = true // mark scheduled
	}
	snap := *rec
	ms.mu.Unlock()

	if needMeta {
		go func(p string, target *MetaRecord) {
			meta := ReadEXIF(p)
			ms.mu.Lock()
			updated := false
			if r, exists := ms.records[p]; exists && r == target {
				r.Meta = meta
				updated = true
			}
			cb := ms.onUpdate
			ms.mu.Unlock()
			if updated && cb != nil {
				cb()
			}
		}(path, rec)
	}

	if needPal {
		go func(p string, th image.Image, target *MetaRecord) {
			swatches := ExtractPalette(th, 5)
			hist := ComputeHistogram(th)
			ms.mu.Lock()
			updated := false
			if r, exists := ms.records[p]; exists && r == target {
				r.Swatches = swatches
				r.Hist = hist
				updated = true
			}
			cb := ms.onUpdate
			ms.mu.Unlock()
			if updated && cb != nil {
				cb()
			}
		}(path, thumb, rec)
	}

	return snap
}

// ReadEXIF parses EXIF/camera parameters and filesystem metadata from path using low-allocation imagemeta.
func ReadEXIF(path string) ImageMeta {
	var m ImageMeta
	if info, err := os.Stat(path); err == nil {
		m.ModTime = info.ModTime().Format("2006-01-02 15:04:05")
	}

	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()

	ex, err := imagemeta.Decode(f)
	if err != nil {
		return m
	}

	makeStr := strings.TrimSpace(ex.IFD0.Make)
	modelStr := strings.TrimSpace(ex.IFD0.Model)
	if modelStr != "" {
		if makeStr != "" && !strings.HasPrefix(strings.ToLower(modelStr), strings.ToLower(makeStr)) {
			m.Camera = makeStr + " " + modelStr
		} else {
			m.Camera = modelStr
		}
	} else if makeStr != "" {
		m.Camera = makeStr
	}

	lensMake := strings.TrimSpace(ex.ExifIFD.LensMake)
	lensModel := strings.TrimSpace(ex.ExifIFD.LensModel)
	if lensModel != "" {
		if lensMake != "" && !strings.HasPrefix(strings.ToLower(lensModel), strings.ToLower(lensMake)) {
			m.Lens = lensMake + " " + lensModel
		} else {
			m.Lens = lensModel
		}
	} else if lensMake != "" {
		m.Lens = lensMake
	}

	iso := ex.ExifIFD.ISOSpeedRatings
	if iso == 0 {
		iso = ex.ExifIFD.RecommendedExposureIndex
	}
	if iso > 0 {
		m.ISO = fmt.Sprintf("ISO %d", iso)
	}

	if fn := float64(ex.ExifIFD.FNumber); fn > 0 {
		m.Aperture = FormatAperture(fn)
	}

	if s := strings.TrimSpace(ex.ExifIFD.ExposureTime.String()); s != "" && s != "0" && s != "0/0" {
		if !strings.HasSuffix(s, "s") {
			s += "s"
		}
		m.Shutter = s
	}

	if fl := float64(ex.ExifIFD.FocalLength); fl > 0 {
		m.FocalLength = fmt.Sprintf("%.0fmm", math.Round(fl))
	}
	if fl35 := float64(ex.ExifIFD.FocalLengthIn35mmFormat); fl35 > 0 {
		f35Str := fmt.Sprintf("%.0fmm", math.Round(fl35))
		if f35Str != m.FocalLength {
			m.FocalLength35mm = f35Str
		}
	}

	if eb := strings.TrimSpace(ex.ExifIFD.ExposureBias.String()); eb != "" && eb != "0/0" {
		m.ExposureBias = eb + " EV"
	}

	switch ex.ExifIFD.WhiteBalance {
	case 1:
		m.WhiteBalance = "manual"
	case 0:
		if m.Camera != "" || m.ISO != "" || m.Aperture != "" || m.Shutter != "" || m.FocalLength != "" {
			m.WhiteBalance = "auto"
		}
	}
	if mm := strings.TrimSpace(ex.ExifIFD.MeteringMode.String()); mm != "" && !strings.EqualFold(mm, "unknown") {
		m.MeteringMode = mm
	}

	m.Software = strings.TrimSpace(ex.IFD0.Software)
	m.Artist = strings.TrimSpace(ex.IFD0.Artist)
	if m.Artist == "" {
		m.Artist = strings.TrimSpace(ex.IFD0.Copyright)
	}
	if ex.IFD0.XResolution > 0 && ex.IFD0.ResolutionUnit != meta.ResolutionUnitNone {
		dpi := ex.IFD0.XResolution
		if ex.IFD0.ResolutionUnit == meta.ResolutionUnitCentimeters {
			dpi *= 2.54
		}
		if dpi >= 1 && dpi <= 10000 {
			m.DPI = fmt.Sprintf("%.0f DPI", math.Round(dpi))
		}
	}

	lat, lon := ex.GPS.Latitude(), ex.GPS.Longitude()
	if (lat != 0 || lon != 0) && !math.IsNaN(lat) && !math.IsNaN(lon) {
		ns := "N"
		if lat < 0 {
			ns = "S"
			lat = -lat
		}
		ew := "E"
		if lon < 0 {
			ew = "W"
			lon = -lon
		}
		m.GPS = fmt.Sprintf("%.4f°%s, %.4f°%s", lat, ns, lon, ew)
	}

	if dt := ex.OriginalDate(); !dt.IsZero() {
		m.DateTaken = dt.Format("2006-01-02 15:04:05")
	}

	switch ex.ExifIFD.ColorSpace {
	case 1:
		m.ColorSpace = "sRGB"
	case 2:
		m.ColorSpace = "Adobe RGB"
	case 65535:
		m.ColorSpace = "Uncalibrated"
	}

	m.HasEXIF = m.Camera != "" || m.Lens != "" || m.ISO != "" || m.Aperture != "" || m.Shutter != "" || m.FocalLength != "" || m.DateTaken != "" || m.GPS != ""
	return m
}

// FormatAperture formats an f-number cleanly (e.g., 1.8 -> "f/1.8", 8.0 -> "f/8").
func FormatAperture(fn float64) string {
	rounded := math.Round(fn*10) / 10
	if math.Abs(rounded-math.Round(rounded)) < 0.01 {
		return fmt.Sprintf("f/%.0f", math.Round(rounded))
	}
	return fmt.Sprintf("f/%.1f", rounded)
}

// FormatAspectRatio returns a recognizable aspect label ("16:9", "3:2", "4:3", "1:1", etc.).
func FormatAspectRatio(w, h int) string {
	if w <= 0 || h <= 0 {
		return "—"
	}
	r := float64(w) / float64(h)
	known := []struct {
		ratio float64
		label string
	}{
		{1.0, "1:1"},
		{16.0 / 9.0, "16:9"},
		{9.0 / 16.0, "9:16"},
		{3.0 / 2.0, "3:2"},
		{2.0 / 3.0, "2:3"},
		{4.0 / 3.0, "4:3"},
		{3.0 / 4.0, "3:4"},
		{16.0 / 10.0, "16:10"},
		{21.0 / 9.0, "21:9"},
		{5.0 / 4.0, "5:4"},
		{4.0 / 5.0, "4:5"},
	}
	for _, k := range known {
		if math.Abs(r-k.ratio) < 0.025 {
			return k.label
		}
	}
	g := gcd(w, h)
	rw, rh := w/g, h/g
	if rw <= 24 && rh <= 24 {
		return fmt.Sprintf("%d:%d", rw, rh)
	}
	return fmt.Sprintf("%.2f:1", r)
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 1 {
		return 1
	}
	return a
}
