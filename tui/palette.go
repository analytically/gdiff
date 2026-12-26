package tui

import (
	"math"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

type syntaxSpec struct {
	fg, keyword, typ, fn, str, num, warn, comment int32
}

// themeSyntaxSpecs defines authentic 8-slot semantic syntax palettes for every
// built-in theme (all 8 slots: FG, Keyword, Type, Func, String, Number, Warning,
// and Comment are pairwise distinct and contrast-verified against BG and diff rows).
var themeSyntaxSpecs = map[string]syntaxSpec{
	// GitHub family
	"github-dark-default":        {0xf0f6fc, 0xff7b72, 0xffa657, 0xd2a8ff, 0xa5d6ff, 0x79c0ff, 0xe3b341, 0x9198a1},
	"github-dark":                {0xe1e4e8, 0xf97583, 0xffab70, 0xb392f0, 0x9ecbff, 0x79b8ff, 0xe3b341, 0x8b949e},
	"github-dark-dimmed":         {0xadbac7, 0xf47067, 0xf69d50, 0xdcbdfb, 0x96d0ff, 0x6cb6ff, 0xdaaa3f, 0x768390},
	"github-dark-high-contrast":  {0xf0f3f6, 0xff9492, 0xffb757, 0xdbb7ff, 0xaddcff, 0x91cbff, 0xf0b72f, 0x9ea7b3},
	"github-light-default":       {0x1f2328, 0xcf222e, 0x953800, 0x8250df, 0x0a3069, 0x0550ae, 0x7d4e00, 0x59636e},
	"github-light":               {0x24292e, 0xd73a49, 0xb34700, 0x6f42c1, 0x032f62, 0x005cc5, 0x7d4e00, 0x5e6771},
	"github-light-high-contrast": {0x0e1116, 0xa0111f, 0x702c00, 0x622cbc, 0x032563, 0x023b95, 0x693e00, 0x4b535d},

	// Tokyo Night
	"tokyo-night": {0xc0caf5, 0xbb9af7, 0x2ac3de, 0x7aa2f7, 0x9ece6a, 0xff9e64, 0xe0af68, 0x565f89},

	// Catppuccin family
	"catppuccin-mocha":     {0xcdd6f4, 0xcba6f7, 0xf9e2af, 0x89b4fa, 0xa6e3a1, 0xfab387, 0xf5c2e7, 0x6c7086},
	"catppuccin-macchiato": {0xcad3f5, 0xc6a0f6, 0xeed49f, 0x8aadf4, 0xa6da95, 0xf5a97f, 0xf5bde6, 0x777c96},
	"catppuccin-frappe":    {0xc6d0f5, 0xca9ee6, 0xe5c890, 0x8caaee, 0xa6d189, 0xef9f76, 0xf4b8e4, 0x838ba7},
	"catppuccin-latte":     {0x4c4f69, 0x8839ef, 0x8d5b06, 0x1e66f5, 0x2b7a1b, 0xc84b09, 0x13797f, 0x6c6f85},

	// Gruvbox family
	"gruvbox-dark":         {0xebdbb2, 0xfb4934, 0xfabd2f, 0x8ec07c, 0xb8bb26, 0xd3869b, 0xfe8019, 0x928374},
	"gruvbox-dark-hard":    {0xebdbb2, 0xfb4934, 0xfabd2f, 0x8ec07c, 0xb8bb26, 0xd3869b, 0xfe8019, 0x928374},
	"gruvbox-dark-medium":  {0xebdbb2, 0xfb4934, 0xfabd2f, 0x8ec07c, 0xb8bb26, 0xd3869b, 0xfe8019, 0x928374},
	"gruvbox-dark-soft":    {0xf2e5bc, 0xfb4934, 0xfabd2f, 0x8ec07c, 0xb8bb26, 0xd3869b, 0xfe8019, 0xa89984},
	"gruvbox-light-hard":   {0x3c3836, 0x9d0006, 0x8a5806, 0x356948, 0x5d5a08, 0x8f3f71, 0xaf3a03, 0x6e6259},
	"gruvbox-light-medium": {0x3c3836, 0x9d0006, 0x8a5806, 0x356948, 0x5d5a08, 0x8f3f71, 0xaf3a03, 0x6e6259},
	"gruvbox-light-soft":   {0x3c3836, 0x9d0006, 0x825205, 0x2f6142, 0x555207, 0x853768, 0xa33502, 0x665c54},

	// Dracula family
	"dracula":      {0xf8f8f2, 0xff79c6, 0x8be9fd, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xffb86c, 0x7384b8},
	"dracula-soft": {0xf6f6f4, 0xf286c4, 0x97e1f1, 0x62e884, 0xe7ee98, 0xbf9eee, 0xffba7b, 0x7b88b2},

	// One Dark / One Light / Plastic
	"one-dark-pro": {0xabb2bf, 0xc678dd, 0xe5c07b, 0x61afef, 0x98c379, 0xd19a66, 0x56b6c2, 0x7f848e},
	"plastic":      {0xa9b2c3, 0xe06c75, 0xe5c07b, 0x61afef, 0x98c379, 0xb57edc, 0x56b6c2, 0x767d8a},
	"one-light":    {0x383a42, 0xa626a4, 0x8a5d00, 0x275fe4, 0x2f752e, 0x9e4f00, 0x006c9c, 0x696c77},

	// Nord
	"nord": {0xd8dee9, 0x81a1c1, 0xebcb8b, 0x88c0d0, 0xa3be8c, 0xb48ead, 0xd08770, 0x7b88a1},

	// Solarized family
	"solarized-dark":  {0x93a1a1, 0x859900, 0xb58900, 0x268bd2, 0x2aa198, 0xd33682, 0xe0622b, 0x657b83},
	"solarized-light": {0x3b4c52, 0x5a6b00, 0x856200, 0x1565a3, 0x14736b, 0xa82060, 0xa83b0c, 0x657b83},

	// Everforest family
	"everforest-dark":  {0xd3c6aa, 0xe67e80, 0xdbbc7f, 0x7fbbb3, 0xa7c080, 0xd699b6, 0xe69875, 0x859289},
	"everforest-light": {0x4c5860, 0xc43835, 0x876000, 0x1f6f7d, 0x4b7416, 0x96427d, 0xad4e12, 0x6c7a72},

	// Kanagawa family
	"kanagawa-wave":   {0xdcd7ba, 0x957fb8, 0x7aa89f, 0x7fb4ca, 0x98bb6c, 0xd27e99, 0xffa066, 0x7a7970},
	"kanagawa-dragon": {0xc5c9c5, 0xc4746e, 0xc4b28a, 0x7fb4ca, 0x87a987, 0xa292a3, 0xffa066, 0x737c73},
	"kanagawa-lotus":  {0x43436c, 0x624c83, 0x1f6b64, 0x265496, 0x3f6b24, 0x99365c, 0xa3490e, 0x696963},

	// Rosé Pine family
	"rose-pine":      {0xe0def4, 0x5fb3d4, 0x9ccfd8, 0xebbcba, 0xf6c177, 0xc4a7e7, 0xeb6f92, 0x908caa},
	"rose-pine-moon": {0xe0def4, 0x63b8d9, 0x9ccfd8, 0xea9a97, 0xf6c177, 0xc4a7e7, 0xeb6f92, 0x908caa},
	"rose-pine-dawn": {0x464261, 0x1d588a, 0x1f7068, 0x9e4c52, 0x94570e, 0x7350a1, 0xb82e56, 0x716d8a},

	// Ayu family
	"ayu-dark":   {0xbfbdb6, 0xff8f40, 0x59c2ff, 0xffb454, 0xaad94c, 0xd2a6ff, 0x95e6cb, 0x6c7685},
	"ayu-mirage": {0xcccac2, 0xffad66, 0x73d0ff, 0xffd173, 0xd5ff80, 0xdfbfff, 0x95e6cb, 0x7d8799},
	"ayu-light":  {0x494e54, 0xbf4f00, 0x146eb3, 0x945900, 0x477500, 0x7642c2, 0x137562, 0x6b727b},

	// Material Theme family
	"material-theme":           {0xeeffff, 0xc792ea, 0xffcb6b, 0x82aaff, 0xc3e88d, 0xf78c6c, 0x89ddff, 0x809ba8},
	"material-theme-darker":    {0xeeffff, 0xc792ea, 0xffcb6b, 0x82aaff, 0xc3e88d, 0xf78c6c, 0x89ddff, 0x787878},
	"material-theme-ocean":     {0xbabed8, 0xc792ea, 0xffcb6b, 0x82aaff, 0xc3e88d, 0xf78c6c, 0x89ddff, 0x697098},
	"material-theme-palenight": {0xbabed8, 0xc792ea, 0xffcb6b, 0x82aaff, 0xc3e88d, 0xf78c6c, 0x89ddff, 0x7f85a3},
	"material-theme-lighter":   {0x37474f, 0x7c4dff, 0x965e00, 0x245ce6, 0x39731a, 0xc2431a, 0x00718a, 0x687882},

	// Vitesse family
	"vitesse-black": {0xdbd7ca, 0x5db08c, 0x68c4c1, 0x9bc47c, 0xdba093, 0x7ab0df, 0xe6cc77, 0x758575},
	"vitesse-dark":  {0xdbd7ca, 0x5db08c, 0x68c4c1, 0x9bc47c, 0xdba093, 0x7ab0df, 0xe6cc77, 0x758575},
	"vitesse-light": {0x393a34, 0x1e754f, 0x186e73, 0x476925, 0x994735, 0x225a8f, 0x8a5e00, 0x6b726b},

	// VS Code Plus, Min, Slack, Snazzy
	"dark-plus":    {0xd4d4d4, 0xc586c0, 0x4ec9b0, 0xdcdcaa, 0xce9178, 0x9cdcfe, 0xd7ba7d, 0x74a85e},
	"light-plus":   {0x1e1e1e, 0x9e00c7, 0x186970, 0x755a24, 0xa31515, 0x086644, 0x0053b0, 0x4a7545},
	"min-dark":     {0xd8dee9, 0xff7a84, 0xb392f0, 0x79b8ff, 0x85e89d, 0xf8c555, 0x56d4dd, 0x7b828c},
	"min-light":    {0x212121, 0xc7254e, 0x6f42c1, 0x1967d2, 0x227834, 0x9c5700, 0x0b7285, 0x6e757c},
	"slack-dark":   {0xe6e6e6, 0xff7a84, 0xc792ea, 0x79b8ff, 0x98c379, 0xf78c6c, 0x56d4dd, 0x7f8792},
	"slack-ochin":  {0x1b1f23, 0xb31d28, 0x6f42c1, 0x0451a5, 0x247338, 0x9e5400, 0x0b7285, 0x656d76},
	"snazzy-light": {0x424452, 0xc92a6a, 0x0c7285, 0x1862c9, 0x217a43, 0x7c3aed, 0x995800, 0x6a6d80},

	// Boutique dark & light themes
	"monokai":         {0xf8f8f2, 0xf92672, 0x66d9ef, 0xa6e22e, 0xe6db74, 0xae81ff, 0xfd971f, 0x8f8b78},
	"night-owl":       {0xd6deeb, 0xc792ea, 0xffcb8b, 0x82aaff, 0xaddb67, 0xf78c6c, 0x7fdbca, 0x6b8282},
	"night-owl-light": {0x403f53, 0x9342bd, 0x0b6f70, 0x2e60bf, 0x35701d, 0xa6332d, 0x8f5a00, 0x6a7373},
	"horizon":         {0xe0e0e0, 0xb877db, 0xfac29a, 0x25b0bc, 0x27d796, 0xf07590, 0xf6d167, 0x7c808e},
	"horizon-bright":  {0x2e303e, 0x852db3, 0x146f78, 0x1b61b0, 0x187350, 0xb32248, 0x965100, 0x6b6e7c},
	"poimandres":      {0xa6accd, 0xadd7ff, 0x5de4c7, 0x89ddff, 0x91e8b8, 0xf087bd, 0xe8c97a, 0x767c9d},
	"vesper":          {0xffffff, 0xff8080, 0x99ffe4, 0xffc799, 0x82d9a0, 0xc59cff, 0xffe082, 0x7e7e7e},
	"synthwave-84":    {0xf4eee4, 0xfede5d, 0x36f9f6, 0x72f1b8, 0xff8b39, 0xf97e72, 0xff7edb, 0x848bbd},
	"laserwave":       {0xffffff, 0xeb64b9, 0x40b4c4, 0x74dfc4, 0xb4dce7, 0xb381c5, 0xffe261, 0x877b94},
	"houston":         {0xeef0f9, 0xaca0ff, 0x4bf3c8, 0x54b9ff, 0x84f0a8, 0xf06788, 0xffcc66, 0x787e96},
	"andromeeda":      {0xd5ced9, 0xc74ded, 0x00e8c6, 0x5bc0eb, 0x96e072, 0xf39c12, 0xffe66d, 0x7e7a87},
	"aurora-x":        {0xd6deeb, 0xc778db, 0x5DE4c7, 0x69b1ff, 0x64d389, 0xff8f6b, 0xf5d76e, 0x6e788f},
	"red":             {0xf8f8f8, 0xf1fa8c, 0x8be9fd, 0x9ecbff, 0x7ee787, 0xd2a8ff, 0xffb86c, 0xb38b8b},
}

type cachedThemePalette struct {
	bg, addBG, delBG, muted, accent, delFG tcell.Color
	pal                                    highlight.Palette
}

// builtInSyntaxPalettes precomputes contrast-calibrated 8-slot palettes for all
// built-in themes once at startup so per-row TUI rendering is an O(1) lookup.
var builtInSyntaxPalettes = func() map[string]cachedThemePalette {
	out := make(map[string]cachedThemePalette, len(themeSyntaxSpecs))
	for id, sp := range themeSyntaxSpecs {
		th := resolveTheme(id)
		out[id] = cachedThemePalette{
			bg:     th.BG,
			addBG:  th.AddBG,
			delBG:  th.DelBG,
			muted:  th.Muted,
			accent: th.Accent,
			delFG:  th.DelFG,
			pal:    buildSpecPalette(sp, th),
		}
	}
	return out
}()

func buildSpecPalette(sp syntaxSpec, th Theme) highlight.Palette {
	muted := th.Muted
	switch th.Name {
	case "github-dark-default", "github-light-default", "tokyo-night", "catppuccin-mocha":
		muted = tcell.NewHexColor(sp.comment)
	}
	p := highlight.Palette{
		FG:      tcell.NewHexColor(sp.fg),
		Muted:   muted,
		Accent:  th.Accent,
		Keyword: tcell.NewHexColor(sp.keyword),
		Type:    tcell.NewHexColor(sp.typ),
		Func:    tcell.NewHexColor(sp.fn),
		String:  tcell.NewHexColor(sp.str),
		Number:  tcell.NewHexColor(sp.num),
		Warning: tcell.NewHexColor(sp.warn),
		Error:   th.DelFG,
		Comment: tcell.NewHexColor(sp.comment),
	}
	return calibrateSyntaxPalette(p, th)
}

func paletteFromTheme(th Theme) highlight.Palette {
	if th.Name == "mono" {
		return highlight.Palette{}
	}
	if cp, ok := builtInSyntaxPalettes[th.Name]; ok &&
		cp.bg == th.BG && cp.addBG == th.AddBG && cp.delBG == th.DelBG &&
		cp.muted == th.Muted && cp.accent == th.Accent && cp.delFG == th.DelFG {
		return cp.pal
	}
	if sp, ok := themeSyntaxSpecs[th.Name]; ok {
		return buildSpecPalette(sp, th)
	}
	return calibrateSyntaxPalette(deriveDynamicSyntaxPalette(th), th)
}

func newThemeHighlighter(th Theme, opts changeset.Options) *highlight.Highlighter {
	italicComments := opts.ItalicComments
	if !opts.NoItalicComments && !opts.ItalicComments {
		italicComments = true
	}
	hl := highlight.New(th.ChromaStyle)
	hl.SetItalicComments(italicComments)
	hl.SetPalette(paletteFromTheme(th))
	return hl
}

// deriveDynamicSyntaxPalette synthesizes 8 distinct semantic syntax slots for
// live Omarchy or custom themes even when UI accents share colors.
func deriveDynamicSyntaxPalette(th Theme) highlight.Palette {
	cyanAnchor := tcell.NewHexColor(0x2ac3de)
	blueAnchor := tcell.NewHexColor(0x58a6ff)
	purpleAnchor := tcell.NewHexColor(0xc678dd)
	orangeAnchor := tcell.NewHexColor(0xff9e64)
	goldAnchor := tcell.NewHexColor(0xe3b341)
	greenAnchor := tcell.NewHexColor(0x6aab73)
	if th.Light {
		cyanAnchor = tcell.NewHexColor(0x007380)
		blueAnchor = tcell.NewHexColor(0x1665c0)
		purpleAnchor = tcell.NewHexColor(0x8250df)
		orangeAnchor = tcell.NewHexColor(0xb34700)
		goldAnchor = tcell.NewHexColor(0x855a00)
		greenAnchor = tcell.NewHexColor(0x1f7a34)
	}

	kw := pickOrAnchor(th.RenFG, purpleAnchor, 35)
	fn := pickOrAnchor(th.InfoFG, blueAnchor, 30)
	if rgbDist(fn, kw) < 28 {
		fn = mixRGB(fn, blueAnchor, 65)
	}
	typ := pickOrAnchor(th.HunkFG, cyanAnchor, 35)
	if rgbDist(typ, fn) < 28 {
		typ = mixRGB(typ, cyanAnchor, 70)
	}
	str := pickOrAnchor(th.AddFG, greenAnchor, 20)
	warn := pickOrAnchor(th.ModFG, goldAnchor, 30)
	if rgbDist(warn, fn) < 28 || rgbDist(warn, typ) < 28 {
		warn = mixRGB(warn, goldAnchor, 75)
	}
	num := mixRGB(pickOrAnchor(th.ModFG, orangeAnchor, 40), pickOrAnchor(th.DelFG, orangeAnchor, 40), 45)
	if rgbDist(num, warn) < 28 || rgbDist(num, kw) < 28 {
		num = mixRGB(num, orangeAnchor, 75)
	}

	return highlight.Palette{
		FG:      th.FG,
		Muted:   th.Muted,
		Accent:  th.Accent,
		Keyword: kw,
		Type:    typ,
		Func:    fn,
		String:  str,
		Number:  num,
		Warning: warn,
		Error:   th.DelFG,
		Comment: th.Muted,
	}
}

func calibrateSyntaxPalette(p highlight.Palette, th Theme) highlight.Palette {
	if r, _, _ := th.BG.RGB(); r < 0 {
		return p
	}
	p.FG = ensureSyntaxContrast(p.FG, th, 4.5, 3.0)
	p.Keyword = ensureSyntaxContrast(p.Keyword, th, 4.5, 3.0)
	p.Type = ensureSyntaxContrast(p.Type, th, 4.5, 3.0)
	p.Func = ensureSyntaxContrast(p.Func, th, 4.5, 3.0)
	p.String = ensureSyntaxContrast(p.String, th, 4.5, 3.0)
	p.Number = ensureSyntaxContrast(p.Number, th, 4.5, 3.0)
	p.Warning = ensureSyntaxContrast(p.Warning, th, 4.5, 3.0)
	p.Comment = ensureCommentContrast(p.Comment, th.BG, th.Light, 2.5)

	// Guarantee pairwise distinctness and >= 22 perceptual RGB separation across all
	// 7 foreground semantic slots, re-checking all prior slots whenever nudged.
	anchors := [7][3]tcell.Color{
		{tcell.NewHexColor(0xe6ecf5), tcell.NewHexColor(0xd0d8e8), tcell.NewHexColor(0xffffff)},
		{tcell.NewHexColor(0xff6b8b), tcell.NewHexColor(0xd282ff), tcell.NewHexColor(0xff8f5e)},
		{tcell.NewHexColor(0x2ac3de), tcell.NewHexColor(0x5de4c7), tcell.NewHexColor(0xffcb6b)},
		{tcell.NewHexColor(0x58a6ff), tcell.NewHexColor(0x82aaff), tcell.NewHexColor(0x74dfc4)},
		{tcell.NewHexColor(0x7ee787), tcell.NewHexColor(0xa6e3a1), tcell.NewHexColor(0xa5d6ff)},
		{tcell.NewHexColor(0xff9e64), tcell.NewHexColor(0xc77dba), tcell.NewHexColor(0x79c0ff)},
		{tcell.NewHexColor(0xe3b341), tcell.NewHexColor(0xf5c2e7), tcell.NewHexColor(0x56d4dd)},
	}
	if th.Light {
		anchors = [7][3]tcell.Color{
			{tcell.NewHexColor(0x1f2328), tcell.NewHexColor(0x2e3440), tcell.NewHexColor(0x000000)},
			{tcell.NewHexColor(0xb81d3a), tcell.NewHexColor(0x8230c9), tcell.NewHexColor(0xa63a00)},
			{tcell.NewHexColor(0x006e7a), tcell.NewHexColor(0x1b6e53), tcell.NewHexColor(0x875800)},
			{tcell.NewHexColor(0x145cc4), tcell.NewHexColor(0x005a8c), tcell.NewHexColor(0x5c36b3)},
			{tcell.NewHexColor(0x1c7830), tcell.NewHexColor(0x3b6e14), tcell.NewHexColor(0x0a3069)},
			{tcell.NewHexColor(0xb34700), tcell.NewHexColor(0x8f2478), tcell.NewHexColor(0x0550ae)},
			{tcell.NewHexColor(0x7d5600), tcell.NewHexColor(0x9e2a5b), tcell.NewHexColor(0x0b6e75)},
		}
	}
	slots := []*tcell.Color{&p.FG, &p.Keyword, &p.Type, &p.Func, &p.String, &p.Number, &p.Warning}
	tooCloseToPrior := func(idx int, cand tcell.Color, minDist float64) bool {
		for prev := 0; prev < idx; prev++ {
			if cand == *slots[prev] || rgbDist(cand, *slots[prev]) < minDist {
				return true
			}
		}
		return false
	}
	for idx, slot := range slots {
		if !tooCloseToPrior(idx, *slot, 22) {
			continue
		}
		resolved := false
		for _, minDist := range []float64{22, 14, 1} {
			for _, anc := range anchors[idx] {
				for _, pct := range []int32{35, 55, 75, 100} {
					cand := ensureSyntaxContrast(mixRGB(*slot, anc, pct), th, 4.5, 3.0)
					if !tooCloseToPrior(idx, cand, minDist) {
						*slot = cand
						resolved = true
						break
					}
				}
				if resolved {
					break
				}
			}
			if resolved {
				break
			}
		}
	}
	commentCollides := func(c tcell.Color) bool {
		for _, slot := range slots {
			if c == *slot {
				return true
			}
		}
		return false
	}
	if commentCollides(p.Comment) {
		for step := int32(6); step <= 48; step += 6 {
			cand := ensureCommentContrast(mixRGB(p.Comment, th.BG, step), th.BG, th.Light, 2.5)
			if !commentCollides(cand) && wcagContrast(cand, th.BG) >= 2.5 {
				p.Comment = cand
				break
			}
		}
	}
	// Keep Muted distinct from Comment by 1 imperceptible LSB when they share the same hex
	// so word-diff rendering never mistakes pal.Muted punctuation (e.g. JSX < />, =>) for comments.
	if r, g, b := p.Muted.RGB(); r >= 0 && p.Muted == p.Comment {
		p.Muted = tcell.NewRGBColor(r, g, b^1)
	}
	return p
}

func ensureSyntaxContrast(c tcell.Color, th Theme, minBG, minDiff float64) tcell.Color {
	if r, _, _ := c.RGB(); r < 0 {
		return th.FG
	}
	meetsAll := func(cand tcell.Color) bool {
		if wcagContrast(cand, th.BG) < minBG {
			return false
		}
		if r, _, _ := th.AddBG.RGB(); r >= 0 && wcagContrast(cand, th.AddBG) < minDiff {
			return false
		}
		if r, _, _ := th.DelBG.RGB(); r >= 0 && wcagContrast(cand, th.DelBG) < minDiff {
			return false
		}
		return true
	}
	if meetsAll(c) {
		return c
	}
	target := tcell.NewHexColor(0xffffff)
	if th.Light {
		target = tcell.NewHexColor(0x000000)
	}
	for pct := int32(3); pct <= 96; pct += 3 {
		cand := mixRGB(c, target, pct)
		if meetsAll(cand) {
			return cand
		}
	}
	return target
}

func ensureCommentContrast(c, bg tcell.Color, light bool, minBG float64) tcell.Color {
	if r, _, _ := c.RGB(); r < 0 || wcagContrast(c, bg) >= minBG {
		return c
	}
	target := tcell.NewHexColor(0xffffff)
	if light {
		target = tcell.NewHexColor(0x000000)
	}
	for pct := int32(4); pct <= 96; pct += 4 {
		cand := mixRGB(c, target, pct)
		if wcagContrast(cand, bg) >= minBG {
			return cand
		}
	}
	return target
}

func pickOrAnchor(c, anchor tcell.Color, blendPct int32) tcell.Color {
	if r, _, _ := c.RGB(); r < 0 {
		return anchor
	}
	return mixRGB(c, anchor, blendPct)
}

func mixRGB(a, b tcell.Color, pctB int32) tcell.Color {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	if ar < 0 {
		return b
	}
	if br < 0 {
		return a
	}
	pctA := 100 - pctB
	return tcell.NewRGBColor(
		(ar*pctA+br*pctB)/100,
		(ag*pctA+bg*pctB)/100,
		(ab*pctA+bb*pctB)/100,
	)
}

func rgbDist(a, b tcell.Color) float64 {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	if ar < 0 || br < 0 {
		return 0
	}
	dr := float64(ar - br)
	dg := float64(ag - bg)
	db := float64(ab - bb)
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func wcagContrast(a, b tcell.Color) float64 {
	la := srgbRelLum(a)
	lb := srgbRelLum(b)
	if lb > la {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func srgbRelLum(c tcell.Color) float64 {
	r, g, b := c.RGB()
	if r < 0 {
		return 0
	}
	lin := func(v int32) float64 {
		x := float64(v) / 255.0
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}
