package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

type pillShaderParams struct {
	radius     float32
	mode       float32
	tint       float32
	frost      float32
	hover      float32
	winActive  float32
	accent     float32
	contrast   float32
	rootVeil   float32
	railW      float32
	hasAcrylic float32
	blur       float32
}

func drawTestPillShader(p *myui.Painter, r myui.Rect, cfg pillShaderParams) {
	ensureStagePillShader()
	vals := stagePillGlassShader.NewValues().
		Float(uPillRadius, cfg.radius).
		Float(uPillMode, cfg.mode).
		Float(uPillTint, cfg.tint).
		Float(uPillFrost, cfg.frost).
		Float(uPillHover, cfg.hover).
		Float(uPillWinActive, cfg.winActive).
		Float(uPillAccent, cfg.accent).
		Float(uPillContrast, cfg.contrast).
		Float(uPillRootVeil, cfg.rootVeil).
		Float(uPillRailW, cfg.railW).
		Float(uPillHasAcrylic, cfg.hasAcrylic)
	stagePillGlassShader.Draw(p, r, shader.Options{
		BackdropBlur: cfg.blur,
		Values:       vals,
	})
}

func renderPillScene(w, h int, backdrop func(p *myui.Painter), pillRect myui.Rect, cfg pillShaderParams) *image.RGBA {
	tt := myui.NewTester(func(c *myui.Context) {
		c.Root().Background(myui.Transparent)
		myui.Box(c).Fill().Draw(func(p *myui.Painter, _ myui.Rect) {
			backdrop(p)
			drawTestPillShader(p, pillRect, cfg)
		})
	}, w, h)
	return tt.Image()
}

func pixelNRGBA(img *image.RGBA, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.RGBAAt(x, y)).(color.NRGBA)
}

func maybeDumpGlassPNG(t *testing.T, name string, img image.Image) {
	t.Helper()
	dir := os.Getenv("AICSIY_GLASS_DUMP")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir dump dir: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create dump png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode dump png: %v", err)
	}
}

// TestPillGlassDoesNotFoldAcrossCenter verifies that refraction inside a 42-DIP pill
// straddling a horizontal photo edge never pulls top-half photo pixels into the bottom rim
// (or vice versa) via oversized displacement and mirrorBox folding.
func TestPillGlassDoesNotFoldAcrossCenter(t *testing.T) {
	const (
		winW, winH = 360, 100
		pillX      = 20
		pillY      = 29
		pillW      = 320
		pillH      = 42
		edgeRow    = 19 // photo stops at row 19 inside the pill
	)

	for _, tc := range []struct {
		name  string
		frost float32
		blur  float32
	}{
		{name: "clear", frost: 0, blur: 0.45},
		{name: "frosted", frost: 1, blur: 16.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := renderPillScene(winW, winH, func(p *myui.Painter) {
				p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: pillY + edgeRow}, myui.RGB(240, 20, 20), 0)
				p.Fill(myui.Rect{X: 0, Y: pillY + edgeRow, W: winW, H: winH - (pillY + edgeRow)}, myui.RGB(20, 40, 240), 0)
			}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
				radius:    21,
				mode:      1,
				tint:      0,
				frost:     tc.frost,
				winActive: 1,
				blur:      tc.blur,
			})
			maybeDumpGlassPNG(t, "fold_"+tc.name+".png", img)

			var bad int
			var worstRow int
			var worstDiff int
			// Sample across the flat horizontal span where SDF coverage is 1.0 up to 1px inside the rim.
			for y := 23; y <= pillH-2; y++ {
				for x := 60; x <= pillW-60; x++ {
					px := pixelNRGBA(img, pillX+x, pillY+y)
					if int(px.R) > int(px.B) {
						bad++
						if d := int(px.R) - int(px.B); d > worstDiff {
							worstDiff = d
							worstRow = y
						}
					}
				}
			}
			if bad > 0 {
				t.Fatalf("%s: %d pixels in bottom half (rows 23..%d) folded red from top half (worst row=%d R-B=%d)",
					tc.name, bad, pillH-2, worstRow, worstDiff)
			}
		})
	}
}

// TestPillGlassNoGhostOverAcrylic verifies that when a Clear capsule sits across a photo's
// edge over translucent Dark Acrylic, pixels over the photo whose refracted sample would bend
// onto the acrylic veil both output full opacity (no unrefracted ghosting) and stay on the photo
// (no dark-navy acrylic band).
func TestPillGlassNoGhostOverAcrylic(t *testing.T) {
	const (
		winW, winH = 360, 100
		pillX      = 20
		pillY      = 29
		pillW      = 320
		pillH      = 42
		redRows    = 5  // rows 0..4 inside the pill are bright RED
		photoRows  = 11 // rows 5..10 inside the pill are bright GREEN; rows 11..42 are OS Acrylic
	)

	img := renderPillScene(winW, winH, func(p *myui.Painter) {
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, myui.RGBA(12, 14, 20, 0.30), 0)
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: pillY + photoRows}, myui.RGB(30, 220, 40), 0)
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: pillY + redRows}, myui.RGB(230, 30, 30), 0)
	}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
		radius:     21,
		mode:       0,
		tint:       0,
		frost:      0,
		winActive:  1,
		rootVeil:   0.30,
		hasAcrylic: 1,
		blur:       0.45,
	})
	maybeDumpGlassPNG(t, "ghost_acrylic.png", img)

	for y := 2; y <= 3; y++ {
		for x := 60; x <= pillW-60; x++ {
			px := pixelNRGBA(img, pillX+x, pillY+y)
			if px.A != 255 {
				t.Fatalf("pixel at (%d,%d) over photo did not output full alpha (ghost risk): RGBA=%v", x, y, px)
			}
			if int(px.G) <= int(px.R)+40 {
				t.Fatalf("unrefracted red stripe ghosted through top rim at (%d,%d): RGBA=%v (expected G > R+40)", x, y, px)
			}
			if px.G < 140 || int(px.G) <= int(px.B)+40 {
				t.Fatalf("dark acrylic refraction band at (%d,%d): RGBA=%v (expected bright green G>=140, G>B+40)", x, y, px)
			}
		}
	}
}

// TestPillGlassDispersionBounded verifies that chromatic dispersion over high-contrast stripes
// stays a tight hairline fringe rather than splitting R and B into wide multi-pixel rainbow bands.
func TestPillGlassDispersionBounded(t *testing.T) {
	const (
		winW, winH = 360, 100
		pillX      = 20
		pillY      = 29
		pillW      = 320
		pillH      = 42
	)

	img := renderPillScene(winW, winH, func(p *myui.Painter) {
		for sy := 0; sy < winH; sy += 4 {
			col := myui.RGB(10, 10, 10)
			if (sy/4)%2 == 0 {
				col = myui.RGB(245, 245, 245)
			}
			p.Fill(myui.Rect{X: 0, Y: float32(sy), W: winW, H: 4}, col, 0)
		}
	}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
		radius:    21,
		mode:      1,
		tint:      0,
		frost:     0,
		winActive: 1,
		blur:      0.45,
	})
	maybeDumpGlassPNG(t, "dispersion_stripes.png", img)

	// Over a sharp 4px black/white square-wave grating, sub-pixel dispersion can spike on the
	// single row straddling a stripe edge, so verify both wide rainbow bands (rows with |R-B| >= 70)
	// and average chromatic split remain tightly bounded (before fix: 18 wide rows, |R-B|=230).
	var sumSplit int
	var wideChromaRows int
	var rows int
	for y := 2; y <= pillH-3; y++ {
		px := pixelNRGBA(img, pillX+pillW/2, pillY+y)
		split := int(px.R) - int(px.B)
		if split < 0 {
			split = -split
		}
		sumSplit += split
		rows++
		if split >= 70 {
			wideChromaRows++
		}
	}
	meanSplit := float64(sumSplit) / float64(rows)
	if wideChromaRows > 4 || meanSplit >= 25.0 {
		t.Fatalf("chromatic dispersion split too wide: wideRows=%d (> 4), mean |R-B|=%.1f (>= 25.0)",
			wideChromaRows, meanSplit)
	}
}

// TestFloatingPanelCornerNoDiagonalCrease verifies that a rounded floating panel whose bezel
// is wider than radius*1.45 produces a smooth normal field across corner diagonals without a crease.
func TestFloatingPanelCornerNoDiagonalCrease(t *testing.T) {
	const (
		winW, winH = 180, 140
		panelX     = 10
		panelY     = 10
		panelW     = 160
		panelH     = 120
	)
	img := renderPillScene(winW, winH, func(p *myui.Painter) {
		// Distinct X/Y color ramps so any abrupt normal flip across the diagonal jumps sharply.
		for y := 0; y < winH; y++ {
			for x := 0; x < winW; x++ {
				r := uint8(clamp32F(float32(x)*255/float32(winW), 0, 255))
				b := uint8(clamp32F(float32(winH-y)*255/float32(winH), 0, 255))
				p.Fill(myui.Rect{X: float32(x), Y: float32(y), W: 1, H: 1}, myui.RGB(r, 40, b), 0)
			}
		}
	}, myui.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}, pillShaderParams{
		radius:    11,
		mode:      4,
		tint:      0,
		frost:     0,
		winActive: 1,
		blur:      0.45,
	})
	maybeDumpGlassPNG(t, "corner_crease.png", img)

	// Walk horizontally across the top-left corner diagonal both in the outer bezel (y=17) and
	// deeper interior (y=40) so neither refraction nor lighting produces a diagonal crease.
	for _, scan := range []struct {
		y, x0, x1 int
		limit     float64
	}{
		{y: 17, x0: 13, x1: 23, limit: 8.0},
		{y: 40, x0: 36, x1: 44, limit: 4.0},
	} {
		var maxStep float64
		var worstX int
		y := panelY + scan.y
		for x := panelX + scan.x0; x < panelX+scan.x1; x++ {
			c0 := pixelNRGBA(img, x, y)
			c1 := pixelNRGBA(img, x+1, y)
			dr := math.Abs(float64(c1.R) - float64(c0.R))
			db := math.Abs(float64(c1.B) - float64(c0.B))
			d := max(dr, db)
			if d > maxStep {
				maxStep = d
				worstX = x - panelX
			}
		}
		if maxStep > scan.limit {
			t.Fatalf("diagonal normal crease at corner (x=%d, y=%d): single-pixel RGB jump=%.2f (> %.1f)",
				worstX, scan.y, maxStep, scan.limit)
		}
	}
}

func testArcDialShaderMetrics() (dialW, dialH, outerR, localCY float32) {
	dialW, dialH = 316, 88
	topPad := float32(4.0)
	archH := dialH - topPad
	halfW := dialW*0.5 - 4.0
	outerR = (halfW*halfW + archH*archH) / (2.0 * archH)
	localCY = topPad + outerR
	return
}

// TestDialGlassDoesNotFold verifies that the straighten dial arc shader keeps refraction bounded
// and does not mirror across its center or ghost over acrylic.
func TestDialGlassDoesNotFold(t *testing.T) {
	dialW, dialH, outerR, localCY := testArcDialShaderMetrics()
	winW := int(dialW) + 40
	winH := int(dialH) + 30
	dialX := float32(20)
	dialY := float32(winH) - dialH

	tt := myui.NewTester(func(c *myui.Context) {
		c.Root().Background(myui.Transparent)
		myui.Box(c).Fill().Draw(func(p *myui.Painter, _ myui.Rect) {
			// Top 36 rows of dial are red, lower rows are blue.
			splitY := dialY + 36
			p.Fill(myui.Rect{X: 0, Y: 0, W: float32(winW), H: splitY}, myui.RGB(240, 20, 20), 0)
			p.Fill(myui.Rect{X: 0, Y: splitY, W: float32(winW), H: float32(winH) - splitY}, myui.RGB(20, 40, 240), 0)
			ensureDialShader()
			vals := dialFig2Shader.NewValues().
				Float(uDialWheelRad, 0).
				Float(uDialActive, 0).
				Float(uDialOuterR, outerR).
				Float(uDialCenterY, localCY).
				Float(uDialMode, 1).
				Float(uDialTint, 0).
				Float(uDialFrost, 0).
				Float(uDialWinActive, 1).
				Float(uDialContrast, 0).
				Float(uDialRootVeil, 0).
				Float(uDialHasAcrylic, 0)
			dialFig2Shader.Draw(p, myui.Rect{X: dialX, Y: dialY, W: dialW, H: dialH}, shader.Options{
				BackdropBlur: 0.45,
				Values:       vals,
			})
		})
	}, winW, winH)
	img := tt.Image()
	maybeDumpGlassPNG(t, "dial_fold.png", img)

	// Apex of the dial is at x = winW/2, y = dialY + 4. At y = dialY + 6 (top bezel), the refracted sample
	// must stay within the red upper half (never shooting 80+ px down past splitY into the blue half).
	cx := winW / 2
	var bad int
	for y := int(dialY) + 6; y <= int(dialY)+24; y++ {
		px := pixelNRGBA(img, cx, y)
		if int(px.B) > int(px.R) {
			bad++
		}
	}
	if bad > 0 {
		t.Fatalf("dial top arc folded %d pixels from blue lower half into upper red region", bad)
	}
}

// TestGlassShadersRender exercises every pill shader mode (0..6) and the dial shader to ensure
// compilation, uniform binding, and non-zero center coverage succeed cleanly.
func TestGlassShadersRender(t *testing.T) {
	for mode := 0; mode <= 6; mode++ {
		hasAcr := float32(0)
		if mode == 0 || mode == 2 || mode == 3 || mode == 5 {
			hasAcr = 1
		}
		img := renderPillScene(160, 80, func(p *myui.Painter) {
			p.Fill(myui.Rect{X: 0, Y: 0, W: 160, H: 80}, myui.RGB(40, 110, 180), 0)
		}, myui.Rect{X: 10, Y: 10, W: 140, H: 60}, pillShaderParams{
			radius:     16,
			mode:       float32(mode),
			tint:       0.25,
			frost:      0,
			winActive:  1,
			rootVeil:   0.22,
			railW:      60,
			hasAcrylic: hasAcr,
			blur:       0.45,
		})
		px := pixelNRGBA(img, 80, 40)
		if px.A == 0 {
			t.Fatalf("mode %d produced transparent center pixel: %v", mode, px)
		}
	}

	// Also verify dock-straddling-edge visual dump if requested.
	if os.Getenv("AICSIY_GLASS_DUMP") != "" {
		img := renderPillScene(360, 100, func(p *myui.Painter) {
			p.Fill(myui.Rect{X: 0, Y: 0, W: 360, H: 100}, myui.RGBA(12, 14, 20, 0.30), 0)
			// Textured photo top half ending at pill row 19 (y=48)
			for y := 0; y < 48; y++ {
				for x := 0; x < 360; x += 8 {
					c := color.RGBA{R: 70, G: 150, B: 220, A: 255}
					if ((x/8)+(y/6))%2 == 0 {
						c = color.RGBA{R: 220, G: 110, B: 85, A: 255}
					}
					p.Fill(myui.Rect{X: float32(x), Y: float32(y), W: 8, H: 1}, myui.RGBA(c.R, c.G, c.B, 1), 0)
				}
			}
		}, myui.Rect{X: 20, Y: 29, W: 320, H: 42}, pillShaderParams{
			radius:     21,
			mode:       0,
			tint:       0,
			frost:      0,
			winActive:  1,
			rootVeil:   0.30,
			hasAcrylic: 1,
			blur:       0.45,
		})
		maybeDumpGlassPNG(t, "dock_edge_preview.png", img)
	}
}

func TestWelcomeHorizontalLiquidGlassLayout(t *testing.T) {
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1120, 720)
	tt.Frame()

	brandRect, okBrand := tt.Find("aicsiy")
	openRect, okOpen := tt.Find("打开图片")
	folderRect, okFolder := tt.Find("打开文件夹")
	pasteRect, okPaste := tt.Find("粘贴")
	if !okBrand || !okOpen || !okFolder || !okPaste {
		t.Fatalf("missing welcome elements: brand=%v open=%v folder=%v paste=%v", okBrand, okOpen, okFolder, okPaste)
	}
	if brandRect.X > 80 || brandRect.Y > 40 {
		t.Fatalf("brand pill not in top-left corner: %+v", brandRect)
	}
	openCY := openRect.Y + openRect.H*0.5
	folderCY := folderRect.Y + folderRect.H*0.5
	pasteCY := pasteRect.Y + pasteRect.H*0.5
	if math.Abs(float64(openRect.H-folderRect.H)) > 1.0 || math.Abs(float64(openRect.H-pasteRect.H)) > 1.0 {
		t.Fatalf("expected uniform-height Studio Welcome action buttons: open=%+v folder=%+v paste=%+v", openRect, folderRect, pasteRect)
	}
	if math.Abs(float64(openCY-folderCY)) > 1 || math.Abs(float64(folderCY-pasteCY)) > 1 ||
		!(openRect.X+openRect.W < folderRect.X && folderRect.X+folderRect.W < pasteRect.X) {
		t.Fatalf("expected non-overlapping horizontal row: open=%+v folder=%+v paste=%+v", openRect, folderRect, pasteRect)
	}

	// Dump resting visual state & test clicking brand-pill + cards.
	maybeDumpGlassPNG(t, "welcome_preview.png", tt.Image())

	tt.ClickAt(brandRect.X+brandRect.W*0.5, brandRect.Y+brandRect.H*0.5)
	if host.openFileCalled != 1 {
		t.Fatalf("expected clicking top-left brand pill to open file dialog, got %d", host.openFileCalled)
	}
	if err := tt.Click("打开图片"); err != nil || host.openFileCalled != 2 {
		t.Fatalf("expected clicking 打开图片 card to open file dialog (count=2), err=%v count=%d", err, host.openFileCalled)
	}
	if err := tt.Click("打开文件夹"); err != nil || host.openFolderCalled != 1 {
		t.Fatalf("expected clicking 打开文件夹 card to open folder dialog, err=%v count=%d", err, host.openFolderCalled)
	}

	// Compact window check: all 3 cards remain horizontally side-by-side inside bounds.
	ttCompact := myui.NewTester(uiApp.View, 560, 480)
	ttCompact.Frame()
	cOpen, ok1 := ttCompact.Find("打开图片")
	cFolder, ok2 := ttCompact.Find("打开文件夹")
	cPaste, ok3 := ttCompact.Find("粘贴")
	if !ok1 || !ok2 || !ok3 || cOpen.X < 0 || cPaste.X+cPaste.W > 560 ||
		math.Abs(float64(cOpen.H-cFolder.H)) > 1 || math.Abs(float64(cOpen.H-cPaste.H)) > 1 ||
		!(cOpen.X+cOpen.W < cFolder.X && cFolder.X+cFolder.W < cPaste.X) ||
		math.Abs(float64((cOpen.Y+cOpen.H*0.5)-(cPaste.Y+cPaste.H*0.5))) > 1 {
		t.Fatalf("compact welcome buttons overflowed or broke geometry: open=%+v folder=%+v paste=%+v", cOpen, cFolder, cPaste)
	}
}

// TestWelcomeStaticAmbientSilkAndNoSwitchFlash verifies that:
//  1. BgAmbient ("氛围流光") on the Welcome screen renders an opaque, softly diffused color wash
//     with darkroom text contrast.
//  2. Switching from one image to a still-loading image in BgAmbient holds the previous photo's
//     ambient aura (or uses the cached filmstrip thumbnail) and NEVER flashes back to the Welcome backdrop.
func TestWelcomeStaticAmbientSilkAndNoSwitchFlash(t *testing.T) {
	// 1. Static Welcome ambient wash
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgAmbient
	uiAmb := NewAppUI(st)
	ttAmb := myui.NewTester(uiAmb.View, 960, 620)
	ttAmb.Frame()
	ambImg := ttAmb.Image()
	maybeDumpGlassPNG(t, "welcome_static_ambient.png", ambImg)

	// Sample around the Welcome bar and its shadow.
	outsideBar := func(x, y int) bool {
		return x <= 280 || x >= 680 || y <= 240 || y >= 400
	}
	lumaAt := func(x, y int) float64 {
		px := pixelNRGBA(ambImg, x, y)
		return (0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)) / 255.0
	}
	const stepX, stepY = 16, 12
	minLuma, maxLuma := 1.0, 0.0
	for y := 70; y < 560; y += stepY {
		for x := 40; x < 920; x += stepX {
			if !outsideBar(x, y) {
				continue
			}
			px := pixelNRGBA(ambImg, x, y)
			if px.A != 255 {
				t.Fatalf("expected opaque static ambient backdrop at (%d,%d), got %v", x, y, px)
			}
			luma := lumaAt(x, y)
			minLuma, maxLuma = min(minLuma, luma), max(maxLuma, luma)
			for _, neighbor := range [2]image.Point{{X: x + stepX, Y: y}, {X: x, Y: y + stepY}} {
				if neighbor.X >= 920 || neighbor.Y >= 560 || !outsideBar(neighbor.X, neighbor.Y) {
					continue
				}
				if jump := math.Abs(lumaAt(neighbor.X, neighbor.Y) - luma); jump > 0.018 {
					t.Fatalf("expected a smooth ambient wash at (%d,%d) to %v, got luminance step %.3f", x, y, neighbor, jump)
				}
			}
		}
	}
	if span := maxLuma - minLuma; span < 0.035 || span > 0.24 {
		t.Fatalf("expected subtle ambient luminance variation, got span=%.3f (min=%.3f max=%.3f)", span, minLuma, maxLuma)
	}
	if maxLuma > 0.30 {
		t.Fatalf("static ambient backdrop too bright for darkroom text legibility: maxLuma=%.3f", maxLuma)
	}

	stDark := app.NewState(&fakeHost{})
	stDark.Lang = i18n.LangZH
	stDark.BgStyle = app.BgDarkroom
	uiDark := NewAppUI(stDark)
	ttDark := myui.NewTester(uiDark.View, 960, 620)
	ttDark.Frame()
	darkImg := ttDark.Image()

	chromaMean := func(im *image.RGBA) float64 {
		var sum float64
		var n int
		for y := 80; y < 540; y += 20 {
			for x := 80; x < 880; x += 24 {
				if !outsideBar(x, y) {
					continue
				}
				px := pixelNRGBA(im, x, y)
				mx := max(max(int(px.R), int(px.G)), int(px.B))
				mn := min(min(int(px.R), int(px.G)), int(px.B))
				sum += float64(mx - mn)
				n++
			}
		}
		return sum / float64(n)
	}
	if ambC, darkC := chromaMean(ambImg), chromaMean(darkImg); ambC <= darkC+1.5 || ambC >= 16.0 {
		t.Fatalf("expected restrained atmospheric chroma on Welcome BgAmbient vs achromatic BgDarkroom: amb=%.1f dark=%.1f", ambC, darkC)
	}

	// 2. Switching from a warm red-orange photo to a still-loading next photo must NEVER flash Welcome backdrop!
	dir := t.TempDir()
	pathA := filepath.Join(dir, "photoA.png")
	pathB := filepath.Join(dir, "photoB.png")
	if err := os.WriteFile(pathA, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	warmImg := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			warmImg.SetNRGBA(x, y, color.NRGBA{R: 230, G: 70, B: 20, A: 255})
		}
	}
	warmAsset := decoder.AssetFromImage(pathA, decoder.FormatPNG, "PNG", 1024, warmImg)

	blockNext := make(chan struct{})
	defer close(blockNext)
	readyA := make(chan struct{}, 1)
	stSwitch := app.NewState(&fakeHost{})
	stSwitch.BgStyle = app.BgAmbient
	stSwitch.Cache = cache.NewRingCache(1, 1, func(ctx context.Context, p string) (*decoder.Asset, error) {
		if p == pathA {
			return warmAsset, nil
		}
		select {
		case <-blockNext:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return warmAsset, nil
	}, func(p string) {
		if p == pathA {
			select {
			case readyA <- struct{}{}:
			default:
			}
		}
	})
	stSwitch.OpenPaths([]string{pathA, pathB})
	<-readyA

	uiSw := NewAppUI(stSwitch)
	ttSw := myui.NewTester(uiSw.View, 640, 400)
	ttSw.Frame()
	if uiSw.stage.ambientBmp == nil {
		t.Fatal("expected photoA warm ambient aura to be cached")
	}

	// Now switch to photoB (which is blocked in StateLoading with asset == nil)
	stSwitch.NextImage()
	ttSw.Frame()
	loadingImg := ttSw.Image()
	// Sample upper-left corner stage margin (far from spinner/topbar): must stay warm red-amber (R > B + 20),
	// NOT jump back to the blue/cyan Welcome silk backdrop (where B > R)!
	bgPx := pixelNRGBA(loadingImg, 24, 120)
	if int(bgPx.R) <= int(bgPx.B)+15 {
		t.Fatalf("switching to loading photo flashed cool Welcome backdrop instead of holding previous warm aura: px=%v", bgPx)
	}
}

func TestSettingsResponsiveExportSegments(t *testing.T) {
	for _, lc := range []struct {
		name string
		lang i18n.Lang
	}{
		{"zh", i18n.LangZH},
		{"en", i18n.LangEN},
	} {
		for _, tc := range []struct {
			width, height  int
			panelW, panelH float32
		}{
			{960, 680, 760, 608},
			{760, 520, 728, 488},
			{640, 480, 608, 448},
			{540, 420, 508, 388},
		} {
			t.Run(fmt.Sprintf("%s_%dx%d", lc.name, tc.width, tc.height), func(t *testing.T) {
				st := app.NewState(&fakeHost{})
				st.Lang = lc.lang
				st.SettingsOpen = true
				st.SettingsCat = app.SettingsExport
				uiApp := NewAppUI(st)
				tr := uiApp.tr()
				tt := myui.NewTester(uiApp.View, tc.width, tc.height)
				tt.Frame()
				tt.Advance(150 * time.Millisecond)
				tt.Frame()

				find := func(label string) myui.Rect {
					t.Helper()
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing %q", label)
					}
					return r
				}
				panel := find(tr.SettingsTitle)
				// Full-window Settings Studio fills the entire viewport cleanly below the 44px unified top bar.
				if panel.W != float32(tc.width) || panel.H != float32(tc.height) || panel.X != 0 || panel.Y != 0 {
					t.Fatalf("expected full-window Settings bounds %dx%d, got %+v", tc.width, tc.height, panel)
				}
				title := find(tr.SetExportFmtTitle)
				row1Labels := []string{tr.ExportFmtAuto, "PNG", "JPEG", "WebP"}
				row2Labels := []string{"AVIF", "JXL", "HEIC"}
				cardRight := float32(tc.width) - 16
				row1 := make([]myui.Rect, len(row1Labels))
				for i, label := range row1Labels {
					option := find(label)
					row1[i] = option
					if option.W <= 0 || option.X+option.W > cardRight-settingsRowPadX+1 {
						t.Fatalf("row 1 format %q exceeds settings section right edge %.1f: %+v", label, cardRight-settingsRowPadX, option)
					}
					if i == 0 {
						if option.Y < title.Y+title.H {
							t.Fatalf("expected 2-row format chip grid stacked cleanly below title: title=%+v option=%+v", title, option)
						}
						// "跟随原图" (4 CJK chars) must never be squeezed below ~60px.
						if lc.lang == i18n.LangZH && option.W < 60 {
							t.Fatalf("expected %q chip to have comfortable width (>=60px), got %+v", label, option)
						}
					} else {
						if math.Abs(float64(option.Y-row1[0].Y)) > 1.0 {
							t.Fatalf("row 1 format %q Y misaligned: got %.1f want %.1f", label, option.Y, row1[0].Y)
						}
						if option.X < row1[i-1].X+row1[i-1].W {
							t.Fatalf("row 1 format %q overlaps previous element: prev=%+v option=%+v", label, row1[i-1], option)
						}
					}
				}
				row2 := make([]myui.Rect, len(row2Labels))
				for i, label := range row2Labels {
					option := find(label)
					row2[i] = option
					if option.W <= 0 || option.X+option.W > cardRight-16 {
						t.Fatalf("row 2 format %q exceeds settings card inner right edge %.1f: %+v", label, cardRight-16, option)
					}
					if option.Y < row1[0].Y+row1[0].H {
						t.Fatalf("row 2 format %q does not sit below row 1: row1=%+v option=%+v", label, row1[0], option)
					}
					if i > 0 {
						if math.Abs(float64(option.Y-row2[0].Y)) > 1.0 {
							t.Fatalf("row 2 format %q Y misaligned: got %.1f want %.1f", label, option.Y, row2[0].Y)
						}
						if option.X < row2[i-1].X+row2[i-1].W {
							t.Fatalf("row 2 format %q overlaps previous element: prev=%+v option=%+v", label, row2[i-1], option)
						}
					}
					if math.Abs(float64(option.X-row1[i].X)) > 1.5 || math.Abs(float64(option.W-row1[i].W)) > 1.5 {
						t.Fatalf("row 2 col %d (%q) not aligned with row 1 col %d: row1=%+v row2=%+v", i, label, i, row1[i], option)
					}
				}
				dumpNarrowLayout(t, tt, fmt.Sprintf("export_%s_%dx%d.png", lc.name, tc.width, tc.height))
			})
		}
	}
}

// TestPillGlassNoDarkBandOverBrightPhotoOnAcrylic reproduces the dark-navy refraction band
// when a Liquid Glass pill, floating panel, settings rail, or arc dial straddles a bright
// photo edge over translucent OS Dark Acrylic.
func TestPillGlassNoDarkBandOverBrightPhotoOnAcrylic(t *testing.T) {
	const (
		winW, winH = 360, 120
		pillX      = 20
		pillY      = 39
		pillW      = 320
		pillH      = 42
		overlap    = 9
		rootVeil   = float32(0.22)
	)
	photoCol := myui.RGB(205, 210, 210)
	acrylicCol := myui.RGBA(12, 14, 20, rootVeil)

	lumaOf := func(px color.NRGBA) float64 {
		return 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
	}
	absDiff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}

	pillCases := []struct {
		name      string
		mode      float32
		frost     float32
		blur      float32
		railW     float32
		invert    bool
		minLuma   float64
		checkAcry bool
	}{
		{name: "clear_bottom_dock", mode: 0, frost: 0, blur: 0, minLuma: 98, checkAcry: true},
		{name: "frosted_bottom_dock", mode: 0, frost: 1, blur: 16, minLuma: 76},
		{name: "clear_topbar_inverted", mode: 0, frost: 0, blur: 0, invert: true, minLuma: 94, checkAcry: true},
		{name: "frosted_topbar_inverted", mode: 0, frost: 1, blur: 16, invert: true, minLuma: 72},
		{name: "floating_menu_clear", mode: 3, frost: 0, blur: 0, minLuma: 62},
		{name: "settings_rail_clear", mode: 5, frost: 0, blur: 0, railW: 180, minLuma: 58},
	}

	for _, tc := range pillCases {
		t.Run(tc.name, func(t *testing.T) {
			img := renderPillScene(winW, winH, func(p *myui.Painter) {
				p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, acrylicCol, 0)
				if tc.invert {
					p.Fill(myui.Rect{X: 0, Y: pillY + pillH - overlap, W: winW, H: winH - (pillY + pillH - overlap)}, photoCol, 0)
				} else {
					p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: pillY + overlap}, photoCol, 0)
				}
			}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
				radius:     21,
				mode:       tc.mode,
				tint:       0,
				frost:      tc.frost,
				winActive:  1,
				rootVeil:   rootVeil,
				railW:      tc.railW,
				hasAcrylic: 1,
				blur:       tc.blur,
			})
			maybeDumpGlassPNG(t, "bright_edge_"+tc.name+".png", img)

			xStart, xEnd := 60, pillW-60
			if tc.railW > 0 {
				xEnd = int(tc.railW) - 10
			}
			yStart, yEnd := 2, overlap-1
			acrylicY := pillH / 2
			if tc.invert {
				yStart, yEnd = pillH-overlap+1, pillH-3
			}

			for y := yStart; y <= yEnd; y++ {
				for x := xStart; x <= xEnd; x += 4 {
					px := pixelNRGBA(img, pillX+x, pillY+y)
					if px.A != 255 {
						t.Fatalf("%s (%d,%d): expected full alpha=255 over bright photo, got %v", tc.name, x, y, px)
					}
					if l := lumaOf(px); l < tc.minLuma {
						t.Fatalf("%s (%d,%d): dark refraction band detected (luma=%.1f < %.1f, RGBA=%v)", tc.name, x, y, l, tc.minLuma, px)
					}
					if diff := absDiff(px.R, px.B); diff >= 30 {
						t.Fatalf("%s (%d,%d): unexpected chromatic edge tint |R-B|=%d >= 30 (RGBA=%v)", tc.name, x, y, diff, px)
					}
				}
			}

			if tc.checkAcry {
				px := pixelNRGBA(img, pillX+pillW/2, pillY+acrylicY)
				if px.A >= 180 {
					t.Fatalf("%s: expected translucent glass over bare OS Acrylic at center, got A=%d (%v)", tc.name, px.A, px)
				}
			}
		})
	}

	t.Run("straighten_dial_clear", func(t *testing.T) {
		dialW, dialH, outerR, localCY := testArcDialShaderMetrics()
		dWinW := int(dialW) + 40
		dWinH := int(dialH) + 30
		dialX := float32(20)
		dialY := float32(dWinH) - dialH
		const dialPhotoRows = 14

		tt := myui.NewTester(func(c *myui.Context) {
			c.Root().Background(myui.Transparent)
			myui.Box(c).Fill().Draw(func(p *myui.Painter, _ myui.Rect) {
				p.Fill(myui.Rect{X: 0, Y: 0, W: float32(dWinW), H: float32(dWinH)}, acrylicCol, 0)
				p.Fill(myui.Rect{X: 0, Y: 0, W: float32(dWinW), H: dialY + dialPhotoRows}, photoCol, 0)
				ensureDialShader()
				vals := dialFig2Shader.NewValues().
					Float(uDialWheelRad, 0).
					Float(uDialActive, 0).
					Float(uDialOuterR, outerR).
					Float(uDialCenterY, localCY).
					Float(uDialMode, 0).
					Float(uDialTint, 0).
					Float(uDialFrost, 0).
					Float(uDialWinActive, 1).
					Float(uDialContrast, 0).
					Float(uDialRootVeil, rootVeil).
					Float(uDialHasAcrylic, 1)
				dialFig2Shader.Draw(p, myui.Rect{X: dialX, Y: dialY, W: dialW, H: dialH}, shader.Options{
					BackdropBlur: 0,
					Values:       vals,
				})
			})
		}, dWinW, dWinH)
		img := tt.Image()
		maybeDumpGlassPNG(t, "bright_edge_dial_clear.png", img)

		cx := dWinW / 2
		for y := int(dialY) + 6; y <= int(dialY)+dialPhotoRows-2; y++ {
			px := pixelNRGBA(img, cx, y)
			if px.A != 255 {
				t.Fatalf("dial (%d,%d): expected alpha=255 over bright photo, got %v", cx, y, px)
			}
			if l := lumaOf(px); l < 105 {
				t.Fatalf("dial (%d,%d): dark refraction band detected (luma=%.1f < 105, RGBA=%v)", cx, y, l, px)
			}
			if diff := absDiff(px.R, px.B); diff >= 30 {
				t.Fatalf("dial (%d,%d): unexpected chromatic edge tint |R-B|=%d >= 30 (RGBA=%v)", cx, y, diff, px)
			}
		}
		if centerPx := pixelNRGBA(img, cx, int(dialY+dialH/2)); centerPx.A >= 180 {
			t.Fatalf("dial: expected translucent glass over bare OS Acrylic at center, got A=%d (%v)", centerPx.A, centerPx)
		}
	})
}

func TestAppleHIGBackgroundRefactor(t *testing.T) {
	// 1. BgDarkroom strict achromatic neutrality & smooth radial falloff
	stDark := app.NewState(&fakeHost{})
	stDark.Lang = i18n.LangZH
	stDark.BgStyle = app.BgDarkroom
	uiDark := NewAppUI(stDark)
	ttDark := myui.NewTester(uiDark.View, 960, 620)
	ttDark.Frame()
	darkImg := ttDark.Image()
	for y := 80; y < 540; y += 24 {
		for x := 40; x < 920; x += 24 {
			if x > 280 && x < 680 && y > 240 && y < 400 {
				continue
			}
			px := pixelNRGBA(darkImg, x, y)
			if absInt(int(px.R)-int(px.B)) > 3 || absInt(int(px.R)-int(px.G)) > 3 {
				t.Fatalf("BgDarkroom not achromatic at (%d,%d): RGBA=%v", x, y, px)
			}
		}
	}
	centerDark := pixelNRGBA(darkImg, 480, 210)
	cornerDark := pixelNRGBA(darkImg, 24, 590)
	if centerDark.B < cornerDark.B {
		t.Fatalf("expected smooth radial darkroom falloff center >= corner: center=%v corner=%v", centerDark, cornerDark)
	}

	// 2. BgAmbient Oklab perceptual restraint (split sky/grass) + 260ms crossfade + Quick Edit neutralization
	dir := t.TempDir()
	splitPath := filepath.Join(dir, "01_split_sky_grass.png")
	warmPath := filepath.Join(dir, "02_warm_sunset.png")
	if err := os.WriteFile(splitPath, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(warmPath, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	splitRaw := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	warmRaw := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if y < 32 {
				splitRaw.SetNRGBA(x, y, color.NRGBA{R: 50, G: 135, B: 235, A: 255})
			} else {
				splitRaw.SetNRGBA(x, y, color.NRGBA{R: 45, G: 185, B: 45, A: 255})
			}
			warmRaw.SetNRGBA(x, y, color.NRGBA{R: 235, G: 95, B: 30, A: 255})
		}
	}
	splitAsset := decoder.AssetFromImage(splitPath, decoder.FormatPNG, "PNG", 1024, splitRaw)
	warmAsset := decoder.AssetFromImage(warmPath, decoder.FormatPNG, "PNG", 1024, warmRaw)

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgAmbient
	st.Cache = cache.NewRingCache(2, 1, func(_ context.Context, p string) (*decoder.Asset, error) {
		if p == splitPath {
			return splitAsset, nil
		}
		return warmAsset, nil
	}, nil)
	if !st.OpenPaths([]string{splitPath, warmPath}) {
		t.Fatal("failed to open test paths")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 960, 620)
	tt.Frame()
	splitImg := tt.Image()
	// Sample vertical margin across the middle of the window height: wide Oklab diffusion prevents sharp horizon band
	topMargin := pixelNRGBA(splitImg, 24, 150)
	midMargin := pixelNRGBA(splitImg, 24, 310)
	botMargin := pixelNRGBA(splitImg, 24, 470)
	if absInt(int(topMargin.G)-int(botMargin.G)) > 24 || absInt(int(midMargin.B)-int(botMargin.B)) > 24 {
		t.Fatalf("expected wide diffused Oklab ambient margin without sharp horizon jump: top=%v mid=%v bot=%v", topMargin, midMargin, botMargin)
	}
	for _, px := range []color.NRGBA{topMargin, midMargin, botMargin} {
		cSpan := max(max(int(px.R), int(px.G)), int(px.B)) - min(min(int(px.R), int(px.G)), int(px.B))
		if cSpan > 48 {
			t.Fatalf("expected bounded Oklab ambient chroma <= 48, got span=%d px=%v", cSpan, px)
		}
	}

	// Switch to warm sunset photo and check 260ms crossfade progression
	st.NextImage()
	waitReady(t, st)
	tt.Frame()
	atStart := pixelNRGBA(tt.Image(), 24, 240)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	atMid := pixelNRGBA(tt.Image(), 24, 240)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	atEnd := pixelNRGBA(tt.Image(), 24, 240)
	if !(atStart.R < atMid.R && atMid.R < atEnd.R) || int(atEnd.R) <= int(atEnd.B)+10 {
		t.Fatalf("expected smooth 260ms crossfade toward warm aura: start=%v mid=%v end=%v", atStart, atMid, atEnd)
	}

	// Quick Edit mode attenuates ambient chroma (~68% toward neutral #18181A)
	spanBefore := max(max(int(atEnd.R), int(atEnd.G)), int(atEnd.B)) - min(min(int(atEnd.R), int(atEnd.G)), int(atEnd.B))
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	qePx := pixelNRGBA(tt.Image(), 24, 240)
	spanQE := max(max(int(qePx.R), int(qePx.G)), int(qePx.B)) - min(min(int(qePx.R), int(qePx.G)), int(qePx.B))
	if spanQE >= spanBefore {
		t.Fatalf("expected Quick Edit to attenuate ambient chroma: before=%d (%v) after=%d (%v)", spanBefore, atEnd, spanQE, qePx)
	}
	st.ExitQuickEdit()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 3. Pure Canvas fades smoothly to deep obsidian (#0A0A0C) in BgAmbient
	st.PureCanvas = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	pureAmb := pixelNRGBA(tt.Image(), 24, 240)
	if pureAmb.R > 16 || pureAmb.G > 16 || pureAmb.B > 16 || absInt(int(pureAmb.R)-int(pureAmb.B)) > 3 {
		t.Fatalf("expected Pure Canvas obsidian in BgAmbient, got %v", pureAmb)
	}

	// 4. BgMica uniform root veil (Welcome == Photo) & Pure Canvas obsidian in BgMica
	stMica := app.NewState(&fakeHost{})
	stMica.BgStyle = app.BgMica
	uiMica := NewAppUI(stMica)
	ttMica := myui.NewTester(uiMica.View, 960, 620)
	ttMica.SetVibrancy(true)
	ttMica.Frame()
	welcomeVeil := uiMica.activeRootVeil()
	welcomeMicaPx := pixelNRGBA(ttMica.Image(), 24, 240)

	stMica.Cache = cache.NewRingCache(1, 1, func(_ context.Context, _ string) (*decoder.Asset, error) {
		return warmAsset, nil
	}, nil)
	stMica.OpenPaths([]string{warmPath})
	waitReady(t, stMica)
	ttMica.Frame()
	photoVeil := uiMica.activeRootVeil()
	photoMicaPx := pixelNRGBA(ttMica.Image(), 24, 240)
	if math.Abs(float64(welcomeVeil-photoVeil)) > 1e-4 || welcomeMicaPx.A != photoMicaPx.A {
		t.Fatalf("expected uniform BgMica root veil across Welcome & photo: welcome=%.3f (%v) photo=%.3f (%v)",
			welcomeVeil, welcomeMicaPx, photoVeil, photoMicaPx)
	}

	stMica.PureCanvas = true
	ttMica.Frame()
	ttMica.Advance(250 * time.Millisecond)
	ttMica.Frame()
	pureMica := pixelNRGBA(ttMica.Image(), 24, 240)
	if pureMica.R > 16 || pureMica.G > 16 || pureMica.B > 16 || absInt(int(pureMica.R)-int(pureMica.B)) > 3 || pureMica.A != 255 {
		t.Fatalf("expected Pure Canvas opaque obsidian in BgMica, got %v", pureMica)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func srgbRelLuma(c color.NRGBA) float64 {
	lin := func(u uint8) float64 {
		v := float64(u) / 255.0
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func wcagContrast(a, b color.NRGBA) float64 {
	la, lb := srgbRelLuma(a), srgbRelLuma(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestLiquidGlassHIGOpticsAndBrightLegibility verifies Apple HIG Liquid Glass invariants:
//   - Adaptive bright-background legibility (>= 4.5:1 WCAG AA contrast over pure white at default tint)
//   - Strictly monotonic luminance transfer (zero highlight solarization/inversion)
//   - Calm darkroom elevation & neutral achromatic graphite (zero icy blue cast)
//   - Restrained specular hairline rim (no chalky wireframe halo; calmer on Settings sheet; stronger on IncreaseContrast)
//   - Zero artificial chromatic dispersion rainbow fringing
func TestLiquidGlassHIGOpticsAndBrightLegibility(t *testing.T) {
	const (
		winW, winH = 240, 100
		pillX      = 20
		pillY      = 32
		pillW      = 200
		pillH      = 36
	)
	whiteLabel := color.NRGBA{R: 245, G: 245, B: 247, A: 255} // ColorTextPrimary #F5F5F7
	lumaOf := func(px color.NRGBA) float64 {
		return 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
	}

	// 1. Bright pure-white background legibility across Clear & Frosted
	for _, tc := range []struct {
		name        string
		frost       float32
		tint        float32
		blur        float32
		minContrast float64
	}{
		{name: "clear_default_tint", frost: 0, tint: 0.24, blur: 0.0, minContrast: 4.5},
		{name: "frosted_default_tint", frost: 1, tint: 0.24, blur: 16.0, minContrast: 5.5},
		{name: "clear_zero_tint", frost: 0, tint: 0.0, blur: 0.0, minContrast: 3.3},
	} {
		t.Run("bright_"+tc.name, func(t *testing.T) {
			img := renderPillScene(winW, winH, func(p *myui.Painter) {
				p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, myui.RGB(255, 255, 255), 0)
			}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
				radius:    18,
				mode:      1,
				tint:      tc.tint,
				frost:     tc.frost,
				winActive: 1,
				blur:      tc.blur,
			})
			center := pixelNRGBA(img, pillX+pillW/2, pillY+pillH/2)
			cr := wcagContrast(whiteLabel, center)
			if cr < tc.minContrast {
				t.Fatalf("%s over pure white: contrast %.2f:1 < %.2f:1 (center RGBA=%v)", tc.name, cr, tc.minContrast, center)
			}
			if absInt(int(center.R)-int(center.B)) > 3 {
				t.Fatalf("%s over pure white introduced color cast: RGBA=%v", tc.name, center)
			}
		})
	}

	// 1b. Warm bright sunset sky (luma ~ 0.72) must remain luminous & transparent in Clear 24% (no muddy gray crush)
	skyPill := renderPillScene(winW, winH, func(p *myui.Painter) {
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, myui.RGB(215, 175, 130), 0)
	}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
		radius:    18,
		mode:      1,
		tint:      0.24,
		frost:     0,
		winActive: 1,
		blur:      0,
	})
	skyPx := pixelNRGBA(skyPill, pillX+pillW/2, pillY+pillH/2)
	if skyLuma := lumaOf(skyPx); skyLuma < 96.0 || int(skyPx.R) <= int(skyPx.B)+12 {
		t.Fatalf("clear 24%% pill crushed or muddied warm bright sky: luma=%.1f RGBA=%v", skyLuma, skyPx)
	}

	// 2. Strictly monotonic luminance curve across 0..255 (zero highlight inversion)
	for _, frost := range []float32{0, 1} {
		prevLuma := -1.0
		for v := 0; v <= 255; v += 17 {
			bg := uint8(v)
			img := renderPillScene(160, 80, func(p *myui.Painter) {
				p.Fill(myui.Rect{X: 0, Y: 0, W: 160, H: 80}, myui.RGB(bg, bg, bg), 0)
			}, myui.Rect{X: 10, Y: 22, W: 140, H: 36}, pillShaderParams{
				radius:    18,
				mode:      1,
				tint:      0.24,
				frost:     frost,
				winActive: 1,
				blur:      0,
			})
			curLuma := lumaOf(pixelNRGBA(img, 80, 40))
			if curLuma < prevLuma-0.5 {
				t.Fatalf("frost=%.0f non-monotonic luminance at bg=%d: prev=%.2f cur=%.2f", frost, v, prevLuma, curLuma)
			}
			prevLuma = curLuma
		}
	}

	// 3. Darkroom elevation, achromatic neutrality, and anisotropic Liquid Glass specular catch-light
	darkPill := renderPillScene(winW, winH, func(p *myui.Painter) {
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, ColorDarkroomBg, 0)
	}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
		radius:    18,
		mode:      1,
		tint:      0.24,
		frost:     0,
		winActive: 1,
		blur:      0.0,
	})
	bgLuma := lumaOf(pixelNRGBA(darkPill, 4, 4))
	bodyPx := pixelNRGBA(darkPill, pillX+pillW/2, pillY+pillH/2)
	bodyLuma := lumaOf(bodyPx)
	if lift := bodyLuma - bgLuma; lift < 6.0 || lift > 28.0 {
		t.Fatalf("expected calm darkroom glass lift in [6..28], got %.1f (bg=%.1f body=%v)", lift, bgLuma, bodyPx)
	}
	if absInt(int(bodyPx.R)-int(bodyPx.B)) > 3 || absInt(int(bodyPx.R)-int(bodyPx.G)) > 3 {
		t.Fatalf("darkroom glass pill not neutral graphite: RGBA=%v", bodyPx)
	}
	var peakRim float64
	for y := pillY; y <= pillY+3; y++ {
		if l := lumaOf(pixelNRGBA(darkPill, pillX+pillW/2, y)); l > peakRim {
			peakRim = l
		}
	}
	if peakRim < 110.0 || peakRim > 215.0 || peakRim <= bodyLuma+45.0 {
		t.Fatalf("expected gleaming anisotropic top catch-light in [110..215] above body=%.1f, got peakRim=%.1f", bodyLuma, peakRim)
	}
	sideRim := max(
		lumaOf(pixelNRGBA(darkPill, pillX+1, pillY+pillH/2)),
		lumaOf(pixelNRGBA(darkPill, pillX+pillW-2, pillY+pillH/2)),
	)
	if sideRim > bodyLuma+45.0 || sideRim >= peakRim-35.0 {
		t.Fatalf("unlit flanks too bright (harsh 360 wireframe): sideRim=%.1f body=%.1f peakRim=%.1f", sideRim, bodyLuma, peakRim)
	}

	// High-contrast mode must measurably strengthen the specular hairline
	hiContrastPill := renderPillScene(winW, winH, func(p *myui.Painter) {
		p.Fill(myui.Rect{X: 0, Y: 0, W: winW, H: winH}, ColorDarkroomBg, 0)
	}, myui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}, pillShaderParams{
		radius:    18,
		mode:      1,
		tint:      0.24,
		frost:     0,
		winActive: 1,
		contrast:  1,
		blur:      0.0,
	})
	var hiPeakRim float64
	for y := pillY; y <= pillY+3; y++ {
		if l := lumaOf(pixelNRGBA(hiContrastPill, pillX+pillW/2, y)); l > hiPeakRim {
			hiPeakRim = l
		}
	}
	if hiPeakRim <= peakRim+20.0 {
		t.Fatalf("IncreaseContrast did not strengthen pill rim enough: normal=%.1f highContrast=%.1f", peakRim, hiPeakRim)
	}

	// Settings modal (Mode=6) outer perimeter rim must be calmer than floating stage pills
	settingsSheet := renderPillScene(260, 140, func(p *myui.Painter) {
		p.Fill(myui.Rect{X: 0, Y: 0, W: 260, H: 140}, ColorDarkroomBg, 0)
	}, myui.Rect{X: 10, Y: 10, W: 240, H: 120}, pillShaderParams{
		radius:    16,
		mode:      6,
		tint:      0.24,
		frost:     0,
		winActive: 1,
		railW:     80,
		blur:      4.0,
	})
	var settingsPeakRim float64
	for y := 10; y <= 13; y++ {
		if l := lumaOf(pixelNRGBA(settingsSheet, 170, y)); l > settingsPeakRim {
			settingsPeakRim = l
		}
	}
	if settingsPeakRim >= peakRim {
		t.Fatalf("Settings modal rim should be calmer than stage pills: settings=%.1f pill=%.1f", settingsPeakRim, peakRim)
	}

	// 4. Subtle refined crown-glass dispersion across sharp black/white grating (zero excessive rainbow smearing)
	stripes := renderPillScene(360, 100, func(p *myui.Painter) {
		for sy := 0; sy < 100; sy += 4 {
			col := myui.RGB(10, 10, 10)
			if (sy/4)%2 == 0 {
				col = myui.RGB(245, 245, 245)
			}
			p.Fill(myui.Rect{X: 0, Y: float32(sy), W: 360, H: 4}, col, 0)
		}
	}, myui.Rect{X: 20, Y: 29, W: 320, H: 42}, pillShaderParams{
		radius:    21,
		mode:      1,
		tint:      0,
		frost:     0,
		winActive: 1,
		blur:      0,
	})
	for y := 2; y <= 39; y++ {
		px := pixelNRGBA(stripes, 180, 29+y)
		if diff := absInt(int(px.R) - int(px.B)); diff > 28 {
			t.Fatalf("excessive chromatic dispersion smear at row %d: |R-B|=%d > 28 (RGBA=%v)", y, diff, px)
		}
	}

	// 5. ReduceTransparency + IncreaseContrast pill & panel surfaces remain neutral and solid
	st := app.NewState(&fakeHost{})
	st.Settings.ReduceTransparency = true
	st.Settings.IncreaseContrast = true
	uiApp := NewAppUI(st)
	ttRT := myui.NewTester(func(c *myui.Context) {
		c.Root().Background(ColorDarkroomBg)
		uiApp.styleAcrylicDock(myui.Box(c).Absolute().Left(16).Top(16).Size(120, 36), RadiusContainer, false, false)
		myui.Box(c).Absolute().Left(16).Top(68).Size(120, 44).Draw(func(p *myui.Painter, r myui.Rect) {
			uiApp.drawAcrylicBackdrop(p, r, RadiusContainer)
		})
		uiApp.styleDockedSidePane(myui.Box(c).Absolute().Left(152).Top(16).Size(160, 96), true, false)
	}, 330, 130)
	rtImg := ttRT.Image()
	rtPillPx := pixelNRGBA(rtImg, 76, 34)
	if rtPillPx.A != 255 || absInt(int(rtPillPx.R)-int(rtPillPx.B)) > 4 {
		t.Fatalf("ReduceTransparency pill expected opaque neutral graphite, got %v", rtPillPx)
	}
}
