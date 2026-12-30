package ui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/imgmeta"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

var errEXIFEditUnavailable = errors.New("exif edit writer unavailable")

// updateEditableEXIFFn persists edited basic EXIF metadata (DateTimeOriginal, Description, Artist, Copyright)
// atomically in place to path without re-encoding pixels.
var updateEditableEXIFFn = func(version editor.SourceVersion, path, dateTime, desc, artist, copyright string) error {
	return version.UpdateEditableEXIF(path, editor.EditableEXIF{
		DateTimeOriginal: dateTime,
		Description:      desc,
		Artist:           artist,
		Copyright:        copyright,
	})
}

// updateEditableEXIFCopyFn persists edited basic EXIF metadata to dstPath without touching srcPath or re-encoding pixels.
var updateEditableEXIFCopyFn = func(version editor.SourceVersion, srcPath, dstPath, dateTime, desc, artist, copyright string) (string, error) {
	return version.UpdateEditableEXIFCopy(srcPath, dstPath, editor.EditableEXIF{
		DateTimeOriginal: dateTime,
		Description:      desc,
		Artist:           artist,
		Copyright:        copyright,
	})
}

func defaultUpdateEditableEXIF(version editor.SourceVersion, path, dateTime, desc, artist, copyright string) error {
	return errEXIFEditUnavailable
}

type editableEXIFValues struct {
	DateTimeOriginal string
	Description      string
	Artist           string
	Copyright        string
}

type exifEditModalState struct {
	open       bool
	targetPath string
	version    editor.SourceVersion
	original   editableEXIFValues
	dateTime   string
	desc       string
	artist     string
	copyright  string
	errMsg     string
	saving     bool
}

func (a *AppUI) exifEditModalOpen() bool {
	return a.exifEdit.open
}

func (a *AppUI) closeEXIFEditModal() {
	if a.exifEdit.saving {
		return
	}
	a.exifEdit = exifEditModalState{}
}

func (a *AppUI) exifExtraForPath(path string) (editableEXIFValues, bool) {
	if path == "" || len(a.exifExtraCache) == 0 {
		return editableEXIFValues{}, false
	}
	v, ok := a.exifExtraCache[platform.PathKey(path)]
	return v, ok
}

func (a *AppUI) setEXIFExtraForPath(path string, v editableEXIFValues) {
	if path == "" {
		return
	}
	if a.exifExtraCache == nil {
		a.exifExtraCache = make(map[string]editableEXIFValues)
	}
	if len(a.exifExtraCache) >= 128 {
		clear(a.exifExtraCache)
	}
	a.exifExtraCache[platform.PathKey(path)] = v
}

func (a *AppUI) invalidateEXIFExtra(path string) {
	if path == "" || len(a.exifExtraCache) == 0 {
		return
	}
	delete(a.exifExtraCache, platform.PathKey(path))
}

func (a *AppUI) canEditEXIFUI(target string, asset *decoder.Asset) bool {
	if target == "" || archive.IsVirtualPath(target) || app.IsTempClipboardPath(target) || a.State.Playlist.IsArchive() {
		return false
	}
	ext := filepath.Ext(target)
	if !editor.SupportsEditableEXIFExt(ext) {
		return false
	}
	if status, trackedAsset, tracked := a.targetAssetStatus(target); tracked {
		if status != cache.StateReady || trackedAsset == nil || !assetFormatMatchesExt(trackedAsset.Format, ext) {
			return false
		}
	} else if asset != nil && platform.EqualPath(asset.Path, target) && !assetFormatMatchesExt(asset.Format, ext) {
		return false
	}
	return true
}

func (a *AppUI) canEditEXIFPath(target string) bool {
	return a.canEditEXIFUI(target, nil)
}

func (a *AppUI) canOverwriteEXIFEdit(target string) (bool, string) {
	if a.State.Compare.Active {
		return false, ""
	}
	if isFileReadOnlyOnDisk(target) {
		return false, a.tr().SaveNoOverwriteReadOnly
	}
	return true, ""
}

// openEXIFEditModal opens the compact Fluent 2 basic EXIF editor pre-filled from path.
func (a *AppUI) openEXIFEditModal(target string) bool {
	tr := a.tr()
	if a.saveInFlight.Load() {
		a.pushToast(tr.SaveInProgressToast)
		return false
	}
	if target == "" {
		target = a.activeTargetPath()
	}
	if target == "" {
		return false
	}
	if archive.IsVirtualPath(target) || a.State.Playlist.IsArchive() {
		a.pushToast(tr.ToastArchiveReadOnly)
		return false
	}
	if app.IsTempClipboardPath(target) {
		a.pushToast(tr.SaveNoOverwriteTemp)
		return false
	}
	if status, asset, tracked := a.targetAssetStatus(target); tracked && (status != cache.StateReady || asset == nil) {
		a.pushToast(tr.SaveNotReady)
		return false
	}
	ok, err := editor.SupportsEditableEXIFFile(target)
	if err != nil {
		a.pushToastError(tr.ToastExifSaveFailed + err.Error())
		return false
	}
	if !ok {
		a.pushToast(fmt.Sprintf(tr.ExifEditUnsupportedFmt, extDisplayLabel(filepath.Ext(target))))
		return false
	}
	version, err := editor.ReadSourceVersion(target)
	if err != nil {
		a.pushToastError(tr.ToastExifSaveFailed + err.Error())
		return false
	}
	vals := readEditableEXIFFromFile(target)
	if cached, ok := a.exifExtraForPath(target); ok {
		if vals.DateTimeOriginal == "" {
			vals.DateTimeOriginal = cached.DateTimeOriginal
		}
		if vals.Description == "" {
			vals.Description = cached.Description
		}
		if vals.Artist == "" {
			vals.Artist = cached.Artist
		}
		if vals.Copyright == "" {
			vals.Copyright = cached.Copyright
		}
	}
	a.dismissTransientPopovers()
	a.exifEdit = exifEditModalState{
		open:       true,
		targetPath: target,
		version:    version,
		original:   vals,
		dateTime:   vals.DateTimeOriginal,
		desc:       vals.Description,
		artist:     vals.Artist,
		copyright:  vals.Copyright,
	}
	return true
}

func (a *AppUI) submitEXIFEdit(c *myui.Context, overwrite bool) {
	s := &a.exifEdit
	if !s.open || s.saving {
		return
	}
	tr := a.tr()
	st := a.State
	target := s.targetPath
	if target == "" || archive.IsVirtualPath(target) || st.Playlist.IsArchive() {
		a.closeEXIFEditModal()
		return
	}
	dt := strings.TrimSpace(s.dateTime)
	desc := strings.TrimSpace(s.desc)
	artist := strings.TrimSpace(s.artist)
	copyright := strings.TrimSpace(s.copyright)

	finishUI := func(ctx *myui.Context, savedPath string, isOverwrite bool, err error) {
		a.exifEdit.saving = false
		if err != nil {
			msg := err.Error()
			toastMsg := tr.ToastExifSaveFailed + msg
			if errors.Is(err, errEXIFEditUnavailable) {
				msg = tr.ExifEditUnavailable
				toastMsg = tr.ExifEditUnavailable
			} else if errors.Is(err, editor.ErrSourceChanged) {
				msg = tr.SaveSourceChanged
				toastMsg = msg
			}
			a.exifEdit.errMsg = msg
			if ctx != nil {
				a.toastError(ctx, toastMsg)
			} else {
				a.pushToastError(toastMsg)
			}
			return
		}
		a.exifEdit = exifEditModalState{}
		a.metaStore.Invalidate(savedPath)
		a.thumbStore.Invalidate(savedPath)
		a.invalidateThumbAlpha(savedPath)
		if platform.EqualPath(st.Playlist.Current(), savedPath) {
			a.inspSpecCache.valid = false
			st.ReloadCurrentFile()
		} else {
			if st.Cache != nil {
				st.Cache.Invalidate(savedPath)
			}
			if st.OnFileReloaded != nil {
				st.OnFileReloaded(savedPath)
			}
		}
		a.setEXIFExtraForPath(savedPath, editableEXIFValues{
			DateTimeOriginal: dt,
			Description:      desc,
			Artist:           artist,
			Copyright:        copyright,
		})
		fmtStr := tr.ToastExifSavedCopyFmt
		if isOverwrite {
			fmtStr = tr.ToastExifSavedFmt
		}
		msg := fmt.Sprintf(fmtStr, filepath.Base(savedPath))
		if ctx != nil {
			a.notify(ctx, msg)
		} else {
			a.pushToast(msg)
		}
	}

	host := st.Host
	version := s.version
	if overwrite {
		if canOW, reason := a.canOverwriteEXIFEdit(target); !canOW {
			if reason == "" {
				reason = tr.SaveNoOverwriteReadOnly
			}
			s.errMsg = reason
			a.toastError(c, reason)
			return
		}
		if !version.Matches(target) {
			s.errMsg = tr.SaveSourceChanged
			a.pushToastError(s.errMsg)
			return
		}
		fn := updateEditableEXIFFn
		if fn == nil {
			s.errMsg = tr.ExifEditUnavailable
			a.toastError(c, tr.ExifEditUnavailable)
			return
		}
		if st.Watcher != nil {
			st.Watcher.SuppressPath(target, 2*time.Second)
		}
		if (a.shellExtras() == nil && !a.asyncOffloadForce) || host == nil {
			err := fn(version, target, dt, desc, artist, copyright)
			finishUI(c, target, true, err)
			return
		}
		s.saving = true
		s.errMsg = ""
		a.saveWG.Add(1)
		go func() {
			defer a.saveWG.Done()
			err := fn(version, target, dt, desc, artist, copyright)
			host.Update(func() {
				finishUI(nil, target, true, err)
			})
		}()
		return
	}

	copyFn := updateEditableEXIFCopyFn
	if copyFn == nil {
		s.errMsg = tr.ExifEditUnavailable
		a.toastError(c, tr.ExifEditUnavailable)
		return
	}
	if host == nil {
		s.errMsg = tr.ToastExifSaveFailed + "save dialog unavailable"
		a.toastError(c, s.errMsg)
		return
	}
	s.saving = true
	s.errMsg = ""
	suggested := editor.SuggestCopyPathWithSuffix(target, "_exif", filepath.Ext(target))
	host.SaveFileDialog(suggested, func(dst string) {
		if strings.TrimSpace(dst) == "" {
			a.exifEdit.saving = false
			return
		}
		if a.shellExtras() == nil && !a.asyncOffloadForce {
			savedPath, err := copyFn(version, target, dst, dt, desc, artist, copyright)
			finishUI(c, savedPath, false, err)
			return
		}
		a.saveWG.Add(1)
		go func() {
			defer a.saveWG.Done()
			savedPath, err := copyFn(version, target, dst, dt, desc, artist, copyright)
			host.Update(func() {
				finishUI(nil, savedPath, false, err)
			})
		}()
	})
}

func (a *AppUI) buildEXIFEditModal(c *myui.Context) {
	if !a.exifEdit.open {
		return
	}
	tr := a.tr()
	s := &a.exifEdit
	winW, _ := c.Size()
	name := filepath.Base(s.targetPath)
	canOverwrite, overwriteReason := a.canOverwriteEXIFEdit(s.targetPath)

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("exif-edit-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("exif-edit-panel")).
				Width(min(float32(468), max(winW-32, 300))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.ExifEditTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if !s.saving && (backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside()) {
				a.closeEXIFEditModal()
				return
			}
			if !s.saving && canOverwrite && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
				a.submitEXIFEdit(c, true)
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(18, 20, 14, 20).Gap(11).Children(func() {
					myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
						myui.Icon(c, IconEditPen).Size(14.5, 14.5).TextColor(ColorAccentBright).Shrink(0)
						myui.Text(c, tr.ExifEditTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
						myui.Text(c, name).Grow(1).MinWidth(0).FontSize(11.5).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
					})

					buildField := func(key, label, hint string, val *string, mono, autoFocus bool) {
						myui.Column(c.Key("exif-field-" + key)).FillWidth().Gap(4).Children(func() {
							myui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary)
							wrap := myui.Row(c.Key("exif-wrap-"+key)).
								FillWidth().Height(34).Padding(0, 10).AlignItems(myui.Center).
								Radius(RadiusInput).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
							focused := false
							wrap.Children(func() {
								inp := myui.TextInputBase(c.Key("exif-inp-"+key), val).
									Grow(1).MinWidth(0).FontSize(12.5).Padding(0).
									Background(myui.Transparent).Border(0, myui.Transparent).
									FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
									Placeholder(hint).Label(label)
								if mono {
									inp.Font(FontMono)
								}
								if autoFocus {
									inp.AutoFocus()
								}
								focused = inp.Focused()
								if inp.Submitted() {
									a.submitEXIFEdit(c, false)
								}
							})
							if focused {
								wrap.Border(1, ColorAccentBorder)
							}
						})
					}

					buildField("dt", tr.ExifEditDateTimeLabel, tr.ExifEditDateTimeHint, &s.dateTime, true, true)
					buildField("desc", tr.ExifEditDescLabel, tr.ExifEditDescHint, &s.desc, false, false)
					buildField("artist", tr.ExifEditArtistLabel, tr.ExifEditArtistHint, &s.artist, false, false)
					buildField("copyright", tr.ExifEditCopyrightLabel, tr.ExifEditCopyrightHint, &s.copyright, false, false)

					if !canOverwrite && overwriteReason != "" {
						myui.Text(c.Key("exif-edit-no-overwrite-hint"), overwriteReason).
							FontSize(11).LineHeight(1.35).TextColor(ColorTextMuted)
					}
					if s.errMsg != "" {
						myui.Text(c.Key("exif-edit-err"), s.errMsg).FontSize(11.5).LineHeight(1.35).TextColor(ColorDangerText)
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c.Key("exif-edit-footer")).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
					cancelBtn := studioDialogBtn(c, "exif-edit-cancel", tr.CancelBtn, "Esc", dialogBtnGhost)
					if s.saving {
						cancelBtn.Opacity(0.55)
					}
					if !s.saving && cancelBtn.Clicked() {
						a.closeEXIFEditModal()
					}
					if canOverwrite {
						overwriteBtn := studioDialogBtn(c, "exif-edit-overwrite", tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), dialogBtnSecondary)
						if s.saving {
							overwriteBtn.Opacity(0.55)
						}
						if !s.saving && overwriteBtn.Clicked() {
							a.submitEXIFEdit(c, true)
						}
					}
					saveAsBtn := studioDialogBtn(c, "exif-edit-save-as", tr.SaveAsNewBtn, "Enter", dialogBtnPrimary)
					if s.saving {
						saveAsBtn.Opacity(0.55)
					}
					if !s.saving && saveAsBtn.Clicked() {
						a.submitEXIFEdit(c, false)
					}
				})
			})
		})
	})
}

// readEditableEXIFFromFile reads DateTimeOriginal, Description, Artist, and Copyright
// from a local image file header (bounded read, zero pixel decode).
func readEditableEXIFFromFile(path string) editableEXIFValues {
	var out editableEXIFValues
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	var sz int64
	if info, err := f.Stat(); err == nil {
		sz = info.Size()
	}
	if fields, ok := imgmeta.Read(f, sz); ok {
		if !fields.DateTime.IsZero() {
			out.DateTimeOriginal = fields.DateTime.Format("2006-01-02 15:04:05")
		}
		out.Artist = strings.TrimSpace(fields.Artist)
		out.Copyright = strings.TrimSpace(fields.Copyright)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return out
	}
	hdr, err := io.ReadAll(io.LimitReader(f, 512<<10))
	if err != nil || len(hdr) < 12 {
		return out
	}
	if desc, art, copyrt, dt := readDescriptionAndTextMeta(hdr); desc != "" || art != "" || copyrt != "" || dt != "" {
		if out.Description == "" {
			out.Description = desc
		}
		if out.Artist == "" {
			out.Artist = art
		}
		if out.Copyright == "" {
			out.Copyright = copyrt
		}
		if out.DateTimeOriginal == "" {
			out.DateTimeOriginal = dt
		}
	}
	return out
}

func readDescriptionAndTextMeta(raw []byte) (desc, artist, copyright, dt string) {
	switch {
	case len(raw) >= 4 && raw[0] == 0xFF && raw[1] == 0xD8:
		if tiff := extractJPEGExifTIFF(raw); len(tiff) > 0 {
			desc, artist, copyright = readTIFFEditableStrings(tiff)
		}
	case len(raw) >= 12 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		desc, artist, copyright, dt = readPNGTextAndExifStrings(raw)
	case len(raw) >= 16 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")):
		if tiff := extractWebPExifTIFF(raw); len(tiff) > 0 {
			desc, artist, copyright = readTIFFEditableStrings(tiff)
		}
	case len(raw) >= 8 && ((raw[0] == 'I' && raw[1] == 'I') || (raw[0] == 'M' && raw[1] == 'M')):
		desc, artist, copyright = readTIFFEditableStrings(raw)
	}
	return
}

func extractJPEGExifTIFF(raw []byte) []byte {
	pos := 2
	for pos+4 <= len(raw) {
		if raw[pos] != 0xFF {
			return nil
		}
		for pos < len(raw) && raw[pos] == 0xFF {
			pos++
		}
		if pos >= len(raw) {
			return nil
		}
		marker := raw[pos]
		pos++
		if marker == 0xDA || marker == 0xD9 {
			return nil
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(raw) {
			return nil
		}
		segLen := int(binary.BigEndian.Uint16(raw[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(raw) {
			return nil
		}
		payload := raw[pos+2 : pos+segLen]
		pos += segLen
		if marker == 0xE1 && len(payload) > 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
			return payload[6:]
		}
	}
	return nil
}

func extractWebPExifTIFF(raw []byte) []byte {
	pos := 12
	for pos+8 <= len(raw) {
		fourCC := string(raw[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		end := pos + 8 + sz
		if sz < 0 || end > len(raw) {
			return nil
		}
		if fourCC == "EXIF" {
			data := raw[pos+8 : end]
			if len(data) > 6 && bytes.Equal(data[:6], []byte("Exif\x00\x00")) {
				return data[6:]
			}
			return data
		}
		pos = end
		if sz&1 == 1 {
			pos++
		}
	}
	return nil
}

func readPNGTextAndExifStrings(raw []byte) (desc, artist, copyright, dt string) {
	pos := 8
	for pos+12 <= len(raw) {
		n := int(binary.BigEndian.Uint32(raw[pos : pos+4]))
		typ := string(raw[pos+4 : pos+8])
		next := pos + 12 + n
		if n < 0 || next > len(raw) || next <= pos {
			break
		}
		data := raw[pos+8 : pos+8+n]
		switch typ {
		case "eXIf":
			d, a, cp := readTIFFEditableStrings(data)
			if desc == "" {
				desc = d
			}
			if artist == "" {
				artist = a
			}
			if copyright == "" {
				copyright = cp
			}
		case "tEXt":
			if nul := bytes.IndexByte(data, 0); nul > 0 && nul+1 <= len(data) {
				k := strings.ToLower(string(data[:nul]))
				v := strings.TrimSpace(string(data[nul+1:]))
				switch k {
				case "description", "comment":
					if desc == "" {
						desc = v
					}
				case "author", "artist":
					if artist == "" {
						artist = v
					}
				case "copyright":
					if copyright == "" {
						copyright = v
					}
				case "creation time":
					if dt == "" {
						dt = v
					}
				}
			}
		case "iTXt":
			if nul := bytes.IndexByte(data, 0); nul > 0 && nul+3 < len(data) {
				k := strings.ToLower(string(data[:nul]))
				compFlag := data[nul+1]
				if compFlag == 0 {
					rest := data[nul+3:]
					if langEnd := bytes.IndexByte(rest, 0); langEnd >= 0 {
						rest = rest[langEnd+1:]
						if transEnd := bytes.IndexByte(rest, 0); transEnd >= 0 {
							v := strings.TrimSpace(string(rest[transEnd+1:]))
							switch k {
							case "description", "comment":
								if desc == "" {
									desc = v
								}
							case "author", "artist":
								if artist == "" {
									artist = v
								}
							case "copyright":
								if copyright == "" {
									copyright = v
								}
							case "creation time":
								if dt == "" {
									dt = v
								}
							}
						}
					}
				}
			}
		case "IEND":
			return
		}
		pos = next
	}
	return
}

func readTIFFEditableStrings(tiff []byte) (desc, artist, copyright string) {
	if len(tiff) < 14 {
		return "", "", ""
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return "", "", ""
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return "", "", ""
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	readASCII := func(cnt, valOff uint32, rawVal []byte) string {
		if cnt == 0 || cnt > 65536 {
			return ""
		}
		var b []byte
		if cnt <= 4 {
			b = rawVal[:cnt]
		} else {
			if valOff > uint32(len(tiff)) || cnt > uint32(len(tiff))-valOff {
				return ""
			}
			b = tiff[int(valOff) : int(valOff)+int(cnt)]
		}
		b = bytes.TrimRight(b, "\x00")
		return strings.TrimSpace(string(b))
	}
	for i := 0; i < count && off+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := bo.Uint32(tiff[off+4 : off+8])
		valOff := bo.Uint32(tiff[off+8 : off+12])
		if typ == 2 { // ASCII
			switch tag {
			case 0x010E: // ImageDescription
				desc = readASCII(cnt, valOff, tiff[off+8:off+12])
			case 0x013B: // Artist
				artist = readASCII(cnt, valOff, tiff[off+8:off+12])
			case 0x8298: // Copyright
				copyright = readASCII(cnt, valOff, tiff[off+8:off+12])
			}
		}
		off += 12
	}
	return desc, artist, copyright
}
