// Package theme defines built-in contrast-calibrated color themes and Omarchy live sync.
package theme

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// Theme defines UI colors plus the matching chroma syntax style.
type Theme struct {
	Name        string
	ChromaStyle string
	Light       bool

	BG          tcell.Color
	FG          tcell.Color
	Muted       tcell.Color
	Border      tcell.Color
	HeaderBG    tcell.Color
	HeaderFG    tcell.Color
	SidebarBG   tcell.Color
	SidebarSel  tcell.Color
	SidebarAct  tcell.Color
	FileBarBG   tcell.Color
	FileBarFG   tcell.Color
	HunkBG      tcell.Color
	HunkFG      tcell.Color
	HunkBtnBG   tcell.Color
	LineNumFG   tcell.Color
	EmptyBG     tcell.Color
	AddBG       tcell.Color
	AddGutterBG tcell.Color
	AddGutterFG tcell.Color
	AddStrongBG tcell.Color
	AddFG       tcell.Color
	DelBG       tcell.Color
	DelGutterBG tcell.Color
	DelGutterFG tcell.Color
	DelStrongBG tcell.Color
	DelFG       tcell.Color
	ModFG       tcell.Color
	RenFG       tcell.Color
	Accent      tcell.Color
	CursorBG    tcell.Color
	SearchBG    tcell.Color
	SearchFG    tcell.Color
	InfoBG      tcell.Color
	InfoFG      tcell.Color
	WarnBG      tcell.Color
	WarnFG      tcell.Color
	ErrBG       tcell.Color
	ErrFG       tcell.Color
	FooterBG    tcell.Color
	FooterFG    tcell.Color
}

// DefaultThemeID is the default built-in theme.
const DefaultThemeID = "github-dark-default"

var aliases = map[string]string{
	"catppuccin":      "catppuccin-mocha",
	"tokyo":           "tokyo-night",
	"tokyonight":      "tokyo-night",
	"gruvbox":         "gruvbox-dark",
	"solarized":       "solarized-dark",
	"one-dark":        "one-dark-pro",
	"goland":          "goland-dark",
	"darcula":         "goland-dark",
	"jetbrains":       "goland-dark",
	"jetbrains-dark":  "goland-dark",
	"jetbrains-light": "goland-light",
	"intellij":        "goland-dark",
	"intellij-light":  "goland-light",
	// Legacy theme aliases
	"graphite": "github-dark-default",
	"midnight": "github-dark-dimmed",
	"paper":    "github-light-default",
	"ember":    "dark-plus",
	"zenburn":  "everforest-dark",
}

var catalog = map[string]Theme{
	"github-dark-default": {
		Name: "github-dark-default", ChromaStyle: "github-dark",
		BG: rgb(0x0d1117), FG: rgb(0xf0f6fc), Muted: rgb(0x9198a1), Border: rgb(0x3d444d),
		HeaderBG: rgb(0x151b23), HeaderFG: rgb(0xf0f6fc), SidebarBG: rgb(0x010409),
		SidebarSel: rgb(0x1f3a5f), SidebarAct: rgb(0x151b23), FileBarBG: rgb(0x151b23),
		FileBarFG: rgb(0xf0f6fc), HunkBG: rgb(0x121d2f), HunkFG: rgb(0x79c0ff), HunkBtnBG: rgb(0x0c2d6b),
		LineNumFG: rgb(0x9198a1), EmptyBG: rgb(0x151b23),
		AddBG: rgb(0x12261e), AddGutterBG: rgb(0x1c4428), AddGutterFG: rgb(0x9198a1), AddStrongBG: rgb(0x216e39), AddFG: rgb(0x3fb950),
		DelBG: rgb(0x2d1517), DelGutterBG: rgb(0x461c1f), DelGutterFG: rgb(0x9198a1), DelStrongBG: rgb(0x672427), DelFG: rgb(0xf85149),
		ModFG: rgb(0xd29922), RenFG: rgb(0xab7df8), Accent: rgb(0x4493f8), CursorBG: rgb(0x1c2128),
		SearchBG: rgb(0xd29922), SearchFG: rgb(0x0d1117),
		InfoBG: rgb(0x13233a), InfoFG: rgb(0x4493f8), WarnBG: rgb(0x342913), WarnFG: rgb(0xd29922),
		ErrBG: rgb(0x3a181b), ErrFG: rgb(0xf85149),
		FooterBG: rgb(0x151b23), FooterFG: rgb(0x9198a1),
	},
	"github-light-default": {
		Name: "github-light-default", ChromaStyle: "github", Light: true,
		BG: rgb(0xffffff), FG: rgb(0x24292f), Muted: rgb(0x6e7781), Border: rgb(0xd0d7de),
		HeaderBG: rgb(0xf6f8fa), HeaderFG: rgb(0x24292f), SidebarBG: rgb(0xf6f8fa),
		SidebarSel: rgb(0xddeeff), SidebarAct: rgb(0xeaeef2), FileBarBG: rgb(0xf6f8fa),
		FileBarFG: rgb(0x0969da), HunkBG: rgb(0xddf4ff), HunkFG: rgb(0x0969da),
		LineNumFG: rgb(0x8c959f), EmptyBG: rgb(0xf6f8fa),
		AddBG: rgb(0xe6ffec), AddGutterBG: rgb(0xccffd8), AddGutterFG: rgb(0x246b37), AddStrongBG: rgb(0xabf2bc), AddFG: rgb(0x1a7f37),
		DelBG: rgb(0xffebe9), DelGutterBG: rgb(0xffd7d5), DelGutterFG: rgb(0x9a2a30), DelStrongBG: rgb(0xffcecb), DelFG: rgb(0xcf222e),
		ModFG: rgb(0x9a6700), RenFG: rgb(0x8250df), Accent: rgb(0x0969da), CursorBG: rgb(0xf0f3f6),
		SearchBG: rgb(0xfff8c5), SearchFG: rgb(0x24292f),
		InfoBG: rgb(0xddf4ff), InfoFG: rgb(0x0969da), WarnBG: rgb(0xfff8c5), WarnFG: rgb(0x9a6700),
		ErrBG: rgb(0xffebe9), ErrFG: rgb(0xcf222e),
		FooterBG: rgb(0xf6f8fa), FooterFG: rgb(0x57606a),
	},
	"tokyo-night": {
		Name: "tokyo-night", ChromaStyle: "tokyonight-night",
		BG: rgb(0x1a1b26), FG: rgb(0xc0caf5), Muted: rgb(0x565f89), Border: rgb(0x292e42),
		HeaderBG: rgb(0x16161e), HeaderFG: rgb(0xc0caf5), SidebarBG: rgb(0x16161e),
		SidebarSel: rgb(0x283457), SidebarAct: rgb(0x1f2335), FileBarBG: rgb(0x1f2335),
		FileBarFG: rgb(0x7aa2f7), HunkBG: rgb(0x1b2030), HunkFG: rgb(0x7dcfff),
		LineNumFG: rgb(0x4a5272), AddBG: rgb(0x1e2f2a), AddStrongBG: rgb(0x2b4c3f), AddFG: rgb(0x9ece6a),
		DelBG: rgb(0x322026), DelStrongBG: rgb(0x552935), DelFG: rgb(0xf7768e),
		ModFG: rgb(0xe0af68), RenFG: rgb(0xbb9af7), Accent: rgb(0x7aa2f7), CursorBG: rgb(0x232638),
		SearchBG: rgb(0xe0af68), SearchFG: rgb(0x16161e),
		InfoBG: rgb(0x1f2c47), InfoFG: rgb(0x7aa2f7), WarnBG: rgb(0x362d1c), WarnFG: rgb(0xe0af68),
		ErrBG: rgb(0x3b1f27), ErrFG: rgb(0xf7768e),
		FooterBG: rgb(0x16161e), FooterFG: rgb(0xa9b1d6),
	},
	"catppuccin-mocha": {
		Name: "catppuccin-mocha", ChromaStyle: "catppuccin-mocha",
		BG: rgb(0x1e1e2e), FG: rgb(0xcdd6f4), Muted: rgb(0x6c7086), Border: rgb(0x313244),
		HeaderBG: rgb(0x181825), HeaderFG: rgb(0xcdd6f4), SidebarBG: rgb(0x181825),
		SidebarSel: rgb(0x313244), SidebarAct: rgb(0x24273a), FileBarBG: rgb(0x24273a),
		FileBarFG: rgb(0x89b4fa), HunkBG: rgb(0x1f2335), HunkFG: rgb(0x89dceb),
		LineNumFG: rgb(0x585b70), AddBG: rgb(0x1f3028), AddStrongBG: rgb(0x31523f), AddFG: rgb(0xa6e3a1),
		DelBG: rgb(0x331f27), DelStrongBG: rgb(0x592b3b), DelFG: rgb(0xf38ba8),
		ModFG: rgb(0xf9e2af), RenFG: rgb(0xcba6f7), Accent: rgb(0x89b4fa), CursorBG: rgb(0x272a3c),
		SearchBG: rgb(0xf9e2af), SearchFG: rgb(0x11111b),
		InfoBG: rgb(0x21304d), InfoFG: rgb(0x89b4fa), WarnBG: rgb(0x383121), WarnFG: rgb(0xf9e2af),
		ErrBG: rgb(0x3b2029), ErrFG: rgb(0xf38ba8),
		FooterBG: rgb(0x181825), FooterFG: rgb(0xbac2de),
	},
	"catppuccin-latte": {
		Name: "catppuccin-latte", ChromaStyle: "catppuccin-latte", Light: true,
		BG: rgb(0xeff1f5), FG: rgb(0x4c4f69), Muted: rgb(0x7c7f93), Border: rgb(0xbcc0cc),
		HeaderBG: rgb(0xe6e9ef), HeaderFG: rgb(0x4c4f69), SidebarBG: rgb(0xe6e9ef),
		SidebarSel: rgb(0xccd0da), SidebarAct: rgb(0xdce0e8), FileBarBG: rgb(0xdce0e8),
		FileBarFG: rgb(0x1e66f5), HunkBG: rgb(0xdbe8f8), HunkFG: rgb(0x04a5e5),
		LineNumFG: rgb(0x9ca0b0), AddBG: rgb(0xddf2e2), AddStrongBG: rgb(0xb4e2be), AddFG: rgb(0x40a02b),
		DelBG: rgb(0xf6dfe4), DelStrongBG: rgb(0xebb8c4), DelFG: rgb(0xd20f39),
		ModFG: rgb(0xdf8e1d), RenFG: rgb(0x8839ef), Accent: rgb(0x1e66f5), CursorBG: rgb(0xe4e7ee),
		SearchBG: rgb(0xf9e2af), SearchFG: rgb(0x4c4f69),
		InfoBG: rgb(0xdbe8f8), InfoFG: rgb(0x1e66f5), WarnBG: rgb(0xf7ead2), WarnFG: rgb(0xdf8e1d),
		ErrBG: rgb(0xf6dfe4), ErrFG: rgb(0xd20f39),
		FooterBG: rgb(0xe6e9ef), FooterFG: rgb(0x5c5f77),
	},
	"nord": {
		Name: "nord", ChromaStyle: "nord",
		BG: rgb(0x2e3440), FG: rgb(0xd8dee9), Muted: rgb(0x616e88), Border: rgb(0x3b4252),
		HeaderBG: rgb(0x242933), HeaderFG: rgb(0xeceff4), SidebarBG: rgb(0x272c36),
		SidebarSel: rgb(0x434c5e), SidebarAct: rgb(0x3b4252), FileBarBG: rgb(0x3b4252),
		FileBarFG: rgb(0x88c0d0), HunkBG: rgb(0x333a47), HunkFG: rgb(0x81a1c1),
		LineNumFG: rgb(0x4c566a), AddBG: rgb(0x2e3d35), AddStrongBG: rgb(0x3e5948), AddFG: rgb(0xa3be8c),
		DelBG: rgb(0x3d2e32), DelStrongBG: rgb(0x5c363e), DelFG: rgb(0xbf616a),
		ModFG: rgb(0xebcb8b), RenFG: rgb(0xb48ead), Accent: rgb(0x88c0d0), CursorBG: rgb(0x363d4b),
		SearchBG: rgb(0xebcb8b), SearchFG: rgb(0x2e3440),
		InfoBG: rgb(0x304050), InfoFG: rgb(0x88c0d0), WarnBG: rgb(0x433d2e), WarnFG: rgb(0xebcb8b),
		ErrBG: rgb(0x452d32), ErrFG: rgb(0xbf616a),
		FooterBG: rgb(0x242933), FooterFG: rgb(0xd8dee9),
	},
	"gruvbox-dark": {
		Name: "gruvbox-dark", ChromaStyle: "gruvbox",
		BG: rgb(0x282828), FG: rgb(0xebdbb2), Muted: rgb(0x928374), Border: rgb(0x3c3836),
		HeaderBG: rgb(0x1d2021), HeaderFG: rgb(0xfbf1c7), SidebarBG: rgb(0x1d2021),
		SidebarSel: rgb(0x504945), SidebarAct: rgb(0x3c3836), FileBarBG: rgb(0x3c3836),
		FileBarFG: rgb(0x83a598), HunkBG: rgb(0x2d3332), HunkFG: rgb(0x8ec07c),
		LineNumFG: rgb(0x665c54), AddBG: rgb(0x2b3326), AddStrongBG: rgb(0x425236), AddFG: rgb(0xb8bb26),
		DelBG: rgb(0x3c2320), DelStrongBG: rgb(0x632f28), DelFG: rgb(0xfb4934),
		ModFG: rgb(0xfabd2f), RenFG: rgb(0xd3869b), Accent: rgb(0x83a598), CursorBG: rgb(0x32302f),
		SearchBG: rgb(0xfabd2f), SearchFG: rgb(0x1d2021),
		InfoBG: rgb(0x273536), InfoFG: rgb(0x83a598), WarnBG: rgb(0x42351e), WarnFG: rgb(0xfabd2f),
		ErrBG: rgb(0x472520), ErrFG: rgb(0xfb4934),
		FooterBG: rgb(0x1d2021), FooterFG: rgb(0xd5c4a1),
	},
	"dracula": {
		Name: "dracula", ChromaStyle: "dracula",
		BG: rgb(0x282a36), FG: rgb(0xf8f8f2), Muted: rgb(0x6272a4), Border: rgb(0x44475a),
		HeaderBG: rgb(0x21222c), HeaderFG: rgb(0xf8f8f2), SidebarBG: rgb(0x21222c),
		SidebarSel: rgb(0x44475a), SidebarAct: rgb(0x343746), FileBarBG: rgb(0x343746),
		FileBarFG: rgb(0x8be9fd), HunkBG: rgb(0x2f3347), HunkFG: rgb(0xbd93f9),
		LineNumFG: rgb(0x6272a4), AddBG: rgb(0x23382e), AddStrongBG: rgb(0x315442), AddFG: rgb(0x50fa7b),
		DelBG: rgb(0x3c242b), DelStrongBG: rgb(0x622f3c), DelFG: rgb(0xff5555),
		ModFG: rgb(0xf1fa8c), RenFG: rgb(0xff79c6), Accent: rgb(0xbd93f9), CursorBG: rgb(0x313442),
		SearchBG: rgb(0xf1fa8c), SearchFG: rgb(0x282a36),
		InfoBG: rgb(0x2a314a), InfoFG: rgb(0x8be9fd), WarnBG: rgb(0x3f3d26), WarnFG: rgb(0xf1fa8c),
		ErrBG: rgb(0x45262e), ErrFG: rgb(0xff5555),
		FooterBG: rgb(0x21222c), FooterFG: rgb(0xf8f8f2),
	},
	"one-dark-pro": {
		Name: "one-dark-pro", ChromaStyle: "onedark",
		BG: rgb(0x282c34), FG: rgb(0xabb2bf), Muted: rgb(0x5c6370), Border: rgb(0x3e4451),
		HeaderBG: rgb(0x21252b), HeaderFG: rgb(0xe6efff), SidebarBG: rgb(0x21252b),
		SidebarSel: rgb(0x323844), SidebarAct: rgb(0x2c313c), FileBarBG: rgb(0x2c313c),
		FileBarFG: rgb(0x61afef), HunkBG: rgb(0x243040), HunkFG: rgb(0x56b6c2),
		LineNumFG: rgb(0x4b5263), AddBG: rgb(0x233528), AddStrongBG: rgb(0x33523a), AddFG: rgb(0x98c379),
		DelBG: rgb(0x3a2427), DelStrongBG: rgb(0x5e3036), DelFG: rgb(0xe06c75),
		ModFG: rgb(0xe5c07b), RenFG: rgb(0xc678dd), Accent: rgb(0x61afef), CursorBG: rgb(0x2c313c),
		SearchBG: rgb(0xe5c07b), SearchFG: rgb(0x21252b),
		InfoBG: rgb(0x223348), InfoFG: rgb(0x61afef), WarnBG: rgb(0x3e3525), WarnFG: rgb(0xe5c07b),
		ErrBG: rgb(0x42262a), ErrFG: rgb(0xe06c75),
		FooterBG: rgb(0x21252b), FooterFG: rgb(0xabb2bf),
	},
	"solarized-dark": {
		Name: "solarized-dark", ChromaStyle: "solarized-dark",
		BG: rgb(0x002b36), FG: rgb(0x839496), Muted: rgb(0x586e75), Border: rgb(0x073642),
		HeaderBG: rgb(0x073642), HeaderFG: rgb(0xd5dfdf), SidebarBG: rgb(0x00212b),
		SidebarSel: rgb(0x073642), SidebarAct: rgb(0x042f3b), FileBarBG: rgb(0x073642),
		FileBarFG: rgb(0x268bd2), HunkBG: rgb(0x053340), HunkFG: rgb(0x2aa198),
		LineNumFG: rgb(0x586e75), AddBG: rgb(0x0e3727), AddStrongBG: rgb(0x1b4f33), AddFG: rgb(0x859900),
		DelBG: rgb(0x352223), DelStrongBG: rgb(0x5c2c2c), DelFG: rgb(0xdc322f),
		ModFG: rgb(0xb58900), RenFG: rgb(0x6c71c4), Accent: rgb(0x268bd2), CursorBG: rgb(0x073642),
		SearchBG: rgb(0xb58900), SearchFG: rgb(0x002b36),
		InfoBG: rgb(0x07384a), InfoFG: rgb(0x268bd2), WarnBG: rgb(0x362f0f), WarnFG: rgb(0xb58900),
		ErrBG: rgb(0x3c2020), ErrFG: rgb(0xdc322f),
		FooterBG: rgb(0x073642), FooterFG: rgb(0x93a1a1),
	},
	"goland-dark": {
		Name: "goland-dark", ChromaStyle: "onedark",
		BG: rgb(0x1e1f22), FG: rgb(0xbcbec4), Muted: rgb(0x6f737a), Border: rgb(0x393b40),
		HeaderBG: rgb(0x2b2d30), HeaderFG: rgb(0xdfe1e5), SidebarBG: rgb(0x25262a),
		SidebarSel: rgb(0x214283), SidebarAct: rgb(0x2b2d30), FileBarBG: rgb(0x2b2d30),
		FileBarFG: rgb(0x56a8f5), HunkBG: rgb(0x222938), HunkFG: rgb(0x56a8f5), HunkBtnBG: rgb(0x214283),
		LineNumFG: rgb(0x5a5d63), EmptyBG: rgb(0x25262a),
		AddBG: rgb(0x1f3326), AddStrongBG: rgb(0x2b5339), AddFG: rgb(0x6aab73),
		DelBG: rgb(0x382226), DelStrongBG: rgb(0x5e2d34), DelFG: rgb(0xf75464),
		ModFG: rgb(0xd5b778), RenFG: rgb(0xc77dba), Accent: rgb(0x56a8f5), CursorBG: rgb(0x26282e),
		SearchBG: rgb(0xd5b778), SearchFG: rgb(0x1e1f22),
		InfoBG: rgb(0x202d44), InfoFG: rgb(0x56a8f5), WarnBG: rgb(0x38301e), WarnFG: rgb(0xd5b778),
		ErrBG: rgb(0x3d2226), ErrFG: rgb(0xf75464),
		FooterBG: rgb(0x2b2d30), FooterFG: rgb(0xbcbec4),
	},
	"goland-light": {
		Name: "goland-light", ChromaStyle: "github", Light: true,
		BG: rgb(0xffffff), FG: rgb(0x1f2328), Muted: rgb(0x6c707e), Border: rgb(0xd3d5db),
		HeaderBG: rgb(0xebecf0), HeaderFG: rgb(0x1f2328), SidebarBG: rgb(0xf7f8fa),
		SidebarSel: rgb(0xd4e2ff), SidebarAct: rgb(0xebecf0), FileBarBG: rgb(0xf7f8fa),
		FileBarFG: rgb(0x0058cc), HunkBG: rgb(0xe8effd), HunkFG: rgb(0x0058cc),
		LineNumFG: rgb(0x8c909e), EmptyBG: rgb(0xf7f8fa),
		AddBG: rgb(0xe6f7ed), AddStrongBG: rgb(0xb5e8c8), AddFG: rgb(0x067d17),
		DelBG: rgb(0xffecee), DelStrongBG: rgb(0xffc7cc), DelFG: rgb(0xc7222d),
		ModFG: rgb(0x9e5c00), RenFG: rgb(0x871094), Accent: rgb(0x3574f0), CursorBG: rgb(0xf5f8fe),
		SearchBG: rgb(0xffe959), SearchFG: rgb(0x1f2328),
		InfoBG: rgb(0xe8effd), InfoFG: rgb(0x0058cc), WarnBG: rgb(0xfff4d6), WarnFG: rgb(0x9e5c00),
		ErrBG: rgb(0xffecee), ErrFG: rgb(0xc7222d),
		FooterBG: rgb(0xebecf0), FooterFG: rgb(0x494b57),
	},
	"mono": {
		Name: "mono", ChromaStyle: "bw",
		BG: tcell.ColorDefault, FG: tcell.ColorDefault, Muted: tcell.ColorGray, Border: tcell.ColorDarkGray,
		HeaderBG: tcell.ColorDarkSlateGray, HeaderFG: tcell.ColorWhite, SidebarBG: tcell.ColorDefault,
		SidebarSel: tcell.ColorDarkSlateGray, SidebarAct: tcell.ColorDefault, FileBarBG: tcell.ColorDarkSlateGray,
		FileBarFG: tcell.ColorWhite, HunkBG: tcell.ColorDefault, HunkFG: tcell.ColorSilver,
		LineNumFG: tcell.ColorGray, EmptyBG: tcell.ColorDefault,
		AddBG: tcell.ColorDefault, AddGutterBG: tcell.ColorDefault, AddGutterFG: tcell.ColorGreen, AddStrongBG: tcell.ColorDarkGreen, AddFG: tcell.ColorGreen,
		DelBG: tcell.ColorDefault, DelGutterBG: tcell.ColorDefault, DelGutterFG: tcell.ColorRed, DelStrongBG: tcell.ColorDarkRed, DelFG: tcell.ColorRed,
		ModFG: tcell.ColorYellow, RenFG: tcell.ColorPurple, Accent: tcell.ColorWhite, CursorBG: tcell.ColorDarkSlateGray,
		SearchBG: tcell.ColorYellow, SearchFG: tcell.ColorBlack,
		InfoBG: tcell.ColorDefault, InfoFG: tcell.ColorBlue, WarnBG: tcell.ColorDefault, WarnFG: tcell.ColorYellow,
		ErrBG: tcell.ColorDefault, ErrFG: tcell.ColorRed,
		FooterBG: tcell.ColorDarkSlateGray, FooterFG: tcell.ColorWhite,
	},
}

// IsBuiltIn reports whether id matches a built-in theme ID, legacy alias, or "omarchy".
func IsBuiltIn(id string) bool {
	id = strings.TrimSpace(strings.ToLower(id))
	if id == "" {
		return false
	}
	if id == OmarchyThemeID || id == SystemThemeID {
		return true
	}
	if _, ok := catalog[id]; ok {
		return true
	}
	if _, ok := extraCatalog[id]; ok {
		return true
	}
	_, ok := aliases[id]
	return ok
}

// Resolve returns a theme by id or alias, falling back to DefaultThemeID.
func Resolve(id string) Theme {
	id = strings.TrimSpace(strings.ToLower(id))
	if id == "" {
		return fillDerivedColors(catalog[DefaultThemeID])
	}
	if id == SystemThemeID {
		if info, ok := LoadSystem(); ok {
			return info.Theme
		}
		return fillDerivedColors(catalog[DefaultThemeID])
	}
	if t, ok := catalog[id]; ok {
		return fillDerivedColors(t)
	}
	if t, ok := resolveExtraTheme(id); ok {
		return t
	}
	if canonical, ok := aliases[id]; ok {
		id = canonical
	}
	if id == OmarchyThemeID {
		if th, ok := LoadOmarchy(); ok {
			return th
		}
		return fillDerivedColors(catalog[DefaultThemeID])
	}
	if t, ok := catalog[id]; ok {
		return fillDerivedColors(t)
	}
	if t, ok := resolveExtraTheme(id); ok {
		return t
	}
	return fillDerivedColors(catalog[DefaultThemeID])
}

func fillDerivedColors(t Theme) Theme {
	if t.Name == "mono" {
		return t
	}
	calibrateWordHighlight(&t)
	if t.EmptyBG == 0 {
		t.EmptyBG = t.HeaderBG
	}
	if t.AddGutterBG == 0 {
		t.AddGutterBG = blendColor(t.AddBG, t.AddStrongBG, 45)
	}
	if t.DelGutterBG == 0 {
		t.DelGutterBG = blendColor(t.DelBG, t.DelStrongBG, 45)
	}
	if t.AddGutterFG == 0 {
		t.AddGutterFG = blendColor(t.LineNumFG, t.AddFG, 50)
	}
	if t.DelGutterFG == 0 {
		t.DelGutterFG = blendColor(t.LineNumFG, t.DelFG, 50)
	}
	if t.HunkBtnBG == 0 {
		t.HunkBtnBG = t.SidebarSel
	}
	return t
}

func blendColor(a, b tcell.Color, pctB int32) tcell.Color {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	if ar < 0 || br < 0 {
		return a
	}
	pctA := 100 - pctB
	r := (ar*pctA + br*pctB) / 100
	g := (ag*pctA + bg*pctB) / 100
	bl := (ab*pctA + bb*pctB) / 100
	return tcell.NewRGBColor(r, g, bl)
}

// IDs returns all canonical built-in theme IDs (and "omarchy" when available).
func IDs() []string {
	out := make([]string, 0, len(catalog)+len(extraCatalog)+1)
	for k := range catalog {
		out = append(out, k)
	}
	for k := range extraCatalog {
		out = append(out, k)
	}
	if HasOmarchy() {
		out = append(out, OmarchyThemeID)
	}
	slices.Sort(out)
	return out
}

// TrueColorFG returns an ANSI 24-bit foreground escape sequence for c.
func TrueColorFG(c tcell.Color) string {
	r, g, b := c.RGB()
	if r < 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
}

// TrueColorBG returns an ANSI 24-bit background escape sequence for c.
func TrueColorBG(c tcell.Color) string {
	r, g, b := c.RGB()
	if r < 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, b)
}

func rgb(hex int32) tcell.Color {
	return tcell.NewHexColor(hex)
}
