package ui

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var getBrandIconBitmap = sync.OnceValue(func() *myui.Bitmap {
	bmp, _ := myui.DecodeBitmap(resources.IconPNG)
	return bmp
})

// alphaGridShader renders a crisp, subtle transparency checkerboard strictly inside an image's
// display bounds (never across the outer stage margin!) in a single 120Hz GPU pass.
const alphaGridShaderSrc = `package main

var CellSize float
var Light float

func Fragment(dst vec4, pos vec2) vec4 {
	cs := max(CellSize, 4.0)
	cx := floor(pos.x / cs)
	cy := floor(pos.y / cs)
	odd := mod(cx+cy, 2.0)
	var c0 vec3
	var c1 vec3
	if Light > 0.5 {
		c0 = vec3(0.976, 0.980, 0.988)
		c1 = vec3(0.878, 0.894, 0.918)
	} else {
		c0 = vec3(0.132, 0.144, 0.174)
		c1 = vec3(0.180, 0.196, 0.234)
	}
	col := mix(c0, c1, step(0.5, odd))
	return vec4(col, 1.0)
}
`

var (
	alphaGridOnce   sync.Once
	alphaGridShader *shader.Shader
	uAlphaGridCell  shader.Uniform
	uAlphaGridLight shader.Uniform
)

func ensureAlphaGridShader() {
	alphaGridOnce.Do(func() {
		alphaGridShader = shader.MustCompile(alphaGridShaderSrc)
		uAlphaGridCell = alphaGridShader.Uniform("CellSize")
		uAlphaGridLight = alphaGridShader.Uniform("Light")
	})
}

// getWelcomeAmbientBitmap lazily synthesizes a static silk-aurora backdrop once in ~2ms
// (zero GPU shader compilation, zero background animation, 0% idle GPU/CPU usage) for
// BgAmbient ("氛围流光") on the Welcome screen.
var getWelcomeAmbientBitmap = sync.OnceValue(func() *myui.Bitmap {
	const w, h = 384, 240
	out := image.NewRGBA(image.Rect(0, 0, w, h))

	clamp01 := func(v float64) float64 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 1
		}
		return v
	}
	smoothstep := func(e0, e1, x float64) float64 {
		t := clamp01((x - e0) / (e1 - e0))
		return t * t * (3 - 2*t)
	}
	silkDrape := func(px, py, ca, sa, offsetY, baseW, arch, tFlow, seed float64) (body, rim, pleat, bloom float64) {
		s := px*ca - py*sa
		n := px*sa + py*ca
		n = n - arch*math.Sin(s*1.12+seed*0.6) - 0.095*math.Sin(s*1.85-tFlow*0.64+seed) - 0.048*math.Cos(s*3.20+tFlow*0.43+seed*1.7)
		s = s + 0.095*math.Sin(n*2.35+tFlow*0.38+seed*0.9)

		spine := offsetY + 0.09*math.Sin(s*1.55-tFlow*0.74+math.Sin(tFlow*0.33+seed)*0.90+seed*2.3)
		twist := 1.25*math.Sin(s*1.28-tFlow*0.52+seed*3.1) + 0.65*math.Cos(s*2.25+tFlow*0.34-seed*1.4)
		tau := twist / math.Sqrt(1.0+twist*twist)

		wMod := 0.82 + 0.24*math.Sin(s*1.18+tFlow*0.41+seed*0.7)
		halfW := baseW * wMod * (0.56 + 0.44*math.Sqrt(tau*tau+0.12))
		if halfW < 0.04 {
			halfW = 0.04
		}

		u := (n - spine) / halfW
		uA := (u + 1.0) * 0.5
		uB := (1.0 - u) * 0.5

		onA := smoothstep(-0.030, 0.018, uA)
		tailA := clamp01(1.0 - uA)
		bodyA := onA * math.Pow(tailA, 1.60)
		rimA := onA * math.Exp(-math.Max(uA, 0)*17.0) * smoothstep(-0.025, 0.009, uA)
		pwA1 := 0.5 + 0.5*math.Sin(uA*15.5-s*2.1+tFlow*0.82+seed*4.2)
		pwA2 := 0.5 + 0.5*math.Cos(uA*7.6+s*1.3-tFlow*0.54+seed*2.1)
		pleatA := onA * math.Pow(tailA, 1.18) * (pwA1*pwA1*pwA1*0.65 + math.Pow(pwA2, 2.3)*0.35) * smoothstep(0.0, 0.09, uA)

		onB := smoothstep(-0.030, 0.018, uB)
		tailB := clamp01(1.0 - uB)
		bodyB := onB * math.Pow(tailB, 1.60)
		rimB := onB * math.Exp(-math.Max(uB, 0)*17.0) * smoothstep(-0.025, 0.009, uB)
		pwB1 := 0.5 + 0.5*math.Sin(uB*15.5+s*2.1-tFlow*0.78+seed*5.1)
		pwB2 := 0.5 + 0.5*math.Cos(uB*7.6-s*1.3+tFlow*0.51+seed*2.9)
		pleatB := onB * math.Pow(tailB, 1.18) * (pwB1*pwB1*pwB1*0.65 + math.Pow(pwB2, 2.3)*0.35) * smoothstep(0.0, 0.09, uB)

		kA := 0.5 + 0.5*tau
		kB := 0.5 - 0.5*tau
		waist := math.Exp(-twist*twist*2.2) * math.Exp(-u*u*2.6) * 0.36
		envS := smoothstep(1.85, 0.48, math.Abs(s-0.18*math.Sin(tFlow*0.24+seed)))
		return (kA*bodyA + kB*bodyB) * envS, (kA*rimA + kB*rimB + waist) * envS, (kA*pleatA + kB*pleatB) * envS, math.Exp(-(u*u)*1.15) * envS
	}

	// Curated balanced S-drape silk posture (glacial cyan, royal sapphire, and twilight orchid-violet)
	const t = 25.3
	macroAng := -0.20 + 0.22*math.Sin(t*0.103) + 0.11*math.Cos(t*0.0637)
	macroArch := 0.22*math.Sin(t*0.089+0.8) + 0.10*math.Cos(t*0.1440)
	t1 := t*0.46 + 0.42*math.Sin(t*0.197) + 0.22*math.Cos(t*0.1218)
	t2 := t*0.39 + 0.45*math.Cos(t*0.163+1.9) + 0.20*math.Sin(t*0.1007)
	t3 := t*0.35 + 0.40*math.Sin(t*0.139+4.1) + 0.24*math.Cos(t*0.2249)
	ang1 := macroAng - 0.08 + 0.13*math.Sin(t*0.149+0.4)
	ca1, sa1 := math.Cos(ang1), math.Sin(ang1)
	off1 := -0.05 + 0.12*math.Sin(t*0.157+0.7) + 0.05*math.Cos(t*0.2540)
	arch1 := macroArch + 0.09*math.Sin(t*0.127)
	ang2 := macroAng + 0.11 + 0.14*math.Cos(t*0.121+2.2)
	ca2, sa2 := math.Cos(ang2), math.Sin(ang2)
	off2 := 0.02 + 0.13*math.Cos(t*0.133+2.5) + 0.05*math.Sin(t*0.2152)
	arch2 := -macroArch*0.65 + 0.12*math.Cos(t*0.107+1.6)
	ang3 := macroAng - 0.02 + 0.16*math.Sin(t*0.097+4.3)
	ca3, sa3 := math.Cos(ang3), math.Sin(ang3)
	off3 := 0.08 + 0.12*math.Sin(t*0.119+4.8) + 0.06*math.Cos(t*0.1925)
	arch3 := macroArch*0.80 - 0.11*math.Sin(t*0.137+2.9)

	l1x, l1y, l1z := math.Sin(t*0.11)*0.55-0.30, -0.42, 0.74
	l1n := math.Sqrt(l1x*l1x + l1y*l1y + l1z*l1z)
	l1x, l1y, l1z = l1x/l1n, l1y/l1n, l1z/l1n
	l2x, l2y, l2z := 0.42, math.Cos(t*0.09)*0.48+0.28, 0.76
	l2n := math.Sqrt(l2x*l2x + l2y*l2y + l2z*l2z)
	l2x, l2y, l2z = l2x/l2n, l2y/l2n, l2z/l2n

	workers := min(max(runtime.GOMAXPROCS(0), 1), 8)
	var wg sync.WaitGroup
	rowsPer := (h + workers - 1) / workers
	for wi := 0; wi < workers; wi++ {
		y0 := wi * rowsPer
		y1 := min(y0+rowsPer, h)
		if y0 >= y1 {
			continue
		}
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			const aspect = 1.6
			for y := y0; y < y1; y++ {
				uvY := (float64(y) + 0.5) / float64(h)
				py := uvY - 0.5
				row := out.Pix[y*out.Stride:]
				for x := 0; x < w; x++ {
					uvX := (float64(x) + 0.5) / float64(w)
					px := (uvX - 0.5) * aspect

					ph1 := px*2.3 + py*1.8 - t*0.21 + 0.55*math.Sin(py*2.0+t*0.15)
					ph2 := px*1.6 - py*2.5 + t*0.17 + 0.55*math.Cos(px*1.9-t*0.13)
					dhx := 0.16*math.Cos(ph1)*2.3 + 0.14*math.Cos(ph2)*1.6
					dhy := 0.16*math.Cos(ph1)*1.8 - 0.14*math.Cos(ph2)*2.5
					invN := 1.0 / math.Sqrt(dhx*dhx+dhy*dhy+1.0)
					nx, ny, nz := -dhx*invN, -dhy*invN, invN
					d1 := math.Max(nx*l1x+ny*l1y+nz*l1z, 0)
					d1sq := d1 * d1
					s1 := d1sq * d1sq * math.Sqrt(d1)
					d2 := math.Max(nx*l2x+ny*l2y+nz*l2z, 0)
					d2sq := d2 * d2
					s2 := d2sq * d2sq * math.Sqrt(d2)

					bgMix := clamp01(1.0 - uvY*0.86)
					r := 0.020 + 0.016*bgMix + 0.042*s1*0.45 + 0.110*s2*0.40
					g := 0.028 + 0.022*bgMix + 0.115*s1*0.45 + 0.052*s2*0.40
					b := 0.056 + 0.038*bgMix + 0.220*s1*0.45 + 0.195*s2*0.40

					b1, r1, p1, bl1 := silkDrape(px, py, ca1, sa1, off1, 0.44, arch1, t1, 1.15)
					b2, r2, p2, bl2 := silkDrape(px, py, ca2, sa2, off2, 0.50, arch2, t2, 3.70)
					b3, r3, p3, bl3 := silkDrape(px, py, ca3, sa3, off3, 0.43, arch3, t3, 6.25)

					m1b := 0.5 + 0.5*math.Sin(px*1.7+t*0.17)
					m1r := 0.5 + 0.5*math.Cos(py*2.0-t*0.21)
					w1b := bl1*0.15 + b1*0.30 + p1*0.22
					w1r := r1*0.38 + p1*0.09
					r += (0.03+0.06*m1b)*w1b + (0.44+0.18*m1r)*w1r
					g += (0.52+0.28*m1b)*w1b + (0.90+0.08*m1r)*w1r
					b += (0.90-0.12*m1b)*w1b + (1.00-0.06*m1r)*w1r

					m2b := 0.5 + 0.5*math.Cos(px*1.5-t*0.15)
					m2r := 0.5 + 0.5*math.Sin(py*1.8+t*0.19)
					w2b := bl2*0.14 + b2*0.27 + p2*0.20
					w2r := r2*0.32 + p2*0.08
					r += (0.15+0.23*m2b)*w2b + (0.50+0.20*m2r)*w2r
					g += (0.30-0.08*m2b)*w2b + (0.66-0.10*m2r)*w2r
					b += (0.88+0.02*m2b)*w2b + 1.00*w2r

					m3b := 0.5 + 0.5*math.Sin(py*1.9-t*0.16)
					m3r := 0.5 + 0.5*math.Cos(px*1.6+t*0.14)
					w3b := bl3*0.13 + b3*0.26 + p3*0.19
					w3r := r3*0.33 + p3*0.08
					r += (0.52+0.36*m3b)*w3b + (0.86+0.14*m3r)*w3r
					g += (0.20+0.06*m3b)*w3b + (0.58+0.04*m3r)*w3r
					b += (0.86-0.26*m3b)*w3b + (1.00-0.18*m3r)*w3r

					shimmer := clamp01((b1*b2+b1*b3+b2*b3)*0.42+(r1*b2+r2*b3+r3*b1)*0.36) * 0.18
					r += 0.54 * shimmer
					g += 0.86 * shimmer
					b += 1.00 * shimmer

					edgeD := ((uvX-0.5)*(uvX-0.5) + (uvY-0.5)*(uvY-0.5)) * 2.0
					vig := 1.0 - 0.25*clamp01(edgeD*0.86)
					r, g, b = r*vig, g*vig, b*vig
					r, g, b = r/(1+r*0.78), g/(1+g*0.78), b/(1+b*0.78)

					// Subtle deterministic ordered dither to prevent 8-bit darkroom gradient banding
					d := (float64(((x*17+y*31)&15)) - 7.5) / (16.0 * 255.0)
					o := x * 4
					row[o+0] = uint8(clamp01(r+d)*255.0 + 0.5)
					row[o+1] = uint8(clamp01(g+d)*255.0 + 0.5)
					row[o+2] = uint8(clamp01(b+d)*255.0 + 0.5)
					row[o+3] = 255
				}
			}
		}(y0, y1)
	}
	wg.Wait()
	return myui.NewBitmap(out)
})

// WarmWelcomeBackdrop pre-synthesizes the static silk-aurora Welcome backdrop in parallel with window creation.
func WarmWelcomeBackdrop() {
	_ = getWelcomeAmbientBitmap()
}

// StageState stores ephemeral pointer gesture state, ambient aura cache, & post-upload pixel release.
type StageState struct {
	panning        bool
	lastX          float32
	lastY          float32
	displayedID    string
	drawnFrames    int
	lastRotation90 int
	dragOver       bool

	loadingPath  string
	loadingSince time.Time

	ambientPath string
	ambientBmp  *myui.Bitmap
	gridVals    *shader.Values
}

// ensureAmbientAura builds and caches a silky 48x48 blurred, color-boosted, vignetted ambient aura
// bitmap sampled from the active image's thumbnail (stack-allocated O(1)-per-pixel running-sum blur, <30us).
func (s *StageState) ensureAmbientAura(path string, thumb *image.NRGBA) *myui.Bitmap {
	if path == "" || thumb == nil {
		return nil
	}
	if s.ambientPath == path && s.ambientBmp != nil {
		return s.ambientBmp
	}
	tb := thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if tw <= 0 || th <= 0 {
		return nil
	}

	const N = 48
	const rad = 6
	const invWin = float32(1.0 / float64(2*rad+1))
	var buf, tmp [N * N][3]float32

	const inv255 = float32(1.0 / 255.0)
	for y := 0; y < N; y++ {
		sy := tb.Min.Y + (y*th)/N
		rowOff := (sy - tb.Min.Y) * thumb.Stride
		base := y * N
		for x := 0; x < N; x++ {
			sx := tb.Min.X + (x*tw)/N
			off := rowOff + (sx-tb.Min.X)*4
			a := float32(thumb.Pix[off+3]) * inv255
			k := inv255 * a
			buf[base+x] = [3]float32{
				float32(thumb.Pix[off+0]) * k,
				float32(thumb.Pix[off+1]) * k,
				float32(thumb.Pix[off+2]) * k,
			}
		}
	}

	// 3-pass separable O(1)-per-pixel running-sum box blur (radius = 6 on 48x48 grid)
	for pass := 0; pass < 3; pass++ {
		for y := 0; y < N; y++ {
			row := y * N
			var sr, sg, sb float32
			for k := -rad; k <= rad; k++ {
				c := buf[row+min(max(k, 0), N-1)]
				sr += c[0]
				sg += c[1]
				sb += c[2]
			}
			tmp[row] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			for x := 1; x < N; x++ {
				outC := buf[row+max(x-rad-1, 0)]
				inC := buf[row+min(x+rad, N-1)]
				sr += inC[0] - outC[0]
				sg += inC[1] - outC[1]
				sb += inC[2] - outC[2]
				tmp[row+x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			}
		}
		for x := 0; x < N; x++ {
			var sr, sg, sb float32
			for k := -rad; k <= rad; k++ {
				c := tmp[min(max(k, 0), N-1)*N+x]
				sr += c[0]
				sg += c[1]
				sb += c[2]
			}
			buf[x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			for y := 1; y < N; y++ {
				outC := tmp[max(y-rad-1, 0)*N+x]
				inC := tmp[min(y+rad, N-1)*N+x]
				sr += inC[0] - outC[0]
				sg += inC[1] - outC[1]
				sb += inC[2] - outC[2]
				buf[y*N+x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			}
		}
	}

	out := image.NewRGBA(image.Rect(0, 0, N, N))
	for y := 0; y < N; y++ {
		ny := (float64(y)+0.5)/float64(N)*2.0 - 1.0
		ny2 := ny * ny
		base := y * N
		row := out.Pix[y*out.Stride:]
		for x := 0; x < N; x++ {
			nx := (float64(x)+0.5)/float64(N)*2.0 - 1.0
			c := buf[base+x]
			r, g, b := float64(c[0]), float64(c[1]), float64(c[2])
			luma := 0.2126*r + 0.7152*g + 0.0722*b
			r = luma + (r-luma)*1.40
			g = luma + (g-luma)*1.40
			b = luma + (b-luma)*1.40
			if luma < 0.035 {
				r, g, b = 0.085, 0.098, 0.132
			} else {
				targetL := 0.105 + 0.255*(1.0-math.Pow(math.Max(1.0-luma, 0.0), 1.4))
				scale := (targetL / luma) * 0.78
				r = r*scale + 0.028
				g = g*scale + 0.032
				b = b*scale + 0.044
			}
			vig := 1.0 - 0.22*math.Min((nx*nx+ny2)*0.58, 1.0)
			r = math.Min(math.Max(r*vig, 0.04), 0.48)
			g = math.Min(math.Max(g*vig, 0.04), 0.48)
			b = math.Min(math.Max(b*vig, 0.05), 0.52)

			po := x * 4
			row[po+0] = uint8(r*255.0 + 0.5)
			row[po+1] = uint8(g*255.0 + 0.5)
			row[po+2] = uint8(b*255.0 + 0.5)
			row[po+3] = 255
		}
	}

	s.ambientPath = path
	s.ambientBmp = myui.NewBitmap(out)
	return s.ambientBmp
}

func (a *AppUI) drawStageBackdropForm(p *myui.Painter, r myui.Rect, asset *decoder.Asset) {
	if a.hasOSAcrylic {
		return
	}
	switch a.State.BgStyle {
	case app.BgAmbient:
		if a.State.HasImage() {
			// 1. Active image's own thumbnail (zero I/O)
			if asset != nil && asset.Thumb != nil {
				if aura := a.stage.ensureAmbientAura(asset.Path, asset.Thumb); aura != nil {
					p.Image(aura, r, myui.FillBox)
					return
				}
			}
			// 2. Filmstrip thumbnail for the newly selected image if already cached (instant color transition!)
			if cur := a.State.Playlist.Current(); cur != "" && a.thumbStore != nil {
				if thumb := a.thumbStore.Image(cur); thumb != nil {
					if aura := a.stage.ensureAmbientAura(cur, thumb); aura != nil {
						p.Image(aura, r, myui.FillBox)
						return
					}
				}
			}
			// 3. Hold previous photo's ambient aura while the next photo decodes — never flash Welcome backdrop!
			if a.stage.ambientBmp != nil {
				p.Image(a.stage.ambientBmp, r, myui.FillBox)
				return
			}
			// 4. First photo still decoding on direct open: calm neutral darkroom base
			p.Fill(r, ColorAmbientBaseBg, 0)
			return
		}
		// Welcome screen (!HasImage): drop stale photo aura and paint static silk-aurora Welcome backdrop
		a.stage.ambientPath = ""
		a.stage.ambientBmp = nil
		if a.State.Settings.ReduceTransparency {
			p.FillGradient(r, myui.LinearGradient{
				Angle: 138,
				From:  myui.Hex("#13283B"),
				To:    myui.Hex("#1A152C"),
			}, 0)
			return
		}
		if bmp := getWelcomeAmbientBitmap(); bmp != nil {
			p.Image(bmp, r, myui.FillBox)
			return
		}
		p.FillGradient(r, myui.LinearGradient{
			Angle: 145,
			From:  myui.Hex("#1C2536"),
			To:    myui.Hex("#11141E"),
		}, 0)
	case app.BgDarkroom:
		// Vignetted Studio Matte (#282C35 center-top -> #191B22 outer studio shadow)
		p.FillGradient(r, myui.LinearGradient{
			Angle: 165,
			From:  myui.Hex("#282C35"),
			To:    myui.Hex("#181A21"),
		}, 0)
	}
}

func (a *AppUI) drawInBoundsAlphaGrid(p *myui.Painter, dst myui.Rect) {
	if p.Accelerated() {
		ensureAlphaGridShader()
		if a.stage.gridVals == nil {
			a.stage.gridVals = alphaGridShader.NewValues()
		}
		a.stage.gridVals.
			Float(uAlphaGridCell, 10.0).
			Float(uAlphaGridLight, 0.0)
		alphaGridShader.Draw(p, dst, shader.Options{Values: a.stage.gridVals})
		return
	}
	c0 := myui.Hex("#22252D")
	c1 := myui.Hex("#2E323D")
	p.Fill(dst, c0, 0)
	p.Clip(dst, 0, func() {
		const cell = float32(12)
		maxCols := min(int(math.Ceil(float64(dst.W/cell))), 160)
		maxRows := min(int(math.Ceil(float64(dst.H/cell))), 160)
		for ry := 0; ry < maxRows; ry++ {
			for rx := (ry & 1); rx < maxCols; rx += 2 {
				p.Fill(myui.Rect{
					X: dst.X + float32(rx)*cell,
					Y: dst.Y + float32(ry)*cell,
					W: cell,
					H: cell,
				}, c1, 0)
			}
		}
	})
}

// buildStage renders the darkroom stage (respecting Safe Stage Inset in Fit mode and full-bleed
// refraction roaming in Zoom > Fit mode), welcome drop zone, floating annotation bar, filmstrip,
// corner minimap, and bottom navigation / Quick Edit dial dock.
func (a *AppUI) buildStage(c *myui.Context, stageW, stageH float32) (imgW, imgH float32, insets app.SafeInsets, topHovered, roaming bool) {
	st := a.State
	insets = st.ActiveInsets()
	st.StageW = stageW
	st.StageH = stageH

	entryState, asset, loadErr := st.CurrentAsset()
	if asset != nil {
		imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
		if entryState == cache.StateReady && asset.Thumb != nil && a.thumbStore != nil {
			a.thumbStore.Seed(asset.Path, asset.Thumb)
		}
		roaming = st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	}

	curPath := st.Playlist.Current()
	if curPath != a.stage.displayedID {
		a.stage.displayedID = curPath
		a.stage.drawnFrames = 0
	}

	stage := myui.Box(c.Key("stage-root")).
		Grow(1).FillHeight().Clip()

	// Smoothly animate Safe Stage insets across Inspect / QuickEdit / Annotate / Filmstrip / PureCanvas
	insetsAnim := myui.Animation{Duration: 160 * time.Millisecond, Ease: myui.EaseOut}
	insets = app.SafeInsets{
		Top:    stage.AnimateTo("inset-top", insets.Top, insetsAnim),
		Bottom: stage.AnimateTo("inset-bottom", insets.Bottom, insetsAnim),
		Left:   stage.AnimateTo("inset-left", insets.Left, insetsAnim),
		Right:  stage.AnimateTo("inset-right", insets.Right, insetsAnim),
	}
	if asset != nil {
		roaming = st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	}

	// Fallback stage-wide wheel/pinch zoom so scrolling over any stage overlay (Crop handles, Split curtain, etc.)
	// zooms smoothly around the cursor even when sibling overlays sit above stage-canvas.
	stage.HandleInput(func(ev myui.InputEvent) bool {
		if !st.HasImage() || imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputZoom:
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			// Touchpad two-finger scroll: pans when zoomed; in Fit it never zooms (pinch to zoom).
			if st.Viewport.FitMode {
				return true
			}
			st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
			return true
		}
		return false
	})

	// Drag-and-drop image files directly onto the stage.
	if files := stage.DroppedFiles(); len(files) > 0 {
		a.requestOpenTargets(files)
	}
	a.stage.dragOver = stage.FileDragOver()
	if a.stage.dragOver {
		stage.Border(2, ColorAccentCyan)
	}

	stage.Children(func() {
		// 1. Canvas surface (image presentation + wheel/pinch/pan + crop/split/annotation overlays)
		a.buildCanvasSurface(c, stageW, stageH, imgW, imgH, insets, entryState, asset, loadErr, roaming)

		// 2. Top floating chrome (filename pill + back button + action pill + drag strip)
		topHovered = a.buildTopBar(c, stageW, imgW, imgH, insets)

		// 3. Bottom floating folder thumbnail filmstrip (when >1 image in Inspect mode)
		a.buildFilmstrip(c, stageW, imgW, imgH, insets)

		// 4. Bottom dock (Inspect pill, Quick Edit dock, Dedicated Annotate tool dock, or Pure Canvas exit)
		pureBottomHot := false
		if st.PureCanvas {
			if _, py, ok := stage.PointerPosition(); ok && py >= stageH-76 {
				pureBottomHot = true
			}
		}
		a.buildBottomDock(c, stageW, stageH, imgW, imgH, insets, pureBottomHot)
	})

	// 6. Right-click Liquid Glass Context Menu anchored anywhere on the stage
	a.buildStageContextMenu(c, stage, stageW, stageH, imgW, imgH, insets)

	// After at least 1 painted frame of a static raster-only bitmap, release CPU pixel buffers cleanly on main thread.
	// Hybrid SVG assets retain their fallback bitmap until needed for Quick Edit shader grading or >4096px zoom.
	if asset != nil && asset.Bitmap != nil && asset.SVG == nil {
		if a.stage.drawnFrames >= 1 {
			asset.MarkDisplayed()
		}
		a.stage.drawnFrames++
	}

	return imgW, imgH, insets, topHovered, roaming
}

func (a *AppUI) buildCanvasSurface(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	entryState cache.EntryState,
	asset *decoder.Asset,
	loadErr error,
	roaming bool,
) {
	st := a.State
	if !st.HasImage() {
		a.buildEmptyState(c)
		return
	}

	if asset == nil && (entryState == cache.StateLoading || entryState == cache.StateEmpty) {
		curPath := st.Playlist.Current()
		if curPath != a.stage.loadingPath {
			a.stage.loadingPath = curPath
			a.stage.loadingSince = time.Now()
		}
		// 1. Instant 0ms visual arrival from already-cached filmstrip thumbnail while full image finishes decoding!
		if curPath != "" && a.thumbStore != nil {
			if thumbBmp := a.thumbStore.PeekBitmap(curPath); thumbBmp != nil {
				tw, th := thumbBmp.Size()
				if tw > 0 && th > 0 {
					disp := st.Viewport.DisplayRect(stageW, stageH, float32(tw), float32(th), insets)
					myui.Box(c.Key("stage-loading-thumb")).Absolute().Fill().DragWindow().Draw(func(p *myui.Painter, r myui.Rect) {
						dst := myui.Rect{X: r.X + disp.X, Y: r.Y + disp.Y, W: disp.W, H: disp.H}
						p.Image(thumbBmp, dst, myui.FillBox)
					})
					return
				}
			}
		}
		// 2. Suppress spinner flash for fast (<90ms) cold decodes so switching feels seamless.
		if time.Since(a.stage.loadingSince) < 90*time.Millisecond {
			myui.Box(c.Key("stage-loading-quiet")).Absolute().Fill().DragWindow().Draw(func(p *myui.Painter, _ myui.Rect) {
				p.After(95 * time.Millisecond)
			})
			return
		}
		myui.Column(c.Key("stage-loading")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Spinner(c)
			myui.Text(c, a.tr().DecodingImage).FontSize(12.5).TextColor(ColorTextSecondary)
		})
		return
	}
	a.stage.loadingPath = ""

	if entryState == cache.StateError || asset == nil {
		tr := a.tr()
		msg := tr.DecodeFailed
		if loadErr != nil {
			msg = loadErr.Error()
		}
		myui.Column(c.Key("stage-error")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Text(c, tr.DecodeFailed).FontSize(15).Bold().TextColor(ColorTextPrimary)
			myui.Text(c, msg).FontSize(12).TextColor(ColorTextMuted)
			openBtn := myui.Box(c.Key("err-open-btn")).
				Margin(8, 0, 0, 0).Height(34).Padding(0, 16).Center().
				Cursor(myui.CursorPointer)
			a.styleStagePill(openBtn, 17, false, openBtn.Hovered(), false)
			openBtn.Children(func() {
				myui.Text(c, tr.ChooseAnother).FontSize(12.5).TextColor(ColorTextPrimary)
			})
			if openBtn.Clicked() {
				a.openFilePicker()
			}
		})
		return
	}

	dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)

	// Interactive full-stage viewport canvas (supports zoom & pan across Inspect, QuickEdit, and Annotate!)
	canvas := myui.Box(c.Key("stage-canvas")).Absolute().Fill()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()
	canPan := !st.Viewport.FitMode && (st.Mode == app.ModeInspect || spaceHeld || (st.Mode == app.ModeAnnotate && a.annotateUI.Tool == 0))
	if a.stage.panning {
		canvas.Cursor(myui.CursorGrabbing)
	} else if canPan {
		canvas.Cursor(myui.CursorGrab)
	}

	canvas.HandleInput(func(ev myui.InputEvent) bool {
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputZoom:
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			// In QuickEdit & Annotate workspaces, mouse wheel ALWAYS zooms smoothly around cursor!
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if !st.Viewport.FitMode {
				st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
				return true
			}
			return true // touchpad two-finger scroll never zooms in Fit (pinch zooms)
		case myui.InputPointerDown:
			if ev.Button == 0 && ev.Clicks >= 2 && (st.Mode == app.ModeInspect || st.Mode == app.ModeAnnotate) {
				a.stage.panning = false
				st.Viewport.ToggleFitOrActual(ev.X, ev.Y, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if (ev.Button == 0 && !st.Viewport.FitMode && (st.Mode == app.ModeInspect || spaceHeld || st.Mode == app.ModeAnnotate)) || ev.Button == 2 {
				a.stage.panning = true
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				return true
			}
		case myui.InputPointerMove:
			if a.stage.panning {
				if ev.Button < 0 {
					a.stage.panning = false
					return false
				}
				dx := ev.X - a.stage.lastX
				dy := ev.Y - a.stage.lastY
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				st.Viewport.Pan(dx, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
		case myui.InputPointerUp:
			if a.stage.panning {
				a.stage.panning = false
				return true
			}
		}
		return false
	})

	showAlphaGrid := st.Settings.ShowAlphaGrid && (asset.HasAlpha || asset.Format == decoder.FormatSVG)
	canvas.Draw(func(p *myui.Painter, r myui.Rect) {
		dpiScale := max(p.Scale(), 1.0)
		if st.Viewport.SyncDeviceScale(dpiScale) {
			p.After(0)
		}
		dst := myui.Rect{
			X: r.X + dispRect.X,
			Y: r.Y + dispRect.Y,
			W: dispRect.W,
			H: dispRect.H,
		}
		// Snap resting stage destination rectangle to exact physical device pixels so 1:1 and Fit
		// views (especially odd-dimensioned photos) never straddle half-texels on HiDPI displays.
		if !a.stage.panning && !a.zoom.scrubbing && !a.zoom.dialDragging {
			px0 := float32(math.Round(float64(dst.X * dpiScale)))
			py0 := float32(math.Round(float64(dst.Y * dpiScale)))
			pw := max(float32(math.Round(float64(dst.W*dpiScale))), 1)
			ph := max(float32(math.Round(float64(dst.H*dpiScale))), 1)
			dst = myui.Rect{
				X: px0 / dpiScale,
				Y: py0 / dpiScale,
				W: pw / dpiScale,
				H: ph / dpiScale,
			}
		}

		if !roaming && !st.PureCanvas {
			p.Shadow(dst, 2, 0, 12, 32, 0, ColorPhotoShadow)
		}

		if showAlphaGrid {
			a.drawInBoundsAlphaGrid(p, dst)
		}

		frameRim := myui.RGBA(255, 255, 255, 0.08)

		drawContent := func() {
			// For unmodified SVGs in Inspect/Annotate within MyGo's 4096px vector atlas cap,
			// render true resolution-independent vector geometry; otherwise grade/render via GPU Bitmap!
			if asset.SVG != nil && !a.Recipe.IsModified() && !a.grader.ShowClip && st.Viewport.Rotation90 == 0 && (dst.W*dpiScale > 4080 || dst.H*dpiScale > 4080) {
				used := false
				p.Clip(dst, 0, func() { used = asset.DrawVectorRegion(p, dst, r) })
				if used {
					if !roaming && !st.PureCanvas {
						p.Stroke(dst, frameRim, 0, 1)
					}
					return
				}
			}
			preferLiveVectorSVG := asset.SVG != nil &&
				st.Mode != app.ModeQuickEdit &&
				!a.Recipe.IsModified() &&
				dst.W*dpiScale <= 4080 &&
				dst.H*dpiScale <= 4080

			if !preferLiveVectorSVG && a.drawImageHook != nil && asset.Bitmap != nil {
				a.drawImageHook(p, r, dst, asset)
				if !roaming && !st.PureCanvas {
					p.Stroke(dst, frameRim, 0, 1)
				}
				return
			}

			cx := dst.X + dst.W/2
			cy := dst.Y + dst.H/2
			unrotW, unrotH := dst.W, dst.H
			if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
				unrotW, unrotH = dst.H, dst.W
			}
			unrotRect := myui.Rect{
				X: cx - unrotW/2,
				Y: cy - unrotH/2,
				W: unrotW,
				H: unrotH,
			}

			paintAsset := func() {
				if asset.SVG != nil && unrotW*dpiScale <= 4080 && unrotH*dpiScale <= 4080 {
					p.Image(asset.SVG, unrotRect, myui.FillBox)
				} else if asset.Bitmap != nil {
					p.Image(asset.Bitmap, unrotRect, myui.FillBox)
				} else if asset.SVG != nil {
					p.Image(asset.SVG, unrotRect, myui.FillBox)
				}
			}

			if st.Viewport.Rotation90 != 0 {
				p.Transform(myui.Rotation(float32(st.Viewport.Rotation90)), cx, cy, paintAsset)
			} else {
				paintAsset()
			}
			if !roaming && !st.PureCanvas {
				p.Stroke(dst, frameRim, 0, 1)
			}
		}

		drawContent()
	})

	if asset.AnimDecoder != nil {
		if player := asset.EnsurePlayer(); player != nil {
			canvas.Children(func() {
				unrotW, unrotH := dispRect.W, dispRect.H
				if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
					unrotW, unrotH = dispRect.H, dispRect.W
				}
				cx := dispRect.X + dispRect.W/2
				cy := dispRect.Y + dispRect.H/2
				vid := myui.Video(c.Key("stage-anim-video"), player).
					Absolute().
					Left(cx-unrotW/2).Top(cy-unrotH/2).
					Size(unrotW, unrotH).
					Fit(myui.FillBox).
					PassThrough()
				if st.Viewport.Rotation90 != 0 {
					vid.Rotate(float32(st.Viewport.Rotation90))
				}
			})
		}
	}

	if a.buildStageOverlay != nil {
		a.buildStageOverlay(c, stageW, stageH, dispRect, asset)
	}

	a.buildZoomMinimap(c, stageW, stageH, imgW, imgH, insets, dispRect, asset)
}

func (a *AppUI) buildEmptyState(c *myui.Context) {
	st := a.State
	tr := a.tr()

	compact := st.StageW < 520
	pillH := float32(42) // shared diameter for both the hero capsule and the 2 circular icon buttons
	outerPad := float32(6)
	innerGap := float32(6)
	heroMinW := float32(180)
	heroPadX := float32(28)
	heroIco := float32(18)
	heroFont := float32(14.5)
	circleIco := float32(17)

	if compact {
		pillH = 36
		outerPad = 5
		innerGap = 5
		heroMinW = 136
		heroPadX = 20
		heroIco = 16
		heroFont = 13.5
		circleIco = 15
	}

	barH := pillH + outerPad*2
	barRadius := barH * 0.5
	pillRadius := pillH * 0.5
	useTextShadow := !st.Settings.ReduceTransparency

	// Asymmetric Centered Nested-Capsule Welcome Bar:
	// [       🖼 打开图片       ]  ( 📁 )  ( 📋 )
	empty := myui.Column(c.Key("empty-darkroom")).
		Fill().Center().Padding(44, 24, 32, 24).
		DragWindow()

	empty.Children(func() {
		bar := myui.Row(c.Key("welcome-glass-actions")).
			Height(barH).
			Padding(outerPad).
			Gap(innerGap).
			AlignItems(myui.Center).
			Justify(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 150 * time.Millisecond,
				Enter:    &myui.Motion{Y: 8},
			})
		a.styleStagePill(bar, barRadius, false, false, false)
		if st.BgStyle == app.BgAmbient && !st.Settings.ReduceTransparency {
			bar.Shadow(0, 14, 44, 0, myui.RGBA(44, 168, 248, 0.22))
		}

		bar.Children(func() {
			// 1. Primary Hero Nested Capsule: 打开图片
			hero := myui.Row(c.Key("welcome-open-btn")).
				Height(pillH).
				MinWidth(heroMinW).
				Padding(0, heroPadX).
				Gap(9).
				AlignItems(myui.Center).
				Justify(myui.Center).
				Shrink(0).
				Radius(pillRadius).
				Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Tooltip(a.tipSC(tr.OpenImageAction+" ("+cmdKeySymbol()+"O)", app.ShortcutOpenImage)).
				Label(tr.WelcomeOpenBtn)

			heroHov := hero.Hovered()
			heroBg := myui.RGBA(56, 189, 248, 0.15)
			heroBorder := myui.RGBA(125, 211, 252, 0.34)
			if st.BgStyle == app.BgAmbient && !st.Settings.ReduceTransparency {
				heroBg = myui.RGBA(56, 189, 248, 0.19)
				heroBorder = myui.RGBA(147, 220, 254, 0.44)
			}
			heroIcoCol := ColorAccentBright
			heroTxtCol := ColorTextPrimary
			if st.Settings.IncreaseContrast {
				heroBorder = myui.RGBA(125, 211, 252, 0.55)
			}
			if heroHov {
				heroBg = myui.RGBA(56, 189, 248, 0.24)
				heroBorder = myui.RGBA(186, 230, 253, 0.56)
				heroIcoCol = myui.Hex("#E0F2FE")
				heroTxtCol = myui.Hex("#FFFFFF")
			}
			hero.Background(heroBg).Border(1, heroBorder)
			hero.Children(func() {
				myui.Icon(c, IconImageFrame).Size(heroIco, heroIco).TextColor(heroIcoCol).Shrink(0)
				txt := myui.Text(c, tr.WelcomeOpenBtn).
					FontSize(heroFont).
					FontWeight(600).
					TextColor(heroTxtCol).
					NoWrap().
					Shrink(0)
				if useTextShadow {
					txt.TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, 0.34))
				}
			})
			if hero.Clicked() {
				a.openFilePicker()
			}

			// 2. Secondary Circular Nested Capsules (icon-only, exact same diameter pillH)
			circleBtn := func(key string, ico *myui.SVG, label, tip string, onClick func()) {
				btn := myui.Box(c.Key(key)).
					Size(pillH, pillH).
					Center().
					Shrink(0).
					Radius(pillRadius).
					Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Tooltip(tip).
					Label(label)

				hov := btn.Hovered()
				bg := myui.RGBA(255, 255, 255, 0.065)
				border := myui.RGBA(255, 255, 255, 0.12)
				icoCol := ColorTextSecondary
				if st.Settings.IncreaseContrast {
					border = myui.RGBA(255, 255, 255, 0.28)
					icoCol = ColorTextPrimary
				}
				if hov {
					bg = myui.RGBA(255, 255, 255, 0.14)
					border = myui.RGBA(125, 211, 252, 0.40)
					icoCol = ColorAccentBright
				}
				btn.Background(bg).Border(1, border)

				btn.Children(func() {
					myui.Icon(c, ico).Size(circleIco, circleIco).TextColor(icoCol).Shrink(0)
				})

				if btn.Clicked() && onClick != nil {
					onClick()
				}
			}

			circleBtn("welcome-folder-btn", IconFolder, tr.OpenFolderBtn, tr.OpenFolderBtn, func() {
				a.openFolderPicker()
			})
			circleBtn("welcome-paste-btn", IconPaste, tr.PasteBtn, a.tipSC(tr.PasteTip, app.ShortcutPasteImage), func() {
				a.pasteFromClipboard(c)
			})
		})
	})
}

// FormatFileSize formats byte counts cleanly (e.g. "3.8 MB", "420 KB").
func FormatFileSize(n int64) string {
	switch {
	case n >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
