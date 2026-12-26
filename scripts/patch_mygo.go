//go:build ignore

// patch_mygo materializes a lightweight, content-addressed patched copy of
// github.com/egoist/mygo inside the OS user cache directory from
// patches/mygo-hdr.patch and writes build/go.hdr.mod for `go build -modfile`.
// Neither third_party/ sources nor workspace intermediate trees are created.
package main

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type modInfo struct {
	Version string
	Dir     string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "patch_mygo: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	patchBytes, err := os.ReadFile("patches/mygo-hdr.patch")
	if err != nil {
		return err
	}
	goModBytes, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	goSumBytes, err := os.ReadFile("go.sum")
	if err != nil {
		return err
	}

	mod, err := resolveMyGoModule()
	if err != nil {
		return err
	}

	sum := sha256.New()
	sum.Write([]byte(mod.Version + "\n"))
	sum.Write([]byte("d3d11-flate-v2\n"))
	sum.Write(patchBytes)
	if selfBytes, err := os.ReadFile("scripts/patch_mygo.go"); err == nil {
		sum.Write(selfBytes)
	}
	digest := hex.EncodeToString(sum.Sum(nil))[:16]

	cacheBase, err := os.UserCacheDir()
	if err != nil || cacheBase == "" {
		cacheBase = os.TempDir()
	}
	targetDir := filepath.Join(cacheBase, "aicsiy-build", fmt.Sprintf("mygo-%s-%s", mod.Version, digest))
	stampFile := filepath.Join(targetDir, ".patched-ok")

	if _, err := os.Stat(stampFile); err != nil {
		_ = os.RemoveAll(targetDir)
		if err := copyMinimalModule(mod.Dir, targetDir); err != nil {
			_ = os.RemoveAll(targetDir)
			return err
		}
		if err := applyUnifiedDiff(targetDir, string(patchBytes)); err != nil {
			_ = os.RemoveAll(targetDir)
			return err
		}
		if err := compressD3D11Shaders(targetDir); err != nil {
			_ = os.RemoveAll(targetDir)
			return err
		}
		if err := os.WriteFile(stampFile, []byte(digest+"\n"), 0o644); err != nil {
			return err
		}
	}

	if err := os.MkdirAll("build", 0o755); err != nil {
		return err
	}
	modFile := filepath.Join("build", "go.hdr.mod")
	sumFile := filepath.Join("build", "go.hdr.sum")

	patchedMod := strings.TrimRight(string(goModBytes), "\r\n") +
		fmt.Sprintf("\n\nreplace github.com/egoist/mygo => %q\n", filepath.ToSlash(targetDir))
	if err := os.WriteFile(modFile, []byte(patchedMod), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(sumFile, goSumBytes, 0o644); err != nil {
		return err
	}
	fmt.Println(modFile)
	return nil
}

func resolveMyGoModule() (modInfo, error) {
	out, err := exec.Command("go", "list", "-m", "-json", "github.com/egoist/mygo").Output()
	if err == nil {
		var m modInfo
		if json.Unmarshal(out, &m) == nil && m.Dir != "" {
			return m, nil
		}
	}
	out, err = exec.Command("go", "mod", "download", "-json", "github.com/egoist/mygo").Output()
	if err != nil {
		return modInfo{}, fmt.Errorf("download mygo module: %w", err)
	}
	var m modInfo
	if err := json.Unmarshal(out, &m); err != nil || m.Dir == "" {
		return modInfo{}, fmt.Errorf("locate mygo module dir: %v", err)
	}
	return m, nil
}

var skippedTopDirs = map[string]bool{
	".git":     true,
	".github":  true,
	"website":  true,
	"docs":     true,
	"examples": true,
	"cmd":      true,
	"testdata": true,
}

func copyMinimalModule(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstRoot, 0o755)
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if skippedTopDirs[parts[0]] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dstRoot, rel), 0o755)
		}
		name := d.Name()
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dstRoot, rel), data, 0o644)
	})
}

func applyUnifiedDiff(root, diff string) error {
	diff = strings.ReplaceAll(diff, "\r\n", "\n")
	lines := strings.Split(diff, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	for i := 0; i < len(lines); {
		if !strings.HasPrefix(lines[i], "--- ") {
			i++
			continue
		}
		if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
			return fmt.Errorf("malformed diff header at line %d", i+1)
		}
		oldHeader := strings.TrimSpace(strings.TrimPrefix(lines[i], "--- "))
		newHeader := strings.TrimSpace(strings.TrimPrefix(lines[i+1], "+++ "))
		i += 2

		relPath := strings.TrimPrefix(newHeader, "b/")
		targetPath := filepath.Join(root, filepath.FromSlash(relPath))

		var srcLines []string
		if oldHeader != "/dev/null" {
			raw, err := os.ReadFile(targetPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", relPath, err)
			}
			norm := strings.ReplaceAll(string(raw), "\r\n", "\n")
			srcLines = strings.Split(norm, "\n")
			if len(srcLines) > 0 && srcLines[len(srcLines)-1] == "" {
				srcLines = srcLines[:len(srcLines)-1]
			}
		}

		var out []string
		srcPos := 0

		for i < len(lines) && strings.HasPrefix(lines[i], "@@ ") {
			oldStart, err := parseHunkOldStart(lines[i])
			if err != nil {
				return fmt.Errorf("%s: %w", relPath, err)
			}
			i++
			targetIdx := 0
			if oldStart > 0 {
				targetIdx = oldStart - 1
			}
			if targetIdx < srcPos || targetIdx > len(srcLines) {
				return fmt.Errorf("%s: hunk start %d out of range (pos=%d len=%d)", relPath, oldStart, srcPos, len(srcLines))
			}
			out = append(out, srcLines[srcPos:targetIdx]...)
			srcPos = targetIdx

			for i < len(lines) && !strings.HasPrefix(lines[i], "@@ ") && !strings.HasPrefix(lines[i], "--- ") {
				hl := lines[i]
				i++
				if hl == `\ No newline at end of file` {
					continue
				}
				if len(hl) == 0 {
					hl = " "
				}
				switch hl[0] {
				case ' ':
					want := hl[1:]
					if srcPos >= len(srcLines) || srcLines[srcPos] != want {
						got := "<eof>"
						if srcPos < len(srcLines) {
							got = srcLines[srcPos]
						}
						return fmt.Errorf("%s: context mismatch at src line %d: got %q, want %q", relPath, srcPos+1, got, want)
					}
					out = append(out, want)
					srcPos++
				case '-':
					want := hl[1:]
					if srcPos >= len(srcLines) || srcLines[srcPos] != want {
						got := "<eof>"
						if srcPos < len(srcLines) {
							got = srcLines[srcPos]
						}
						return fmt.Errorf("%s: delete mismatch at src line %d: got %q, want %q", relPath, srcPos+1, got, want)
					}
					srcPos++
				case '+':
					out = append(out, hl[1:])
				default:
					return fmt.Errorf("%s: unexpected diff line %q", relPath, hl)
				}
			}
		}
		out = append(out, srcLines[srcPos:]...)
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		content := strings.Join(out, "\n") + "\n"
		if err := os.WriteFile(targetPath, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func parseHunkOldStart(hdr string) (int, error) {
	// Format: @@ -oldStart[,oldCount] +newStart[,newCount] @@ ...
	rest := strings.TrimPrefix(hdr, "@@ -")
	if rest == hdr {
		return 0, errors.New("invalid hunk header: " + hdr)
	}
	space := strings.IndexByte(rest, ' ')
	if space < 0 {
		return 0, errors.New("invalid hunk header: " + hdr)
	}
	oldSpec := rest[:space]
	if comma := strings.IndexByte(oldSpec, ','); comma >= 0 {
		oldSpec = oldSpec[:comma]
	}
	return strconv.Atoi(oldSpec)
}

type d3d11ClassEntry struct {
	classes uint32
	vsName  string
	psName  string
}

// compressD3D11Shaders rewrites internal/gpu/d3d11/shaders.go in targetDir so
// all precompiled DXBC byte slices are stored in a single DEFLATE stream and
// lazily inflated once on first GPU shader load.
func compressD3D11Shaders(targetDir string) error {
	shadersPath := filepath.Join(targetDir, "internal", "gpu", "d3d11", "shaders.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, shadersPath, nil, 0)
	if err != nil {
		return fmt.Errorf("parse d3d11/shaders.go: %w", err)
	}

	var shaderSum string
	blobs := make(map[string][]byte)
	var classes []d3d11ClassEntry

	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			name := vs.Names[0].Name
			val := vs.Values[0]

			if gd.Tok == token.CONST && name == "shaderSum" {
				bl, ok := val.(*ast.BasicLit)
				if !ok || bl.Kind != token.STRING {
					return errors.New("d3d11/shaders.go: unexpected shaderSum literal")
				}
				s, err := strconv.Unquote(bl.Value)
				if err != nil {
					return fmt.Errorf("d3d11/shaders.go: unquote shaderSum: %w", err)
				}
				shaderSum = s
				continue
			}

			if gd.Tok != token.VAR {
				continue
			}
			cl, ok := val.(*ast.CompositeLit)
			if !ok {
				continue
			}

			if name == "classShaders" {
				for _, elt := range cl.Elts {
					item, ok := elt.(*ast.CompositeLit)
					if !ok || len(item.Elts) != 3 {
						return errors.New("d3d11/shaders.go: unexpected classShaders entry")
					}
					maskLit, ok := item.Elts[0].(*ast.BasicLit)
					if !ok {
						return errors.New("d3d11/shaders.go: unexpected classShaders mask")
					}
					mask, err := strconv.ParseUint(maskLit.Value, 0, 32)
					if err != nil {
						return fmt.Errorf("d3d11/shaders.go: parse classShaders mask: %w", err)
					}
					vsIdent, ok1 := item.Elts[1].(*ast.Ident)
					psIdent, ok2 := item.Elts[2].(*ast.Ident)
					if !ok1 || !ok2 {
						return errors.New("d3d11/shaders.go: unexpected classShaders shader identifier")
					}
					classes = append(classes, d3d11ClassEntry{
						classes: uint32(mask),
						vsName:  vsIdent.Name,
						psName:  psIdent.Name,
					})
				}
				continue
			}

			if isByteSliceType(cl.Type) {
				b := make([]byte, 0, len(cl.Elts))
				for _, elt := range cl.Elts {
					bl, ok := elt.(*ast.BasicLit)
					if !ok {
						return fmt.Errorf("d3d11/shaders.go: non-literal byte in %s", name)
					}
					v, err := strconv.ParseUint(bl.Value, 0, 8)
					if err != nil {
						return fmt.Errorf("d3d11/shaders.go: parse byte in %s: %w", name, err)
					}
					b = append(b, byte(v))
				}
				blobs[name] = b
			}
		}
	}

	if shaderSum == "" {
		return errors.New("d3d11/shaders.go: shaderSum not found")
	}
	coreNames := []string{"vertexShader", "pixelShader", "passVertexShader", "downShader", "blurShader"}
	orderedNames := make([]string, 0, len(coreNames)+2*len(classes))
	orderedNames = append(orderedNames, coreNames...)
	for _, c := range classes {
		orderedNames = append(orderedNames, c.vsName, c.psName)
	}

	var raw bytes.Buffer
	spans := make([][2]int, len(orderedNames))
	for i, name := range orderedNames {
		data, ok := blobs[name]
		if !ok || len(data) == 0 {
			return fmt.Errorf("d3d11/shaders.go: missing shader blob %s", name)
		}
		spans[i] = [2]int{raw.Len(), len(data)}
		raw.Write(data)
	}

	var compressed bytes.Buffer
	fw, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		return fmt.Errorf("compress d3d11 shaders: %w", err)
	}
	if _, err := fw.Write(raw.Bytes()); err != nil {
		return fmt.Errorf("compress d3d11 shaders: %w", err)
	}
	if err := fw.Close(); err != nil {
		return fmt.Errorf("compress d3d11 shaders: %w", err)
	}

	// Verify round-trip integrity before writing patched shaders.go.
	fr := flate.NewReader(bytes.NewReader(compressed.Bytes()))
	inflated, err := io.ReadAll(fr)
	_ = fr.Close()
	if err != nil || !bytes.Equal(inflated, raw.Bytes()) {
		return errors.New("compress d3d11 shaders: round-trip verification failed")
	}

	var out strings.Builder
	out.WriteString("// Code generated by patch_mygo.go (DEFLATE-compressed DXBC); DO NOT EDIT.\n\n")
	out.WriteString("//go:build windows\n\n")
	out.WriteString("package d3d11\n\n")
	out.WriteString("import (\n\t\"compress/flate\"\n\t\"io\"\n\t\"strings\"\n\t\"sync\"\n)\n\n")
	fmt.Fprintf(&out, "const shaderSum = %q\n\n", shaderSum)

	out.WriteString("var classShaders = []classShader{\n")
	for _, c := range classes {
		fmt.Fprintf(&out, "\t{classes: %d},\n", c.classes)
	}
	out.WriteString("}\n\n")

	fmt.Fprintf(&out, "var shaderSpans = [%d][2]int{\n", len(spans))
	for _, sp := range spans {
		fmt.Fprintf(&out, "\t{%d, %d},\n", sp[0], sp[1])
	}
	out.WriteString("}\n\n")

	out.WriteString("const compressedShaders = \"")
	const hexDigits = "0123456789abcdef"
	cb := compressed.Bytes()
	out.Grow(len(cb) * 4)
	for _, b := range cb {
		out.WriteString("\\x")
		out.WriteByte(hexDigits[b>>4])
		out.WriteByte(hexDigits[b&0x0f])
	}
	out.WriteString("\"\n\n")

	out.WriteString(`var (
	inflatedMu   sync.Mutex
	inflatedData []byte
)

func inflatedDXBC() []byte {
	inflatedMu.Lock()
	defer inflatedMu.Unlock()
	if inflatedData == nil {
		r := flate.NewReader(strings.NewReader(compressedShaders))
		b, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			panic("d3d11: inflate shaders: " + err.Error())
		}
		inflatedData = b
	}
	return inflatedData
}

func releaseInflatedDXBC() {
	inflatedMu.Lock()
	inflatedData = nil
	inflatedMu.Unlock()
}

func shaderSpanBytes(i int) []byte {
	inflatedMu.Lock()
	if inflatedData == nil {
		r := flate.NewReader(strings.NewReader(compressedShaders))
		b, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			inflatedMu.Unlock()
			panic("d3d11: inflate shaders: " + err.Error())
		}
		inflatedData = b
	}
	off, n := shaderSpans[i][0], shaderSpans[i][1]
	cp := make([]byte, n)
	copy(cp, inflatedData[off:off+n])
	inflatedMu.Unlock()
	return cp
}

func coreStartupShaderCode() shaders {
	return shaders{
		vs:     shaderSpanBytes(0),
		passVS: shaderSpanBytes(2),
		down:   shaderSpanBytes(3),
		blur:   shaderSpanBytes(4),
	}
}

func generalPSCode() []byte {
	return shaderSpanBytes(1)
}

func coreShaderCode() shaders {
	return shaders{
		vs:     shaderSpanBytes(0),
		ps:     shaderSpanBytes(1),
		passVS: shaderSpanBytes(2),
		down:   shaderSpanBytes(3),
		blur:   shaderSpanBytes(4),
	}
}

func classShaderCode(idx int) (vs, ps []byte) {
	return shaderSpanBytes(5 + 2*idx), shaderSpanBytes(5 + 2*idx + 1)
}
`)

	return os.WriteFile(shadersPath, []byte(out.String()), 0o644)
}

func isByteSliceType(expr ast.Expr) bool {
	at, ok := expr.(*ast.ArrayType)
	if !ok || at.Len != nil {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	return ok && id.Name == "byte"
}
