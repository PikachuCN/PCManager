package liteui

import "github.com/egoist/mygo/ui"

// Palette 对标 ClashTest Linear/Apple 克制视觉体系，支持深浅双色主题与系统级毛玻璃半透明背景。
type Palette struct {
	Dark bool

	RootBg       ui.Color
	CardBg       ui.Color
	CardBgHover  ui.Color
	InsetBg      ui.Color
	InsetBgHover ui.Color
	RowSelected  ui.Color
	Border       ui.Color
	BorderStrong ui.Color

	TextPrimary   ui.Color
	TextSecondary ui.Color
	TextMuted     ui.Color

	Accent       ui.Color
	AccentBg     ui.Color
	AccentBorder ui.Color
	AccentText   ui.Color

	Emerald       ui.Color
	EmeraldBg     ui.Color
	EmeraldBorder ui.Color

	Amber       ui.Color
	AmberBg     ui.Color
	AmberBorder ui.Color

	Rose       ui.Color
	RoseBg     ui.Color
	RoseBorder ui.Color

	ChartGrid ui.Color
	ChartLine ui.Color
}

// BuildTheme 构造与当前深浅模式及 Vibrancy 匹配的 ui.Theme 和 Palette。
func BuildTheme(dark bool, vibrancy bool) (*ui.Theme, Palette) {
	if dark {
		rootBg := ui.Hex("#09090B")
		cardBg := ui.Hex("#111114")
		cardHover := ui.Hex("#18181D")
		insetBg := ui.Hex("#18181C")
		insetHover := ui.Hex("#202026")
		if vibrancy {
			rootBg = ui.Transparent
			cardBg = ui.RGBA(18, 18, 22, 0.82)
			cardHover = ui.RGBA(28, 28, 34, 0.88)
			insetBg = ui.RGBA(26, 26, 32, 0.74)
			insetHover = ui.RGBA(38, 38, 46, 0.82)
		}

		p := Palette{
			Dark:          true,
			RootBg:        rootBg,
			CardBg:        cardBg,
			CardBgHover:   cardHover,
			InsetBg:       insetBg,
			InsetBgHover:  insetHover,
			RowSelected:   ui.RGBA(59, 130, 246, 0.14),
			Border:        ui.RGBA(255, 255, 255, 0.08),
			BorderStrong:  ui.RGBA(255, 255, 255, 0.15),
			TextPrimary:   ui.Hex("#F4F4F5"),
			TextSecondary: ui.Hex("#D4D4D8"),
			TextMuted:     ui.Hex("#8E8E98"),
			Accent:        ui.Hex("#60A5FA"),
			AccentBg:      ui.RGBA(59, 130, 246, 0.16),
			AccentBorder:  ui.RGBA(96, 165, 250, 0.36),
			AccentText:    ui.Hex("#FFFFFF"),
			Emerald:       ui.Hex("#34D399"),
			EmeraldBg:     ui.RGBA(16, 185, 129, 0.14),
			EmeraldBorder: ui.RGBA(52, 211, 153, 0.32),
			Amber:         ui.Hex("#FBBF24"),
			AmberBg:       ui.RGBA(245, 158, 11, 0.14),
			AmberBorder:   ui.RGBA(251, 191, 36, 0.32),
			Rose:          ui.Hex("#FB7185"),
			RoseBg:        ui.RGBA(244, 63, 94, 0.15),
			RoseBorder:    ui.RGBA(251, 113, 133, 0.34),
			ChartGrid:     ui.RGBA(255, 255, 255, 0.07),
			ChartLine:     ui.Hex("#34D399"),
		}

		t := ui.DarkTheme()
		t.Background = ui.Hex("#09090B")
		t.Surface = insetBg
		t.SurfaceHover = insetHover
		t.SurfacePressed = ui.Hex("#27272E")
		t.Border = p.Border
		t.Text = p.TextPrimary
		t.TextMuted = p.TextMuted
		t.Accent = ui.Hex("#3B82F6")
		t.AccentHover = ui.Hex("#60A5FA")
		t.AccentPressed = ui.Hex("#2563EB")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Danger = p.Rose
		t.Warning = p.Amber
		t.Success = p.Emerald
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.22)
		t.ScrollbarWidth = 5
		t.Radius = 8
		t.Spacing = 4
		t.FontSize = 13
		return t, p
	}

	rootBg := ui.Hex("#FBFBFD")
	cardBg := ui.Hex("#FFFFFF")
	cardHover := ui.Hex("#F5F5F7")
	insetBg := ui.Hex("#F4F4F6")
	insetHover := ui.Hex("#EAEAEE")
	if vibrancy {
		rootBg = ui.Transparent
		cardBg = ui.RGBA(255, 255, 255, 0.86)
		cardHover = ui.RGBA(244, 244, 248, 0.94)
		insetBg = ui.RGBA(244, 244, 246, 0.80)
		insetHover = ui.RGBA(232, 232, 238, 0.88)
	}

	p := Palette{
		Dark:          false,
		RootBg:        rootBg,
		CardBg:        cardBg,
		CardBgHover:   cardHover,
		InsetBg:       insetBg,
		InsetBgHover:  insetHover,
		RowSelected:   ui.RGBA(37, 99, 235, 0.10),
		Border:        ui.RGBA(24, 24, 27, 0.09),
		BorderStrong:  ui.RGBA(24, 24, 27, 0.16),
		TextPrimary:   ui.Hex("#18181B"),
		TextSecondary: ui.Hex("#3F3F46"),
		TextMuted:     ui.Hex("#71717A"),
		Accent:        ui.Hex("#2563EB"),
		AccentBg:      ui.RGBA(37, 99, 235, 0.10),
		AccentBorder:  ui.RGBA(37, 99, 235, 0.30),
		AccentText:    ui.Hex("#FFFFFF"),
		Emerald:       ui.Hex("#059669"),
		EmeraldBg:     ui.RGBA(16, 185, 129, 0.11),
		EmeraldBorder: ui.RGBA(16, 185, 129, 0.30),
		Amber:         ui.Hex("#D97706"),
		AmberBg:       ui.RGBA(245, 158, 11, 0.12),
		AmberBorder:   ui.RGBA(217, 119, 6, 0.30),
		Rose:          ui.Hex("#E11D48"),
		RoseBg:        ui.RGBA(244, 63, 94, 0.10),
		RoseBorder:    ui.RGBA(225, 29, 72, 0.28),
		ChartGrid:     ui.RGBA(24, 24, 27, 0.08),
		ChartLine:     ui.Hex("#059669"),
	}

	t := ui.LightTheme()
	t.Background = ui.Hex("#FBFBFD")
	t.Surface = insetBg
	t.SurfaceHover = insetHover
	t.SurfacePressed = ui.Hex("#E4E4E7")
	t.Border = p.Border
	t.Text = p.TextPrimary
	t.TextMuted = p.TextMuted
	t.Accent = ui.Hex("#2563EB")
	t.AccentHover = ui.Hex("#1D4ED8")
	t.AccentPressed = ui.Hex("#1E40AF")
	t.AccentText = ui.Hex("#FFFFFF")
	t.Danger = p.Rose
	t.Warning = p.Amber
	t.Success = p.Emerald
	t.Scrollbar = ui.RGBA(0, 0, 0, 0.22)
	t.ScrollbarWidth = 5
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	return t, p
}
