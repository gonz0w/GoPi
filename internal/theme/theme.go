package theme

import "strings"

type Style struct {
	Prefix   string `yaml:"prefix"`
	FG       string `yaml:"fg"`
	BG       string `yaml:"bg"`
	PrefixFG string `yaml:"prefix_fg"`
	Border   string `yaml:"border"`
	Bold     bool   `yaml:"bold"`
	Italic   bool   `yaml:"italic"`
	Faint    bool   `yaml:"faint"`
}

type SurfaceTokens struct {
	Base    string `yaml:"base"`
	Sunken  string `yaml:"sunken"`
	Raised  string `yaml:"raised"`
	Overlay string `yaml:"overlay"`
	Border  string `yaml:"border"`
}

type TextTokens struct {
	Primary   string `yaml:"primary"`
	Secondary string `yaml:"secondary"`
	Muted     string `yaml:"muted"`
	Accent    string `yaml:"accent"`
	Inverse   string `yaml:"inverse"`
}

type FocusTokens struct {
	Ring string `yaml:"ring"`
}

type SelectionTokens struct {
	FG string `yaml:"fg"`
	BG string `yaml:"bg"`
}

type ContentSurfaceTokens struct {
	FG     string `yaml:"fg"`
	BG     string `yaml:"bg"`
	Border string `yaml:"border"`
}

type RadiusTokens struct {
	Small  int `yaml:"small"`
	Medium int `yaml:"medium"`
	Large  int `yaml:"large"`
}

type SpacingTokens struct {
	XS     int `yaml:"xs"`
	Small  int `yaml:"small"`
	Medium int `yaml:"medium"`
	Large  int `yaml:"large"`
	XL     int `yaml:"xl"`
}

type DensityTokens struct {
	Mode          string `yaml:"mode"`
	ControlHeight int    `yaml:"control_height"`
	RowHeight     int    `yaml:"row_height"`
}

type AwarenessTokens struct {
	Info    string `yaml:"info"`
	Success string `yaml:"success"`
	Warning string `yaml:"warning"`
	Error   string `yaml:"error"`
}

type SemanticTokens struct {
	Surfaces  SurfaceTokens        `yaml:"surfaces"`
	Text      TextTokens           `yaml:"text"`
	Focus     FocusTokens          `yaml:"focus"`
	Selection SelectionTokens      `yaml:"selection"`
	Code      ContentSurfaceTokens `yaml:"code"`
	Tool      ContentSurfaceTokens `yaml:"tool"`
	Radii     RadiusTokens         `yaml:"radii"`
	Spacing   SpacingTokens        `yaml:"spacing"`
	Density   DensityTokens        `yaml:"density"`
	Awareness AwarenessTokens      `yaml:"awareness"`
}

type MotionTokens struct {
	Mode     string `yaml:"mode"`
	FastMS   int    `yaml:"fast_ms"`
	NormalMS int    `yaml:"normal_ms"`
	Easing   string `yaml:"easing"`
}

type Theme struct {
	ID            string         `yaml:"id"`
	Name          string         `yaml:"name"`
	Semantic      SemanticTokens `yaml:"semantic"`
	Motion        MotionTokens   `yaml:"motion"`
	Title         Style          `yaml:"title"`
	Meta          Style          `yaml:"meta"`
	Status        Style          `yaml:"status"`
	ErrorBar      Style          `yaml:"error_bar"`
	Prompt        Style          `yaml:"prompt"`
	Help          Style          `yaml:"help"`
	User          Style          `yaml:"user"`
	Assistant     Style          `yaml:"assistant"`
	Thinking      Style          `yaml:"thinking"`
	Tool          Style          `yaml:"tool"`
	ToolOutput    Style          `yaml:"tool_output"`
	Error         Style          `yaml:"error"`
	System        Style          `yaml:"system"`
	Graph         Style          `yaml:"graph"`
	Modal         Style          `yaml:"modal"`
	ModalTitle    Style          `yaml:"modal_title"`
	ModalSelected Style          `yaml:"modal_selected"`
	ModalItem     Style          `yaml:"modal_item"`
	ModalMuted    Style          `yaml:"modal_muted"`
	StatusBar     Style          `yaml:"statusbar"`
	StatusBarSep  Style          `yaml:"statusbar_sep"`
	Window        Style          `yaml:"window"`
	Sidebar       Style          `yaml:"sidebar"`
	Header        Style          `yaml:"header"`
	Composer      Style          `yaml:"composer"`
	Divider       Style          `yaml:"divider"`
}

func (t Theme) Named(name string) Style {
	switch strings.ToLower(name) {
	case "title":
		return t.Title
	case "meta":
		return t.Meta
	case "status":
		return t.Status
	case "info", "notice_info":
		return Style{FG: t.Semantic.Awareness.Info}
	case "success", "notice_success":
		return Style{FG: t.Semantic.Awareness.Success}
	case "warning", "notice_warning":
		return Style{FG: t.Semantic.Awareness.Warning}
	case "notice_error":
		return Style{FG: t.Semantic.Awareness.Error}
	case "prompt":
		return t.Prompt
	case "help":
		return t.Help
	case "user":
		return t.User
	case "assistant":
		return t.Assistant
	case "thinking":
		return t.Thinking
	case "tool":
		return t.Tool
	case "error":
		return t.Error
	case "system", "muted":
		return t.System
	case "graph":
		return t.Graph
	case "statusbar":
		return t.StatusBar
	case "window":
		return t.Window
	case "sidebar":
		return t.Sidebar
	case "header":
		return t.Header
	case "composer":
		return t.Composer
	case "divider":
		return t.Divider
	default:
		return t.StatusBar
	}
}

func (t Theme) Role(kind string) Style {
	switch kind {
	case "user":
		return t.User
	case "assistant":
		return t.Assistant
	case "thinking":
		return t.Thinking
	case "tool":
		return t.Tool
	case "out":
		return t.ToolOutput
	case "error", "deny":
		return t.Error
	case "graph":
		return t.Graph
	default:
		return t.System
	}
}
