package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

func (a *AppUI) buildPhotoSettings(c *myui.Context, segStdW, bodyInnerW float32) {
	st := a.State
	cfg := &st.Settings
	tr := a.tr()
	defaults := app.DefaultSettings()
	type preset struct {
		key, label string
		radius     int
		shadow     app.PhotoShadowLevel
		rim        bool
	}
	native := preset{"photo-native", tr.PhotoPresetNative, defaults.PhotoRadius, defaults.PhotoShadow, defaults.PhotoRim}
	presets := []preset{
		native,
		{"photo-soft", tr.PhotoPresetSoft, 8, app.PhotoShadowSoft, true},
		{"photo-floating", tr.PhotoPresetFloating, 16, app.PhotoShadowStandard, true},
	}
	apply := func(opt preset) {
		cfg.PhotoRadius, cfg.PhotoShadow, cfg.PhotoRim = opt.radius, opt.shadow, opt.rim
		st.PersistSettings()
	}

	myui.Column(c).FillWidth().Gap(7).Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Justify(myui.SpaceBetween).Children(func() {
			settingsSectionLabel(c, tr.SetSecPhoto)
			if settingsInlineBtn(c, "set-photo-reset", IconReset, tr.PhotoResetBtn, 26).Clicked() {
				apply(native)
			}
		})
		settingsGroup(c, "set-grp-photo", a.effectiveIncreaseContrast(), func() {
			myui.Row(c.Key("set-photo-presets")).FillWidth().Padding(11, settingsRowPadX).Gap(9).Children(func() {
				for _, opt := range presets {
					active := cfg.PhotoRadius == opt.radius && cfg.PhotoShadow == opt.shadow && cfg.PhotoRim == opt.rim
					clicked := settingsSwatch(c, opt.key, opt.label, active, func() {
						// Include the swatch's 2 DIP inset and 5 DIP label gap in the shadow margins.
						myui.Column(c).FillWidth().AlignItems(myui.Center).Padding(12, 14, 17, 14).Clip().Children(func() {
							myui.Box(c).FillWidth().MaxWidth(180).AspectRatio(1.8).Draw(func(p *myui.Painter, dst myui.Rect) {
								a.drawPhotoPreview(p, dst, opt.radius, opt.shadow, opt.rim)
							})
						})
					})
					if clicked && !active {
						apply(opt)
					}
				}
			})
			settingsDivider(c)
			// Keep the preview in the layout even when the values match a preset.
			// Changing a slider must never move the track under the pointer.
			container := myui.Column
			previewW, controlsW := float32(216), bodyInnerW
			sideBySide := bodyInnerW >= 660
			if sideBySide {
				container = myui.Row
				previewW = min(270, bodyInnerW-430-2*settingsRowPadX)
				controlsW -= previewW + 2*settingsRowPadX
			}
			container(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Column(c).Width(previewW+2*settingsRowPadX).MaxWidth(bodyInnerW).Shrink(0).
					Padding(14, settingsRowPadX, 10, settingsRowPadX).Gap(22).AlignItems(myui.Center).Children(func() {
					myui.Box(c.Key("set-photo-preview")).FillWidth().AspectRatio(1.8).Label(tr.PhotoPreview).
						Draw(func(p *myui.Painter, dst myui.Rect) {
							a.drawPhotoPreview(p, dst, cfg.PhotoRadius, cfg.PhotoShadow, cfg.PhotoRim)
						})
					myui.Text(c, tr.PhotoPreview).FontSize(11.5).TextColor(ColorTextSecondary)
				})
				if !sideBySide {
					settingsDivider(c)
				}
				controls := myui.Column(c).MinWidth(0)
				if sideBySide {
					controls.Grow(1)
				} else {
					controls.FillWidth()
				}
				controls.Children(func() {
					a.buildPhotoControls(c, segStdW, controlsW, float64(native.radius))
				})
			})
		})
	})
}

func (a *AppUI) buildPhotoControls(c *myui.Context, segStdW, controlsW float32, defaultRadius float64) {
	st := a.State
	cfg := &st.Settings
	tr := a.tr()
	radius := float64(cfg.PhotoRadius)
	setRadius := func(v float64) {
		if r := int(math.Round(v)); r != cfg.PhotoRadius {
			cfg.PhotoRadius = r
			st.PersistSettings()
		}
	}
	readout := a.settingsSliderRow(c, "set-photo-radius", "set-photo-radius-slider", tr.SetPhotoRadiusTitle,
		&radius, 0, app.MaxPhotoRadius, defaultRadius, func(v float64) string {
			return fmt.Sprintf("%.0f px", v)
		}, setRadius)
	readout.Height(28).Cursor(myui.CursorPointer).Tooltip(tr.SliderResetTip)
	if readout.DoubleClicked() {
		setRadius(defaultRadius)
	}
	settingsDivider(c)
	shadowOpt := func(key, label string, level app.PhotoShadowLevel) settingsSegOption {
		return settingsSegOption{key: key, label: label, active: cfg.PhotoShadow == level, onTap: func() {
			cfg.PhotoShadow = level
			st.PersistSettings()
		}}
	}
	opts := []settingsSegOption{
		shadowOpt("photo-shadow-off", tr.PhotoShadowOff, app.PhotoShadowOff),
		shadowOpt("photo-shadow-soft", tr.PhotoShadowSoft, app.PhotoShadowSoft),
		shadowOpt("photo-shadow-standard", tr.PhotoShadowStandard, app.PhotoShadowStandard),
		shadowOpt("photo-shadow-strong", tr.PhotoShadowStrong, app.PhotoShadowStrong),
	}
	shadowW := segStdW
	if settingsSegShouldStack(c, controlsW, shadowW, opts) {
		shadowW = 0
	}
	settingsControlRow(c, "set-photo-shadow", tr.SetPhotoShadowTitle, shadowW == 0, func() {
		settingsSegBar(c, shadowW, opts)
	})
	settingsDivider(c)
	settingsToggleRow(c, "set-photo-rim", tr.SetPhotoRimTitle, cfg.PhotoRim, func() {
		cfg.PhotoRim = !cfg.PhotoRim
		st.PersistSettings()
	})
}
