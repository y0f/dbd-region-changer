package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

var (
	colBg      = rgb(0x15181d)
	colSurface = rgb(0x23282f)
	colLine    = rgb(0x31373f)
	colFg      = rgb(0xe8eaed)
	colMuted   = rgb(0x98a0aa)
	colAccent  = rgb(0x5b9dff)
	colError   = rgb(0xff7b72)
)

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xff}
}

// fade returns c with the opacity alpha.
func fade(c color.NRGBA, alpha uint8) color.NRGBA {
	c.A = alpha
	return c
}

// darkTheme is dark whatever the system is.
type darkTheme struct{ fyne.Theme }

func newTheme() fyne.Theme { return darkTheme{theme.DefaultTheme()} }

func (t darkTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameForegroundOnPrimary:
		return colBg
	case theme.ColorNameButton, theme.ColorNameDisabledButton, theme.ColorNameInputBackground,
		theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground, theme.ColorNameHeaderBackground:
		return colSurface
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return colLine
	case theme.ColorNameForeground:
		return colFg
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder, theme.ColorNameScrollBar:
		return fade(colMuted, 0x99)
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return colAccent
	case theme.ColorNameSelection, theme.ColorNameFocus:
		return fade(colAccent, 0x33)
	case theme.ColorNameHover:
		return fade(colFg, 0x0d)
	case theme.ColorNamePressed:
		return fade(colFg, 0x1f)
	case theme.ColorNameError:
		return colError
	}
	return t.Theme.Color(name, theme.VariantDark)
}

func (t darkTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 6
	case theme.SizeNameInnerPadding:
		return 10
	case theme.SizeNameScrollBar:
		return 6
	case theme.SizeNameScrollBarSmall:
		return 4
	}
	return t.Theme.Size(name)
}
