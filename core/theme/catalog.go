package theme

import "github.com/gdamore/tcell/v2"

type themeSpec struct {
	chroma string
	bg     int32
	fg     int32
	add    int32
	del    int32
	mod    int32
}

// extraCatalog contains additional bundled themes not hand-tuned in theme.go,
// derived via deriveTheme for WCAG AA contrast.
var extraCatalog = map[string]themeSpec{
	"andromeeda":                 {chroma: "github-dark", bg: 0x23262e, fg: 0xd5ced9, add: 0x9bc53d, del: 0xfc644d, mod: 0x5bc0eb},
	"aurora-x":                   {chroma: "github-dark", bg: 0x07090f, fg: 0, add: 0x64d389, del: 0xdd5074, mod: 0xc778db},
	"ayu-dark":                   {chroma: "github-dark", bg: 0x10141c, fg: 0xbfbdb6, add: 0x70bf56, del: 0xf26d78, mod: 0x73b8ff},
	"ayu-light":                  {chroma: "github", bg: 0xfcfcfc, fg: 0x5c6166, add: 0x6cbf43, del: 0xff7383, mod: 0x478acc},
	"ayu-mirage":                 {chroma: "github-dark", bg: 0x242936, fg: 0xcccac2, add: 0x87d96c, del: 0xf27983, mod: 0x80bfff},
	"catppuccin-frappe":          {chroma: "catppuccin-frappe", bg: 0x303446, fg: 0xc6d0f5, add: 0xa6d189, del: 0xe78284, mod: 0xe5c890},
	"catppuccin-macchiato":       {chroma: "catppuccin-macchiato", bg: 0x24273a, fg: 0xcad3f5, add: 0xa6da95, del: 0xed8796, mod: 0xeed49f},
	"dark-plus":                  {chroma: "github-dark", bg: 0x1e1e1e, fg: 0xd4d4d4, add: 0, del: 0, mod: 0},
	"dracula-soft":               {chroma: "dracula", bg: 0x282a36, fg: 0xf6f6f4, add: 0x50fa7b, del: 0xff5555, mod: 0x8be9fd},
	"everforest-dark":            {chroma: "github-dark", bg: 0x2d353b, fg: 0xd3c6aa, add: 0x899c40, del: 0xda6362, mod: 0x5a93a2},
	"everforest-light":           {chroma: "github", bg: 0xfdf6e3, fg: 0x5c6a72, add: 0x8da101, del: 0xf1706f, mod: 0x3a94c5},
	"github-dark":                {chroma: "github-dark", bg: 0x24292e, fg: 0xe1e4e8, add: 0x28a745, del: 0xea4a5a, mod: 0x2188ff},
	"github-dark-dimmed":         {chroma: "github-dark", bg: 0x22272e, fg: 0xadbac7, add: 0x46954a, del: 0xe5534b, mod: 0xae7c14},
	"github-dark-high-contrast":  {chroma: "github-dark", bg: 0x0a0c10, fg: 0xf0f3f6, add: 0x09b43a, del: 0xff6a69, mod: 0xe09b13},
	"github-light":               {chroma: "github", bg: 0xffffff, fg: 0x24292e, add: 0x28a745, del: 0xd73a49, mod: 0x2188ff},
	"github-light-high-contrast": {chroma: "github", bg: 0xffffff, fg: 0x0e1116, add: 0x26a148, del: 0xee5a5d, mod: 0xb58407},
	"gruvbox-dark-hard":          {chroma: "gruvbox", bg: 0x1d2021, fg: 0xebdbb2, add: 0xb8bb26, del: 0xfb4934, mod: 0x83a598},
	"gruvbox-dark-medium":        {chroma: "gruvbox", bg: 0x282828, fg: 0xebdbb2, add: 0xb8bb26, del: 0xfb4934, mod: 0x83a598},
	"gruvbox-dark-soft":          {chroma: "gruvbox", bg: 0x32302f, fg: 0xebdbb2, add: 0xb8bb26, del: 0xfb4934, mod: 0x83a598},
	"gruvbox-light-hard":         {chroma: "gruvbox-light", bg: 0xf9f5d7, fg: 0x3c3836, add: 0x79740e, del: 0x9d0006, mod: 0x076678},
	"gruvbox-light-medium":       {chroma: "gruvbox-light", bg: 0xfbf1c7, fg: 0x3c3836, add: 0x79740e, del: 0x9d0006, mod: 0x076678},
	"gruvbox-light-soft":         {chroma: "gruvbox-light", bg: 0xf2e5bc, fg: 0x3c3836, add: 0x79740e, del: 0x9d0006, mod: 0x076678},
	"horizon":                    {chroma: "github-dark", bg: 0x1c1e26, fg: 0, add: 0x09f7a0, del: 0xf43e5c, mod: 0x21bfc2},
	"horizon-bright":             {chroma: "github", bg: 0xfdf0ed, fg: 0, add: 0x29d398, del: 0xf43e5c, mod: 0xaf5427},
	"houston":                    {chroma: "github-dark", bg: 0x17191e, fg: 0xeef0f9, add: 0x4bf3c8, del: 0xf06788, mod: 0x54b9ff},
	"kanagawa-dragon":            {chroma: "github-dark", bg: 0x181616, fg: 0xc5c9c5, add: 0x76946a, del: 0xc34043, mod: 0xdca561},
	"kanagawa-lotus":             {chroma: "github", bg: 0xf2ecbc, fg: 0x545464, add: 0x6e915f, del: 0xd7474b, mod: 0x4d699b},
	"kanagawa-wave":              {chroma: "github-dark", bg: 0x1f1f28, fg: 0xdcd7ba, add: 0x76946a, del: 0xc34043, mod: 0xdca561},
	"laserwave":                  {chroma: "github-dark", bg: 0x27212e, fg: 0xffffff, add: 0x74dfc4, del: 0xeb64b9, mod: 0x40b4c4},
	"light-plus":                 {chroma: "github", bg: 0xffffff, fg: 0x000000, add: 0, del: 0, mod: 0},
	"material-theme":             {chroma: "github-dark", bg: 0x263238, fg: 0xeeffff, add: 0xc3e88d, del: 0xf07178, mod: 0x82aaff},
	"material-theme-darker":      {chroma: "github-dark", bg: 0x212121, fg: 0xeeffff, add: 0xc3e88d, del: 0xf07178, mod: 0x82aaff},
	"material-theme-lighter":     {chroma: "github", bg: 0xfafafa, fg: 0x90a4ae, add: 0x39adb5, del: 0xe53935, mod: 0x6182b8},
	"material-theme-ocean":       {chroma: "github-dark", bg: 0x0f111a, fg: 0xbabed8, add: 0xc3e88d, del: 0xf07178, mod: 0x82aaff},
	"material-theme-palenight":   {chroma: "github-dark", bg: 0x292d3e, fg: 0xbabed8, add: 0xc3e88d, del: 0xf07178, mod: 0x82aaff},
	"min-dark":                   {chroma: "github-dark", bg: 0x1f1f1f, fg: 0, add: 0, del: 0, mod: 0},
	"min-light":                  {chroma: "github", bg: 0xffffff, fg: 0x212121, add: 0x77cc00, del: 0xd32f2f, mod: 0},
	"monokai":                    {chroma: "monokai", bg: 0x272822, fg: 0xf8f8f2, add: 0x86b42b, del: 0xc4265e, mod: 0x6a7ec8},
	"night-owl":                  {chroma: "github-dark", bg: 0x011627, fg: 0xd6deeb, add: 0x9ccc65, del: 0xef5350, mod: 0xe2b93d},
	"night-owl-light":            {chroma: "github", bg: 0xfbfbfb, fg: 0x403f53, add: 0x08916a, del: 0xf76e6e, mod: 0x288ed7},
	"one-light":                  {chroma: "github", bg: 0xfafafa, fg: 0x383a42, add: 0x00809b, del: 0, mod: 0},
	"plastic":                    {chroma: "github-dark", bg: 0x21252b, fg: 0xa9b2c3, add: 0x98c379, del: 0xe06c75, mod: 0xd19a66},
	"poimandres":                 {chroma: "github-dark", bg: 0x1b1e28, fg: 0xa6accd, add: 0x5fb3a1, del: 0xd0679d, mod: 0xadd7ff},
	"red":                        {chroma: "github-dark", bg: 0x390000, fg: 0xf8f8f8, add: 0, del: 0, mod: 0},
	"rose-pine":                  {chroma: "github-dark", bg: 0x191724, fg: 0xe0def4, add: 0x9ccfd8, del: 0xeb6f92, mod: 0xebbcba},
	"rose-pine-dawn":             {chroma: "github", bg: 0xfaf4ed, fg: 0x575279, add: 0x56949f, del: 0xb4637a, mod: 0xd7827e},
	"rose-pine-moon":             {chroma: "github-dark", bg: 0x232136, fg: 0xe0def4, add: 0x9ccfd8, del: 0xeb6f92, mod: 0xea9a97},
	"slack-dark":                 {chroma: "github-dark", bg: 0x222222, fg: 0xe6e6e6, add: 0, del: 0, mod: 0},
	"slack-ochin":                {chroma: "github", bg: 0xffffff, fg: 0x000000, add: 0x91b859, del: 0xe53935, mod: 0xecb22e},
	"snazzy-light":               {chroma: "github", bg: 0xfafbfc, fg: 0x565869, add: 0x2dae58, del: 0xff5c57, mod: 0x00a39f},
	"solarized-light":            {chroma: "solarized-light", bg: 0xfdf6e3, fg: 0x657b83, add: 0x859900, del: 0xdc322f, mod: 0x268bd2},
	"synthwave-84":               {chroma: "github-dark", bg: 0x262335, fg: 0, add: 0x0beb99, del: 0xfa2e46, mod: 0xb893ce},
	"vesper":                     {chroma: "github-dark", bg: 0x101010, fg: 0xffffff, add: 0x99ffe4, del: 0xff8080, mod: 0xffc799},
	"vitesse-black":              {chroma: "github-dark", bg: 0x000000, fg: 0xdbd7ca, add: 0x4d9375, del: 0xcb7676, mod: 0x6394bf},
	"vitesse-dark":               {chroma: "github-dark", bg: 0x121212, fg: 0xdbd7ca, add: 0x4d9375, del: 0xcb7676, mod: 0x6394bf},
	"vitesse-light":              {chroma: "github", bg: 0xffffff, fg: 0x393a34, add: 0x1e754f, del: 0xab5959, mod: 0x296aa3},
}

func colorOpt(hex int32) tcell.Color {
	if hex == 0 {
		return 0
	}
	return rgb(hex)
}

func resolveExtraTheme(id string) (Theme, bool) {
	sp, ok := extraCatalog[id]
	if !ok {
		return Theme{}, false
	}
	return deriveTheme(id, sp.chroma, rgb(sp.bg), colorOpt(sp.fg), colorOpt(sp.add), colorOpt(sp.del), colorOpt(sp.mod)), true
}
