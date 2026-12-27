package uilayout

type Node struct {
	Type     string  `yaml:"type"`
	ID       string  `yaml:"id"`
	Width    int     `yaml:"width"`
	Height   int     `yaml:"height"`
	Min      int     `yaml:"min"`
	Max      int     `yaml:"max"`
	Grow     float32 `yaml:"grow"`
	Split    bool    `yaml:"split"`
	Children []Node  `yaml:"children"`
}

type ConversationOptions struct {
	MaxWidth               int  `yaml:"max_width"`
	Padding                int  `yaml:"padding"`
	MessageGap             int  `yaml:"message_gap"`
	ShowGraphEvents        bool `yaml:"show_graph_events"`
	AutoCollapseReasoning  bool `yaml:"auto_collapse_reasoning"`
	AutoCollapseTools      bool `yaml:"auto_collapse_tools"`
	AssistantLineThreshold int  `yaml:"assistant_line_threshold"`
	ToolLineThreshold      int  `yaml:"tool_line_threshold"`
	ReasoningLineThreshold int  `yaml:"reasoning_line_threshold"`
	PreviewLines           int  `yaml:"preview_lines"`
}

type ResponsiveOptions struct {
	CompactBreakpoint int `yaml:"compact_breakpoint"`
	WideBreakpoint    int `yaml:"wide_breakpoint"`
}

type SidebarOptions struct {
	DefaultWidth     int  `yaml:"default_width"`
	MinWidth         int  `yaml:"min_width"`
	MaxWidth         int  `yaml:"max_width"`
	Collapsible      bool `yaml:"collapsible"`
	DefaultOpen      bool `yaml:"default_open"`
	OverlayOnCompact bool `yaml:"overlay_on_compact"`
}

type Layout struct {
	ID           string              `yaml:"id"`
	Name         string              `yaml:"name"`
	Description  string              `yaml:"description"`
	Conversation ConversationOptions `yaml:"conversation"`
	Responsive   ResponsiveOptions   `yaml:"responsive"`
	Sidebar      SidebarOptions      `yaml:"sidebar"`
	Root         Node                `yaml:"root"`
}

func DefaultConversationOptions() ConversationOptions {
	return ConversationOptions{
		MaxWidth: 920, Padding: 24, MessageGap: 16,
		AutoCollapseReasoning: true, AutoCollapseTools: true,
		AssistantLineThreshold: 35, ToolLineThreshold: 35,
		ReasoningLineThreshold: 35, PreviewLines: 3,
	}
}

func DefaultResponsiveOptions() ResponsiveOptions {
	return ResponsiveOptions{CompactBreakpoint: 760, WideBreakpoint: 1180}
}

func DefaultSidebarOptions() SidebarOptions {
	return SidebarOptions{
		DefaultWidth: 252, MinWidth: 180, MaxWidth: 440,
		Collapsible: true, DefaultOpen: true, OverlayOnCompact: true,
	}
}

func (l Layout) Title() string {
	if l.Name != "" {
		return l.Name
	}
	return l.ID
}
