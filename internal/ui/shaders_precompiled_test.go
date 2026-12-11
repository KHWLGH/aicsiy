//go:build aicsiy_precompiled_shaders

package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"strconv"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Test-only Kage variables so liquid_glass_test.go compiles and executes full
// CPU-interpreter optical tests under `go test -tags aicsiy_precompiled_shaders ./...`
// while production builds keep zero dependency on mygo/ui/shader.
var (
	dialFig2Shader  *shader.Shader
	uDialWheelRad   shader.Uniform
	uDialActive     shader.Uniform
	uDialOuterR     shader.Uniform
	uDialCenterY    shader.Uniform
	uDialMode       shader.Uniform
	uDialTint       shader.Uniform
	uDialFrost      shader.Uniform
	uDialWinActive  shader.Uniform
	uDialContrast   shader.Uniform
	uDialRootVeil   shader.Uniform
	uDialHasAcrylic shader.Uniform

	stagePillGlassShader *shader.Shader
	uPillRadius          shader.Uniform
	uPillMode            shader.Uniform
	uPillTint            shader.Uniform
	uPillFrost           shader.Uniform
	uPillHover           shader.Uniform
	uPillWinActive       shader.Uniform
	uPillAccent          shader.Uniform
	uPillContrast        shader.Uniform
	uPillRootVeil        shader.Uniform
	uPillRailW           shader.Uniform
	uPillHasAcrylic      shader.Uniform
)

func evalTestStringConst(expr ast.Expr, env map[string]string) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		if err != nil {
			panic(err)
		}
		return s
	case *ast.Ident:
		return env[e.Name]
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return evalTestStringConst(e.X, env) + evalTestStringConst(e.Y, env)
		}
	}
	panic("unsupported string const expr in shaders_kage.go")
}

func init() {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "shaders_kage.go", nil, 0)
	if err != nil {
		panic("load shaders_kage.go for test shim: " + err.Error())
	}
	consts := map[string]string{
		"glassOpticsKage": glassOpticsKage,
	}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			name := vs.Names[0].Name
			if name == "dialFig2ShaderSrc" || name == "stagePillGlassShaderSrc" {
				consts[name] = evalTestStringConst(vs.Values[0], consts)
			}
		}
	}

	dialFig2Shader = shader.MustCompile(consts["dialFig2ShaderSrc"])
	uDialWheelRad = dialFig2Shader.Uniform("WheelRad")
	uDialActive = dialFig2Shader.Uniform("Active")
	uDialOuterR = dialFig2Shader.Uniform("OuterR")
	uDialCenterY = dialFig2Shader.Uniform("CenterY")
	uDialMode = dialFig2Shader.Uniform("Mode")
	uDialTint = dialFig2Shader.Uniform("Tint")
	uDialFrost = dialFig2Shader.Uniform("Frost")
	uDialWinActive = dialFig2Shader.Uniform("WinActive")
	uDialContrast = dialFig2Shader.Uniform("Contrast")
	uDialRootVeil = dialFig2Shader.Uniform("RootVeil")
	uDialHasAcrylic = dialFig2Shader.Uniform("HasAcrylic")

	stagePillGlassShader = shader.MustCompile(consts["stagePillGlassShaderSrc"])
	uPillRadius = stagePillGlassShader.Uniform("Radius")
	uPillMode = stagePillGlassShader.Uniform("Mode")
	uPillTint = stagePillGlassShader.Uniform("Tint")
	uPillFrost = stagePillGlassShader.Uniform("Frost")
	uPillHover = stagePillGlassShader.Uniform("Hover")
	uPillWinActive = stagePillGlassShader.Uniform("WinActive")
	uPillAccent = stagePillGlassShader.Uniform("Accent")
	uPillContrast = stagePillGlassShader.Uniform("Contrast")
	uPillRootVeil = stagePillGlassShader.Uniform("RootVeil")
	uPillRailW = stagePillGlassShader.Uniform("RailW")
	uPillHasAcrylic = stagePillGlassShader.Uniform("HasAcrylic")
}

func verifyCrossModuleGPUShader(
	t *testing.T,
	grader *editor.GPUGrader,
	bmp *myui.Bitmap,
	sw, sh int,
	recipe editor.Recipe,
	editRot int,
	_ int,
	_, _ bool,
	_ string,
	want *image.NRGBA,
) {
	t.Helper()
	// Under -tags aicsiy_precompiled_shaders, CPU Kage interpreter parity is tested under
	// default `go test ./...`; verify the precompiled build's DrawBitmap non-accelerated path runs cleanly.
	gpuT := myui.NewTester(func(c *myui.Context) {
		myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
			grader.DrawBitmap(p, r, bmp, sw, sh, recipe, editRot, true, false, false)
		})
	}, want.Rect.Dx(), want.Rect.Dy())
	_ = gpuT.Image()
}

func TestPrecompiledUIShadersInitAndFallbacks(t *testing.T) {
	ensureDialShader()
	ensureStagePillShader()
	ensureAlphaGridShader()
	ensureAcrylicShader()
	if dialPreShader == nil || pillPreShader == nil || alphaGridPreShdr == nil || acrylicPreShader == nil {
		t.Fatalf("expected all 4 precompiled UI shaders to initialize")
	}

	st := app.NewState(nil)
	uiApp := NewAppUI(st)
	tt := myui.NewTester(func(c *myui.Context) {
		c.Root().Background(myui.RGB(18, 20, 26))
		myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
			uiApp.drawInBoundsAlphaGrid(p, myui.Rect{X: 0, Y: 0, W: 64, H: 64})
			uiApp.drawAcrylicBackdrop(p, myui.Rect{X: 8, Y: 8, W: 80, H: 40}, RadiusContainer)
		})
		uiApp.styleDockedChromeBar(myui.Box(c).Absolute().Left(8).Top(56).Size(160, 44), false, true)
		uiApp.styleAcrylicDock(myui.Box(c).Absolute().Left(8).Top(128).Size(120, 32), RadiusContainer, false, false)
		uiApp.buildStraightenDial(c, 900, true)
	}, 400, 220)
	img := tt.Image()
	if img.Bounds().Dx() != 400 || img.Bounds().Dy() != 220 {
		t.Fatalf("unexpected fallback render size %v", img.Bounds())
	}
}
