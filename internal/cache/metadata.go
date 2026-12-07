package cache

import (
	"container/list"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"

	"aicsiy/internal/imgmeta"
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

// MetaRecord bundles EXIF metadata, extracted Oklab color swatches, and 128-bin RGB/Luma histogram.
type MetaRecord struct {
	Meta     ImageMeta
	Swatches []Swatch
	Hist     Histogram
	MetaDone bool
	PalDone  bool
	path     string
	key      string
	lruElem  *list.Element
}

type metaJob struct {
	key    string
	path   string
	target *MetaRecord
}

type palJob struct {
	key    string
	path   string
	thumb  image.Image
	target *MetaRecord
}

// MetaStore caches EXIF parsing and 5-color palette extraction asynchronously per path with O(1) LRU eviction.
// Pending unstarted jobs are prioritized to the latest active path so rapid scrubbing never stalls behind a FIFO backlog.
type MetaStore struct {
	mu            sync.Mutex
	records       map[string]*MetaRecord
	lru           list.List
	activeKey     string
	pendingMeta   *metaJob
	pendingPal    *palJob
	activeWorkers int
	maxWorkers    int
	onUpdate      func()
}

const maxRecords = 256

// NewMetaStore creates a new async metadata + palette cache.
func NewMetaStore(onUpdate func()) *MetaStore {
	return &MetaStore{
		records:    make(map[string]*MetaRecord),
		maxWorkers: min(max(runtime.GOMAXPROCS(0)/4, 2), 4),
		onUpdate:   onUpdate,
	}
}

// Invalidate removes cached metadata and palette records for path so subsequent reads reload fresh data.
func (ms *MetaStore) Invalidate(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	ms.mu.Lock()
	if ms.pendingMeta != nil && ms.pendingMeta.key == key {
		ms.pendingMeta = nil
	}
	if ms.pendingPal != nil && ms.pendingPal.key == key {
		ms.pendingPal = nil
	}
	if rec, ok := ms.records[key]; ok {
		if rec.lruElem != nil {
			ms.lru.Remove(rec.lruElem)
			rec.lruElem = nil
		}
		delete(ms.records, key)
	}
	ms.mu.Unlock()
}

// Clear drops all cached metadata and palette records.
func (ms *MetaStore) Clear() {
	ms.mu.Lock()
	ms.records = make(map[string]*MetaRecord)
	ms.lru.Init()
	ms.activeKey = ""
	ms.pendingMeta = nil
	ms.pendingPal = nil
	ms.mu.Unlock()
}

func (ms *MetaStore) runWorker() {
	for {
		ms.mu.Lock()
		var mj *metaJob
		var pj *palJob
		if ms.pendingMeta != nil {
			mj = ms.pendingMeta
			ms.pendingMeta = nil
		} else if ms.pendingPal != nil {
			pj = ms.pendingPal
			ms.pendingPal = nil
		} else {
			ms.activeWorkers--
			ms.mu.Unlock()
			return
		}
		ms.mu.Unlock()

		if mj != nil {
			meta := ReadEXIF(mj.path)
			ms.mu.Lock()
			updated := false
			if r, exists := ms.records[mj.key]; exists && r == mj.target {
				r.Meta = meta
				updated = true
			}
			cb := ms.onUpdate
			ms.mu.Unlock()
			if updated && cb != nil {
				cb()
			}
			continue
		}

		swatches := ExtractPalette(pj.thumb, 5)
		hist := ComputeHistogram(pj.thumb)
		ms.mu.Lock()
		updated := false
		if r, exists := ms.records[pj.key]; exists && r == pj.target {
			r.Swatches = swatches
			r.Hist = hist
			updated = true
		}
		cb := ms.onUpdate
		ms.mu.Unlock()
		if updated && cb != nil {
			cb()
		}
	}
}

// Get returns the current snapshot for path and triggers async EXIF / palette extraction if needed.
// Any unstarted pending jobs for previously scrubbed paths are superseded so the active image always runs first.
func (ms *MetaStore) Get(path string, thumb image.Image) MetaRecord {
	if path == "" {
		return MetaRecord{}
	}
	key := cachePathKey(path)
	ms.mu.Lock()
	ms.activeKey = key
	if ms.pendingMeta != nil && ms.pendingMeta.key != key {
		ms.pendingMeta.target.MetaDone = false
		ms.pendingMeta = nil
	}
	if ms.pendingPal != nil && ms.pendingPal.key != key {
		ms.pendingPal.target.PalDone = false
		ms.pendingPal = nil
	}

	rec, ok := ms.records[key]
	if !ok {
		if ms.lru.Len() >= maxRecords {
			if front := ms.lru.Front(); front != nil {
				oldest := front.Value.(*MetaRecord)
				ms.lru.Remove(front)
				oldest.lruElem = nil
				delete(ms.records, oldest.key)
			}
		}
		rec = &MetaRecord{path: path, key: key}
		rec.lruElem = ms.lru.PushBack(rec)
		ms.records[key] = rec
	} else if rec.lruElem != nil && rec.lruElem != ms.lru.Back() {
		ms.lru.MoveToBack(rec.lruElem)
	}

	if !rec.MetaDone {
		rec.MetaDone = true // mark scheduled
		ms.pendingMeta = &metaJob{key: key, path: path, target: rec}
	}
	if !rec.PalDone && thumb != nil {
		rec.PalDone = true // mark scheduled
		ms.pendingPal = &palJob{key: key, path: path, thumb: thumb, target: rec}
	}

	pending := 0
	if ms.pendingMeta != nil {
		pending++
	}
	if ms.pendingPal != nil {
		pending++
	}
	toSpawn := 0
	if pending > 0 && ms.activeWorkers < ms.maxWorkers {
		toSpawn = min(pending, ms.maxWorkers-ms.activeWorkers)
		ms.activeWorkers += toSpawn
	}
	snap := *rec
	ms.mu.Unlock()

	for i := 0; i < toSpawn; i++ {
		go ms.runWorker()
	}

	return snap
}

// ReadEXIF parses EXIF/camera parameters and filesystem metadata from path using zero-dependency imgmeta.
func ReadEXIF(path string) ImageMeta {
	var m ImageMeta
	var fileSize int64
	if info, err := os.Stat(path); err == nil {
		m.ModTime = info.ModTime().Format("2006-01-02 15:04:05")
		fileSize = info.Size()
	}

	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()

	ex, ok := imgmeta.Read(f, fileSize)
	if !ok {
		return m
	}

	makeStr := strings.TrimSpace(ex.Make)
	modelStr := strings.TrimSpace(ex.Model)
	if modelStr != "" {
		if makeStr != "" && !strings.HasPrefix(strings.ToLower(modelStr), strings.ToLower(makeStr)) {
			m.Camera = makeStr + " " + modelStr
		} else {
			m.Camera = modelStr
		}
	} else if makeStr != "" {
		m.Camera = makeStr
	}

	lensMake := strings.TrimSpace(ex.LensMake)
	lensModel := strings.TrimSpace(ex.LensModel)
	if lensModel != "" {
		if lensMake != "" && !strings.HasPrefix(strings.ToLower(lensModel), strings.ToLower(lensMake)) {
			m.Lens = lensMake + " " + lensModel
		} else {
			m.Lens = lensModel
		}
	} else if lensMake != "" {
		m.Lens = lensMake
	}

	iso := ex.ISO
	if iso == 0 {
		iso = ex.REI
	}
	if iso > 0 {
		m.ISO = fmt.Sprintf("ISO %d", iso)
	}

	if ex.FNumber > 0 {
		m.Aperture = FormatAperture(ex.FNumber)
	}

	if s := strings.TrimSpace(ex.ExposureTime); s != "" && s != "0" && s != "0/0" {
		if !strings.HasSuffix(s, "s") {
			s += "s"
		}
		m.Shutter = s
	}

	if ex.FocalLength > 0 {
		m.FocalLength = fmt.Sprintf("%.0fmm", math.Round(ex.FocalLength))
	}
	if ex.FocalLength35mm > 0 {
		f35Str := fmt.Sprintf("%dmm", ex.FocalLength35mm)
		if f35Str != m.FocalLength {
			m.FocalLength35mm = f35Str
		}
	}

	if eb := strings.TrimSpace(ex.ExposureBias); eb != "" && eb != "0/0" {
		m.ExposureBias = eb + " EV"
	}

	switch ex.WhiteBalance {
	case 1:
		m.WhiteBalance = "manual"
	case 0:
		if m.Camera != "" || m.ISO != "" || m.Aperture != "" || m.Shutter != "" || m.FocalLength != "" {
			m.WhiteBalance = "auto"
		}
	}
	if mm := strings.TrimSpace(ex.MeteringMode); mm != "" && !strings.EqualFold(mm, "unknown") {
		m.MeteringMode = mm
	}

	m.Software = strings.TrimSpace(ex.Software)
	m.Artist = strings.TrimSpace(ex.Artist)
	if m.Artist == "" {
		m.Artist = strings.TrimSpace(ex.Copyright)
	}
	if ex.XResolution > 0 && ex.ResolutionUnit != 1 {
		dpi := ex.XResolution
		if ex.ResolutionUnit == 3 {
			dpi *= 2.54
		}
		if dpi >= 1 && dpi <= 10000 {
			m.DPI = fmt.Sprintf("%.0f DPI", math.Round(dpi))
		}
	}

	if ex.HasGPS {
		lat, lon := ex.GPSLat, ex.GPSLon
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
	}

	if !ex.DateTime.IsZero() {
		m.DateTaken = ex.DateTime.Format("2006-01-02 15:04:05")
	}

	switch ex.ColorSpace {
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
