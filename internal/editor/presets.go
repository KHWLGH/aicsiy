package editor

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/platform"
)

// RecipeClipboardMagic prefixes cross-window serialized recipes on the system clipboard.
const RecipeClipboardMagic = "AICSIY-RECIPE-V1:"

// CustomPreset stores a user-authored color grading preset saved under presets/*.json.
type CustomPreset struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Category  string    `json:"category,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
	Recipe    Recipe    `json:"recipe"`
	FilePath  string    `json:"-"`
}

// UserPresetsDir returns the user's persistent presets directory (<AppDataDir>/presets),
// automatically respecting portable mode (portable.txt / sibling settings.json).
func UserPresetsDir() string {
	return filepath.Join(platform.AppDataDir(), "presets")
}

func sanitizePresetFilename(name string) string {
	name = strings.TrimSpace(name)
	var sb strings.Builder
	for _, r := range name {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == ' ':
			sb.WriteRune(r)
		case r > 127 && !strings.ContainsRune(`/\:*?"<>|`, r):
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	clean := strings.Trim(strings.TrimSpace(sb.String()), "._ ")
	if clean == "" {
		clean = "preset"
	}
	if len([]rune(clean)) > 48 {
		clean = string([]rune(clean)[:48])
	}
	return clean
}

func newPresetID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return fmt.Sprintf("p-%d-%s", time.Now().UTC().Unix(), hex.EncodeToString(b[:]))
	}
	return fmt.Sprintf("p-%d", time.Now().UTC().UnixNano())
}

// stripGeometryForPreset returns a color-only Recipe copy so applying a preset never alters crop/rotation/resize.
func stripGeometryForPreset(src Recipe) Recipe {
	out := NewRecipe()
	out.CopyColorGradeFrom(src)
	return out
}

// ListPresets returns all valid custom presets stored in UserPresetsDir(), sorted by Name.
func ListPresets() ([]CustomPreset, error) {
	return ListPresetsInDir(UserPresetsDir())
}

// ListPresetsInDir reads all *.json custom presets from dir, sorted alphabetically by Name.
func ListPresetsInDir(dir string) ([]CustomPreset, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	presets := make([]CustomPreset, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || !strings.EqualFold(filepath.Ext(ent.Name()), ".json") {
			continue
		}
		full := filepath.Join(dir, ent.Name())
		p, err := readPresetFile(full)
		if err != nil {
			continue
		}
		presets = append(presets, p)
	}
	sort.Slice(presets, func(i, j int) bool {
		li := strings.ToLower(presets[i].Name)
		lj := strings.ToLower(presets[j].Name)
		if li != lj {
			return li < lj
		}
		return presets[i].CreatedAt.Before(presets[j].CreatedAt)
	})
	return presets, nil
}

func readPresetFile(path string) (CustomPreset, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CustomPreset{}, err
	}
	return decodePresetBytes(raw, path)
}

func decodePresetBytes(raw []byte, path string) (CustomPreset, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return CustomPreset{}, errors.New("empty preset file")
	}
	var p CustomPreset
	if err := json.Unmarshal(raw, &p); err != nil {
		return CustomPreset{}, err
	}
	// Support importing raw Recipe JSON (without outer CustomPreset wrapper).
	if p.Name == "" && p.ID == "" && !p.Recipe.IsModified() {
		var rec Recipe
		if err := json.Unmarshal(raw, &rec); err == nil {
			p.Recipe = stripGeometryForPreset(rec)
		}
	}
	if p.Name == "" {
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if stem == "" {
			stem = "Preset"
		}
		p.Name = stem
	}
	if p.ID == "" {
		p.ID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	p.FilePath = path
	return p, nil
}

// SavePreset persists a named color-grading preset into UserPresetsDir()/<name>.json atomically.
func SavePreset(name string, recipe Recipe) (CustomPreset, error) {
	return SavePresetInDir(UserPresetsDir(), name, recipe)
}

// SavePresetInDir persists a named color-grading preset into dir atomically.
func SavePresetInDir(dir, name string, recipe Recipe) (CustomPreset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return CustomPreset{}, errors.New("preset name cannot be empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return CustomPreset{}, err
	}
	now := time.Now().UTC()
	p := CustomPreset{
		ID:        newPresetID(),
		Name:      name,
		CreatedAt: now,
		UpdatedAt: now,
		Recipe:    stripGeometryForPreset(recipe),
	}
	base := sanitizePresetFilename(name)
	dst := filepath.Join(dir, base+".json")
	for n := 2; n < 1000; n++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s_%d.json", base, n))
	}
	p.FilePath = dst
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return CustomPreset{}, err
	}
	if err := SaveOverwriteAtomic(dst, data); err != nil {
		return CustomPreset{}, err
	}
	return p, nil
}

func resolvePresetInDir(dir, idOrPath string) (CustomPreset, error) {
	idOrPath = strings.TrimSpace(idOrPath)
	if idOrPath == "" {
		return CustomPreset{}, errors.New("empty preset identifier")
	}
	if filepath.IsAbs(idOrPath) {
		if p, err := readPresetFile(idOrPath); err == nil {
			return p, nil
		}
	}
	cand := filepath.Join(dir, idOrPath)
	if p, err := readPresetFile(cand); err == nil {
		return p, nil
	}
	list, err := ListPresetsInDir(dir)
	if err != nil {
		return CustomPreset{}, err
	}
	for _, p := range list {
		if p.ID == idOrPath || strings.EqualFold(p.FilePath, idOrPath) || strings.EqualFold(filepath.Base(p.FilePath), idOrPath) {
			return p, nil
		}
	}
	return CustomPreset{}, os.ErrNotExist
}

// RenamePreset renames a saved preset in UserPresetsDir() and updates its filename cleanly.
func RenamePreset(idOrPath, newName string) (CustomPreset, error) {
	return RenamePresetInDir(UserPresetsDir(), idOrPath, newName)
}

// RenamePresetInDir renames a saved preset inside dir atomically.
func RenamePresetInDir(dir, idOrPath, newName string) (CustomPreset, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return CustomPreset{}, errors.New("new preset name cannot be empty")
	}
	p, err := resolvePresetInDir(dir, idOrPath)
	if err != nil {
		return CustomPreset{}, err
	}
	oldPath := p.FilePath
	p.Name = newName
	p.UpdatedAt = time.Now().UTC()

	base := sanitizePresetFilename(newName)
	newPath := filepath.Join(dir, base+".json")
	if !strings.EqualFold(newPath, oldPath) {
		for n := 2; n < 1000; n++ {
			if _, err := os.Stat(newPath); os.IsNotExist(err) {
				break
			}
			if strings.EqualFold(newPath, oldPath) {
				break
			}
			newPath = filepath.Join(dir, fmt.Sprintf("%s_%d.json", base, n))
		}
	}
	p.FilePath = newPath
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return CustomPreset{}, err
	}
	if err := SaveOverwriteAtomic(newPath, data); err != nil {
		return CustomPreset{}, err
	}
	if !strings.EqualFold(newPath, oldPath) {
		_ = os.Remove(oldPath)
	}
	return p, nil
}

// DeletePreset deletes a saved preset from UserPresetsDir().
func DeletePreset(idOrPath string) error {
	return DeletePresetInDir(UserPresetsDir(), idOrPath)
}

// DeletePresetInDir deletes a saved preset from dir.
func DeletePresetInDir(dir, idOrPath string) error {
	p, err := resolvePresetInDir(dir, idOrPath)
	if err != nil {
		return err
	}
	return os.Remove(p.FilePath)
}

// ExportPresetFile writes preset as formatted JSON to dstPath atomically.
func ExportPresetFile(preset CustomPreset, dstPath string) error {
	if strings.TrimSpace(dstPath) == "" {
		return errors.New("empty destination path")
	}
	preset.Recipe = stripGeometryForPreset(preset.Recipe)
	if preset.ID == "" {
		preset.ID = newPresetID()
	}
	if preset.Name == "" {
		preset.Name = strings.TrimSuffix(filepath.Base(dstPath), filepath.Ext(dstPath))
	}
	data, err := json.MarshalIndent(preset, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	return SaveOverwriteAtomic(dstPath, data)
}

// ImportPresetFile reads a preset JSON file from srcPath and saves an independent copy into UserPresetsDir().
func ImportPresetFile(srcPath string) (CustomPreset, error) {
	return ImportPresetFileToDir(UserPresetsDir(), srcPath)
}

// ImportPresetFileToDir imports a preset JSON (or legacy 6-band Recipe JSON) into dir.
func ImportPresetFileToDir(dir, srcPath string) (CustomPreset, error) {
	p, err := readPresetFile(srcPath)
	if err != nil {
		return CustomPreset{}, err
	}
	saved, err := SavePresetInDir(dir, p.Name, p.Recipe)
	if err != nil {
		return CustomPreset{}, err
	}
	if p.Category != "" {
		saved.Category = p.Category
		if data, mErr := json.MarshalIndent(saved, "", "  "); mErr == nil {
			_ = SaveOverwriteAtomic(saved.FilePath, data)
		}
	}
	return saved, nil
}

// ApplyCustomPreset blends all color/tone/detail/curve/HSL/LUT parameters from preset p into r at amount [0..100]%,
// preserving geometry, crop, resize, and spot heals intact.
func (r *Recipe) ApplyCustomPreset(p CustomPreset, amount float64) {
	amt := clampF(amount, 0, 100)
	t := amt / 100.0
	base := p.Recipe

	r.ResetColor()
	r.ActivePreset = FilmOriginal
	r.PresetAmount = amt
	r.Exposure = base.Exposure * t
	r.Contrast = base.Contrast * t
	r.Highlights = base.Highlights * t
	r.Shadows = base.Shadows * t
	r.Whites = base.Whites * t
	r.Blacks = base.Blacks * t
	r.Warmth = base.Warmth * t
	r.Tint = base.Tint * t
	r.Vibrance = base.Vibrance * t
	r.Saturation = base.Saturation * t
	r.Clarity = base.Clarity * t
	r.Dehaze = base.Dehaze * t
	r.Sharpness = base.Sharpness * t
	r.Vignette = base.Vignette * t
	r.Denoise = base.Denoise * t
	r.Grain = base.Grain * t
	for i := 0; i < HSLBandCount; i++ {
		r.HSL[i] = HSLShift{
			Hue: base.HSL[i].Hue * t,
			Sat: base.HSL[i].Sat * t,
			Lum: base.HSL[i].Lum * t,
		}
	}
	interpCurve := func(cc CurveChannel) CurveChannel {
		if cc.IsIdentity() || t <= 0.001 {
			return CurveChannel{}
		}
		if t >= 0.999 {
			return cc
		}
		knots := cc.NormalizedKnots()
		var out CurveChannel
		out.Len = uint8(len(knots))
		for i, k := range knots {
			out.Knots[i] = CurveKnot{
				X: k.X,
				Y: float32(float64(k.X) + (float64(k.Y)-float64(k.X))*t),
			}
		}
		return out
	}
	r.CurveMaster = interpCurve(base.CurveMaster)
	r.CurveR = interpCurve(base.CurveR)
	r.CurveG = interpCurve(base.CurveG)
	r.CurveB = interpCurve(base.CurveB)
	if base.LUTPath != "" {
		r.LUTPath = base.LUTPath
		r.LUTIntensity = clampF(base.LUTIntensity*t, 0, 100)
	}
}

// --- Cross-Window Recipe Clipboard Codec ---

type recipeClipboardPayload struct {
	Version      int                    `json:"v"`
	Exposure     float64                `json:"exposure,omitempty"`
	Contrast     float64                `json:"contrast,omitempty"`
	Highlights   float64                `json:"highlights,omitempty"`
	Shadows      float64                `json:"shadows,omitempty"`
	Whites       float64                `json:"whites,omitempty"`
	Blacks       float64                `json:"blacks,omitempty"`
	Warmth       float64                `json:"warmth,omitempty"`
	Tint         float64                `json:"tint,omitempty"`
	Vibrance     float64                `json:"vibrance,omitempty"`
	Saturation   float64                `json:"saturation,omitempty"`
	Clarity      float64                `json:"clarity,omitempty"`
	Dehaze       float64                `json:"dehaze,omitempty"`
	Sharpness    float64                `json:"sharpness,omitempty"`
	Vignette     float64                `json:"vignette,omitempty"`
	Denoise      float64                `json:"denoise,omitempty"`
	Grain        float64                `json:"grain,omitempty"`
	ActivePreset FilmPreset             `json:"preset,omitempty"`
	PresetAmount float64                `json:"preset_amount,omitempty"`
	LUTPath      string                 `json:"lut_path,omitempty"`
	LUTIntensity float64                `json:"lut_intensity,omitempty"`
	CurveMaster  *CurveChannel          `json:"curve_m,omitempty"`
	CurveR       *CurveChannel          `json:"curve_r,omitempty"`
	CurveG       *CurveChannel          `json:"curve_g,omitempty"`
	CurveB       *CurveChannel          `json:"curve_b,omitempty"`
	HSL          []HSLShift             `json:"hsl,omitempty"`
}

// IsRecipeClipboardText reports whether text carries a valid cross-window aicsiy recipe prefix.
func IsRecipeClipboardText(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), RecipeClipboardMagic)
}

// EncodeRecipeClipboard serializes rec's color/grading parameters into a compact magic-prefixed
// JSON string suitable for cross-window copy & paste via the OS clipboard.
func EncodeRecipeClipboard(rec Recipe) (string, error) {
	p := recipeClipboardPayload{
		Version:      1,
		Exposure:     rec.Exposure,
		Contrast:     rec.Contrast,
		Highlights:   rec.Highlights,
		Shadows:      rec.Shadows,
		Whites:       rec.Whites,
		Blacks:       rec.Blacks,
		Warmth:       rec.Warmth,
		Tint:         rec.Tint,
		Vibrance:     rec.Vibrance,
		Saturation:   rec.Saturation,
		Clarity:      rec.Clarity,
		Dehaze:       rec.Dehaze,
		Sharpness:    rec.Sharpness,
		Vignette:     rec.Vignette,
		Denoise:      rec.Denoise,
		Grain:        rec.Grain,
		ActivePreset: rec.ActivePreset,
		PresetAmount: rec.PresetAmount,
		LUTPath:      rec.LUTPath,
		LUTIntensity: rec.LUTIntensity,
	}
	if !rec.CurveMaster.IsIdentity() {
		cm := rec.CurveMaster
		p.CurveMaster = &cm
	}
	if !rec.CurveR.IsIdentity() {
		cr := rec.CurveR
		p.CurveR = &cr
	}
	if !rec.CurveG.IsIdentity() {
		cg := rec.CurveG
		p.CurveG = &cg
	}
	if !rec.CurveB.IsIdentity() {
		cb := rec.CurveB
		p.CurveB = &cb
	}
	if rec.HasHSLEdits() {
		p.HSL = rec.HSL[:]
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return RecipeClipboardMagic + string(raw), nil
}

// DecodeRecipeClipboard parses a magic-prefixed clipboard string back into a sanitized Recipe,
// smoothly accepting both legacy 6-band and 8-band HSL payloads.
func DecodeRecipeClipboard(text string) (Recipe, bool) {
	s := strings.TrimSpace(text)
	if !strings.HasPrefix(s, RecipeClipboardMagic) {
		return Recipe{}, false
	}
	body := strings.TrimSpace(strings.TrimPrefix(s, RecipeClipboardMagic))
	if body == "" || body[0] != '{' {
		return Recipe{}, false
	}
	var p recipeClipboardPayload
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		return Recipe{}, false
	}
	if p.Version <= 0 {
		return Recipe{}, false
	}
	r := NewRecipe()
	r.Exposure = clampF(p.Exposure, -2.0, 2.0)
	r.Contrast = clampF(p.Contrast, -50, 50)
	r.Highlights = clampF(p.Highlights, -50, 50)
	r.Shadows = clampF(p.Shadows, -50, 50)
	r.Whites = clampF(p.Whites, -50, 50)
	r.Blacks = clampF(p.Blacks, -50, 50)
	r.Warmth = clampF(p.Warmth, -50, 50)
	r.Tint = clampF(p.Tint, -50, 50)
	r.Vibrance = clampF(p.Vibrance, -50, 50)
	r.Saturation = clampF(p.Saturation, -50, 50)
	r.Clarity = clampF(p.Clarity, -50, 50)
	r.Dehaze = clampF(p.Dehaze, -50, 50)
	r.Sharpness = clampF(p.Sharpness, 0, 100)
	r.Vignette = clampF(p.Vignette, -50, 50)
	r.Denoise = clampF(p.Denoise, 0, 100)
	r.Grain = clampF(p.Grain, 0, 100)
	r.ActivePreset = p.ActivePreset
	if p.PresetAmount > 0 {
		r.PresetAmount = clampF(p.PresetAmount, 0, 100)
	}
	r.LUTPath = p.LUTPath
	if p.LUTIntensity > 0 || p.LUTPath != "" {
		r.LUTIntensity = clampF(p.LUTIntensity, 0, 100)
	}
	if p.CurveMaster != nil {
		r.CurveMaster = *p.CurveMaster
	}
	if p.CurveR != nil {
		r.CurveR = *p.CurveR
	}
	if p.CurveG != nil {
		r.CurveG = *p.CurveG
	}
	if p.CurveB != nil {
		r.CurveB = *p.CurveB
	}
	for i := 0; i < len(p.HSL) && i < HSLBandCount; i++ {
		r.HSL[i] = HSLShift{
			Hue: clampF(p.HSL[i].Hue, -50, 50),
			Sat: clampF(p.HSL[i].Sat, -50, 50),
			Lum: clampF(p.HSL[i].Lum, -50, 50),
		}
	}
	return r, true
}

// --- Pure Go Standard .cube (17^3 / 33^3 / 2..65^3) 3D LUT Parser & Evaluator ---

// CubeLUT3D holds a parsed Adobe / Iridas .cube 3D color lookup table.
// Entries are stored in standard .cube order: R varies fastest, then G, then B:
// index = ((b*Size + g)*Size + r) * 3.
type CubeLUT3D struct {
	Title     string
	Size      int
	DomainMin [3]float32
	DomainMax [3]float32
	Data      []float32
}

// ParseCubeLUT parses a standard .cube 3D LUT stream (supporting 17^3, 33^3, and general sizes 2..65).
func ParseCubeLUT(r io.Reader) (*CubeLUT3D, error) {
	if r == nil {
		return nil, errors.New("cube lut: nil reader")
	}
	lut := &CubeLUT3D{
		DomainMin: [3]float32{0, 0, 0},
		DomainMax: [3]float32{1, 1, 1},
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var values []float32
	lineNum := 0
	for sc.Scan() {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
			if line == "" {
				continue
			}
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		kw := strings.ToUpper(fields[0])
		switch kw {
		case "TITLE":
			rest := strings.TrimSpace(line[len(fields[0]):])
			lut.Title = strings.Trim(rest, `"`)
			continue
		case "LUT_3D_SIZE":
			if len(fields) < 2 {
				return nil, fmt.Errorf("cube lut line %d: missing LUT_3D_SIZE value", lineNum)
			}
			n, err := strconv.Atoi(fields[1])
			if err != nil || n < 2 || n > 65 {
				return nil, fmt.Errorf("cube lut line %d: unsupported LUT_3D_SIZE %q (supported 2..65)", lineNum, fields[1])
			}
			lut.Size = n
			values = make([]float32, 0, n*n*n*3)
			continue
		case "LUT_1D_SIZE":
			return nil, fmt.Errorf("cube lut line %d: 1D .cube LUTs are not supported; expected LUT_3D_SIZE", lineNum)
		case "DOMAIN_MIN":
			if len(fields) < 4 {
				return nil, fmt.Errorf("cube lut line %d: invalid DOMAIN_MIN", lineNum)
			}
			for i := 0; i < 3; i++ {
				v, err := strconv.ParseFloat(fields[i+1], 32)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("cube lut line %d: invalid DOMAIN_MIN float", lineNum)
				}
				lut.DomainMin[i] = float32(v)
			}
			continue
		case "DOMAIN_MAX":
			if len(fields) < 4 {
				return nil, fmt.Errorf("cube lut line %d: invalid DOMAIN_MAX", lineNum)
			}
			for i := 0; i < 3; i++ {
				v, err := strconv.ParseFloat(fields[i+1], 32)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("cube lut line %d: invalid DOMAIN_MAX float", lineNum)
				}
				lut.DomainMax[i] = float32(v)
			}
			continue
		case "LUT_3D_INPUT_RANGE", "LUT_1D_INPUT_RANGE":
			continue
		}

		// Parse RGB data triple.
		if len(fields) >= 3 {
			rv, errR := strconv.ParseFloat(fields[0], 32)
			gv, errG := strconv.ParseFloat(fields[1], 32)
			bv, errB := strconv.ParseFloat(fields[2], 32)
			if errR != nil || errG != nil || errB != nil ||
				math.IsNaN(rv) || math.IsNaN(gv) || math.IsNaN(bv) {
				return nil, fmt.Errorf("cube lut line %d: malformed RGB entry %q", lineNum, line)
			}
			values = append(values, float32(rv), float32(gv), float32(bv))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("cube lut read: %w", err)
	}
	if lut.Size < 2 {
		return nil, errors.New("cube lut: missing LUT_3D_SIZE header")
	}
	want := lut.Size * lut.Size * lut.Size * 3
	if len(values) != want {
		return nil, fmt.Errorf("cube lut: expected %d entries (%d^3), got %d", want/3, lut.Size, len(values)/3)
	}
	for i := 0; i < 3; i++ {
		if lut.DomainMax[i] <= lut.DomainMin[i]+1e-6 {
			lut.DomainMin[i] = 0
			lut.DomainMax[i] = 1
		}
	}
	lut.Data = values
	return lut, nil
}

// LoadCubeLUT parses a .cube 3D LUT file from disk.
func LoadCubeLUT(path string) (*CubeLUT3D, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCubeLUT(f)
}

type cachedCubeEntry struct {
	modTime int64
	size    int64
	lut     *CubeLUT3D
}

var (
	cubeCacheMu sync.RWMutex
	cubeCache   = map[string]cachedCubeEntry{}
)

// LoadCubeLUTCached returns a cached parsed *CubeLUT3D for path, reloading automatically if the file changes.
func LoadCubeLUTCached(path string) (*CubeLUT3D, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("empty LUT path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mod := info.ModTime().UnixNano()
	sz := info.Size()

	cubeCacheMu.RLock()
	if ent, ok := cubeCache[path]; ok && ent.modTime == mod && ent.size == sz && ent.lut != nil {
		cubeCacheMu.RUnlock()
		return ent.lut, nil
	}
	cubeCacheMu.RUnlock()

	lut, err := LoadCubeLUT(path)
	if err != nil {
		return nil, err
	}
	cubeCacheMu.Lock()
	if len(cubeCache) >= 32 {
		clear(cubeCache)
	}
	cubeCache[path] = cachedCubeEntry{modTime: mod, size: sz, lut: lut}
	cubeCacheMu.Unlock()
	return lut, nil
}

// Eval performs trilinear 3D interpolation of sRGB (r, g, b) through lut,
// matching the 2D-slice hardware bilinear + blue-slice lerp in grade.kage.
func (lut *CubeLUT3D) Eval(r, g, b float64) (float64, float64, float64) {
	if lut == nil || lut.Size < 2 || len(lut.Data) < lut.Size*lut.Size*lut.Size*3 {
		return r, g, b
	}
	n := lut.Size
	nf := float64(n - 1)

	ur := clamp01((r - float64(lut.DomainMin[0])) / math.Max(float64(lut.DomainMax[0]-lut.DomainMin[0]), 1e-5))
	ug := clamp01((g - float64(lut.DomainMin[1])) / math.Max(float64(lut.DomainMax[1]-lut.DomainMin[1]), 1e-5))
	ub := clamp01((b - float64(lut.DomainMin[2])) / math.Max(float64(lut.DomainMax[2]-lut.DomainMin[2]), 1e-5))

	fr := ur * nf
	fg := ug * nf
	fb := ub * nf

	r0 := min(int(fr), n-1)
	g0 := min(int(fg), n-1)
	b0 := min(int(fb), n-1)
	r1 := min(r0+1, n-1)
	g1 := min(g0+1, n-1)
	b1 := min(b0+1, n-1)

	dr := fr - float64(r0)
	dg := fg - float64(g0)
	db := fb - float64(b0)

	at := func(ri, gi, bi int) (float64, float64, float64) {
		idx := ((bi*n+gi)*n + ri) * 3
		return float64(lut.Data[idx+0]), float64(lut.Data[idx+1]), float64(lut.Data[idx+2])
	}
	bilerp := func(bi int) (float64, float64, float64) {
		r00, g00, b00 := at(r0, g0, bi)
		r10, g10, b10 := at(r1, g0, bi)
		r01, g01, b01 := at(r0, g1, bi)
		r11, g11, b11 := at(r1, g1, bi)
		w00 := (1 - dr) * (1 - dg)
		w10 := dr * (1 - dg)
		w01 := (1 - dr) * dg
		w11 := dr * dg
		return r00*w00 + r10*w10 + r01*w01 + r11*w11,
			g00*w00 + g10*w10 + g01*w01 + g11*w11,
			b00*w00 + b10*w10 + b01*w01 + b11*w11
	}

	cr0, cg0, cb0 := bilerp(b0)
	cr1, cg1, cb1 := bilerp(b1)
	return clamp01(cr0 + (cr1-cr0)*db),
		clamp01(cg0 + (cg1-cg0)*db),
		clamp01(cb0 + (cb1-cb0)*db)
}

// BuildSliceImage packs the 3D LUT into a 2D horizontal-strip NRGBA texture of size (N*N) x N
// where texel (b*N + r, g) stores entry (r, g, b). Hardware bilinear sampling inside [b*N+0.5, b*N+N-0.5]
// never bleeds across adjacent blue slices. Sizes > 64 (e.g. 65^3) are smoothly resampled to 33^3 so
// the GPU texture width stays <= 4096px on every GPU backend.
func (lut *CubeLUT3D) BuildSliceImage() (*image.NRGBA, int) {
	if lut == nil || lut.Size < 2 {
		return nil, 0
	}
	n := lut.Size
	if n <= 64 && len(lut.Data) >= n*n*n*3 {
		img := image.NewNRGBA(image.Rect(0, 0, n*n, n))
		for b := 0; b < n; b++ {
			for g := 0; g < n; g++ {
				rowOff := g * img.Stride
				for r := 0; r < n; r++ {
					srcIdx := ((b*n+g)*n + r) * 3
					dstOff := rowOff + (b*n+r)*4
					img.Pix[dstOff+0] = uint8(math.Round(clamp01(float64(lut.Data[srcIdx+0])) * 255.0))
					img.Pix[dstOff+1] = uint8(math.Round(clamp01(float64(lut.Data[srcIdx+1])) * 255.0))
					img.Pix[dstOff+2] = uint8(math.Round(clamp01(float64(lut.Data[srcIdx+2])) * 255.0))
					img.Pix[dstOff+3] = 255
				}
			}
		}
		return img, n
	}

	// Resample oversized LUT (e.g., 65^3) into a 33^3 slice texture (1089x33).
	const outN = 33
	img := image.NewNRGBA(image.Rect(0, 0, outN*outN, outN))
	inv := 1.0 / float64(outN-1)
	for b := 0; b < outN; b++ {
		bf := float64(lut.DomainMin[2]) + float64(b)*inv*float64(lut.DomainMax[2]-lut.DomainMin[2])
		for g := 0; g < outN; g++ {
			gf := float64(lut.DomainMin[1]) + float64(g)*inv*float64(lut.DomainMax[1]-lut.DomainMin[1])
			rowOff := g * img.Stride
			for r := 0; r < outN; r++ {
				rf := float64(lut.DomainMin[0]) + float64(r)*inv*float64(lut.DomainMax[0]-lut.DomainMin[0])
				or, og, ob := lut.Eval(rf, gf, bf)
				dstOff := rowOff + (b*outN+r)*4
				img.Pix[dstOff+0] = uint8(math.Round(clamp01(or) * 255.0))
				img.Pix[dstOff+1] = uint8(math.Round(clamp01(og) * 255.0))
				img.Pix[dstOff+2] = uint8(math.Round(clamp01(ob) * 255.0))
				img.Pix[dstOff+3] = 255
			}
		}
	}
	return img, outN
}
