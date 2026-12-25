package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net/url"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

var (
	iconOCRText = strokeIcon(`<path d="M2.5 5V3.5A1 1 0 0 1 3.5 2.5H5M11 2.5h1.5a1 1 0 0 1 1 1V5M13.5 11v1.5a1 1 0 0 1-1 1H11M5 13.5H3.5a1 1 0 0 1-1-1V11"/><path d="M5 6h6M8 6v5"/>`)
	iconQRCode  = strokeIcon(`<rect x="2.2" y="2.2" width="4.4" height="4.4" rx="0.6"/><rect x="9.4" y="2.2" width="4.4" height="4.4" rx="0.6"/><rect x="2.2" y="9.4" width="4.4" height="4.4" rx="0.6"/><path d="M9.4 9.4h1.6v1.6H9.4zM12.2 9.4h1.6v1.6h-1.6zM9.4 12.2h1.6v1.6H9.4zM12.2 12.2h1.6v1.6h-1.6z"/>`)
)

// Testable platform hooks (defaulting to native Wave 2A platform implementations).
var (
	ocrRecognizeFunc = platform.RecognizeImage
	qrDecodeInfoFunc = platform.DecodeQRCodeInfo
	openExternalURL  = platform.OpenExternalURL
)

type ocrQRKind uint8

const (
	ocrQRNone ocrQRKind = iota
	ocrQRModeOCR
	ocrQRModeQR
)

// OCRQRModalState holds asynchronous OCR / QR recognition results for the Fluent 2 result sheet.
type OCRQRModalState struct {
	mu      sync.Mutex
	open    bool
	kind    ocrQRKind
	loading bool
	text    string
	meta    string
	isURL   bool
	reqGen  uint64
	cancel  context.CancelFunc
}

func isSafeHTTPURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\t ") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func (a *AppUI) ocrQRModalOpen() bool {
	a.ocrQR.mu.Lock()
	open := a.ocrQR.open
	a.ocrQR.mu.Unlock()
	return open
}

func (a *AppUI) closeOCRQRModal() {
	a.ocrQR.mu.Lock()
	cancel := a.ocrQR.cancel
	a.ocrQR.cancel = nil
	a.ocrQR.open = false
	a.ocrQR.loading = false
	a.ocrQR.kind = ocrQRNone
	a.ocrQR.text = ""
	a.ocrQR.meta = ""
	a.ocrQR.isURL = false
	a.ocrQR.reqGen++
	a.ocrQR.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *AppUI) startOCR(c *myui.Context) {
	curPath := a.activeTargetPath()
	if curPath == "" {
		return
	}
	_, asset, _ := a.activeAsset()
	animFrame := captureAssetAnimFrame(asset)
	pageIdx := assetPageIndex(asset)
	tr := a.tr()
	host := a.State.Host

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.ocrQR.mu.Lock()
	prevCancel := a.ocrQR.cancel
	a.ocrQR.reqGen++
	gen := a.ocrQR.reqGen
	a.ocrQR.cancel = cancel
	a.ocrQR.loading = true
	a.ocrQR.kind = ocrQRModeOCR
	a.ocrQR.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}

	if c != nil {
		c.Toast(tr.OCRRunning)
	} else {
		a.pushToast(tr.OCRRunning)
	}

	go func() {
		defer cancel()
		var src image.Image = animFrame
		var err error
		if src == nil {
			src, _, err = decoder.DecodeSourcePage(ctx, curPath, pageIdx)
			if err != nil {
				a.finishOCRQRError(gen, fmt.Sprintf(tr.OCRFailedFmt, err.Error()), true)
				return
			}
		}
		res, err := ocrRecognizeFunc(ctx, src)
		if err != nil {
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.Is(err, platform.ErrOCRUnsupported), errors.Is(err, platform.ErrOCRNoLanguage):
				a.finishOCRQRError(gen, tr.OCRUnsupported, false)
			default:
				a.finishOCRQRError(gen, fmt.Sprintf(tr.OCRFailedFmt, err.Error()), true)
			}
			return
		}
		text := strings.TrimSpace(res.Text)
		if text == "" {
			a.finishOCRQRError(gen, tr.OCRNoText, false)
			return
		}
		a.ocrQR.mu.Lock()
		if a.ocrQR.reqGen != gen {
			a.ocrQR.mu.Unlock()
			return
		}
		a.ocrQR.loading = false
		a.ocrQR.open = true
		a.ocrQR.kind = ocrQRModeOCR
		a.ocrQR.text = text
		a.ocrQR.meta = strings.TrimSpace(res.Language)
		a.ocrQR.isURL = isSafeHTTPURL(text)
		a.ocrQR.mu.Unlock()
		if host != nil {
			host.Update(func() {})
		}
	}()
}

func (a *AppUI) startQRScan(c *myui.Context) {
	curPath := a.activeTargetPath()
	if curPath == "" {
		return
	}
	_, asset, _ := a.activeAsset()
	animFrame := captureAssetAnimFrame(asset)
	pageIdx := assetPageIndex(asset)
	tr := a.tr()
	host := a.State.Host

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.ocrQR.mu.Lock()
	prevCancel := a.ocrQR.cancel
	a.ocrQR.reqGen++
	gen := a.ocrQR.reqGen
	a.ocrQR.cancel = cancel
	a.ocrQR.loading = true
	a.ocrQR.kind = ocrQRModeQR
	a.ocrQR.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}

	_ = c
	go func() {
		defer cancel()
		var src image.Image = animFrame
		var err error
		if src == nil {
			src, _, err = decoder.DecodeSourcePage(ctx, curPath, pageIdx)
			if err != nil {
				a.finishOCRQRError(gen, fmt.Sprintf(tr.QRFailedFmt, err.Error()), true)
				return
			}
		}
		res, err := qrDecodeInfoFunc(src)
		if err != nil {
			if errors.Is(err, platform.ErrQRNotFound) {
				a.finishOCRQRError(gen, tr.QRNotFound, false)
			} else {
				a.finishOCRQRError(gen, fmt.Sprintf(tr.QRFailedFmt, err.Error()), true)
			}
			return
		}
		text := strings.TrimSpace(res.Text)
		if text == "" {
			a.finishOCRQRError(gen, tr.QRNotFound, false)
			return
		}
		meta := ""
		if res.Version > 0 {
			meta = fmt.Sprintf("QR v%d", res.Version)
			if res.ECLevel != "" {
				meta += " · " + res.ECLevel
			}
		}
		a.ocrQR.mu.Lock()
		if a.ocrQR.reqGen != gen {
			a.ocrQR.mu.Unlock()
			return
		}
		a.ocrQR.loading = false
		a.ocrQR.open = true
		a.ocrQR.kind = ocrQRModeQR
		a.ocrQR.text = text
		a.ocrQR.meta = meta
		a.ocrQR.isURL = isSafeHTTPURL(text)
		a.ocrQR.mu.Unlock()
		if host != nil {
			host.Update(func() {})
		}
	}()
}

func (a *AppUI) finishOCRQRError(gen uint64, msg string, isErr bool) {
	a.ocrQR.mu.Lock()
	if a.ocrQR.reqGen != gen {
		a.ocrQR.mu.Unlock()
		return
	}
	a.ocrQR.loading = false
	a.ocrQR.open = false
	a.ocrQR.mu.Unlock()
	if isErr {
		a.pushToastError(msg)
	} else {
		a.pushToast(msg)
	}
}

// buildOCRQRModal renders the clean Fluent 2 result dialog for WinRT OCR text extraction and QR decoding.
func (a *AppUI) buildOCRQRModal(c *myui.Context) {
	a.ocrQR.mu.Lock()
	open := a.ocrQR.open
	kind := a.ocrQR.kind
	text := a.ocrQR.text
	meta := a.ocrQR.meta
	isURL := a.ocrQR.isURL
	a.ocrQR.mu.Unlock()

	if !open {
		return
	}
	tr := a.tr()
	winW, winH := c.Size()

	title := tr.OCRResultTitle
	copyLbl := tr.OCRCopyAllBtn
	copiedToast := tr.ToastOCRCopied
	titleIcon := iconOCRText
	if kind == ocrQRModeQR {
		title = tr.QRResultTitle
		copyLbl = tr.QRCopyBtn
		copiedToast = tr.ToastQRCopied
		titleIcon = iconQRCode
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("ocr-qr-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("ocr-qr-panel")).
				Width(min(float32(500), max(winW-32, 300))).
				MaxHeight(min(float32(460), max(winH-64, 240))).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.closeOCRQRModal()
				return
			}

			panel.Children(func() {
				// Header
				myui.Row(c.Key("ocr-qr-header")).
					FillWidth().Padding(16, 18, 12, 18).Gap(8).AlignItems(myui.Center).
					Children(func() {
						myui.Icon(c, titleIcon).Size(15, 15).TextColor(ColorAccentBright).Shrink(0)
						myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
						if meta != "" {
							myui.Box(c).Padding(2, 7).Radius(RadiusSubControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
								myui.Text(c, meta).FontSize(10.5).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
							})
						}
					})

				// Scrollable text result body
				bodyCard := myui.Box(c.Key("ocr-qr-body-wrap")).
					FillWidth().Grow(1).Shrink(1).MinHeight(80).Padding(0, 18, 16, 18)
				bodyCard.Children(func() {
					inner := myui.Box(c.Key("ocr-qr-body-box")).
						Fill().Radius(RadiusControl).
						Background(ColorMatteTrackBg).Border(1, ColorMatteBorder).Clip()
					inner.Children(func() {
						myui.Scroll(c.Key("ocr-qr-scroll")).Fill().Children(func() {
							myui.Box(c).FillWidth().Padding(12, 13).Children(func() {
								txt := myui.Text(c, text).
									FillWidth().MinWidth(0).
									FontSize(12.5).LineHeight(1.5).
									TextColor(ColorTextPrimary)
								if isURL {
									txt.Font(FontMono)
								}
							})
						})
					})
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				// Footer actions
				myui.Row(c.Key("ocr-qr-footer")).
					FillWidth().MinHeight(50).Padding(10, 18).Gap(8).
					AlignItems(myui.Center).
					Background(ColorSheetFooterBg).
					Children(func() {
						myui.Spacer(c)
						if studioDialogBtn(c, "ocr-qr-close", tr.WinClose, "Esc", dialogBtnGhost).Clicked() {
							a.closeOCRQRModal()
							return
						}
						if isURL {
							if studioDialogBtn(c, "ocr-qr-open-url", tr.QROpenURLBtn, "", dialogBtnSecondary).Clicked() {
								if err := openExternalURL(text); err != nil {
									c.WriteClipboard(text)
									c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, text))
								}
							}
						}
						if studioDialogBtn(c, "ocr-qr-copy", copyLbl, "", dialogBtnPrimary).Clicked() {
							c.WriteClipboard(text)
							c.Toast(copiedToast)
						}
					})
			})
		})
	})
}
