package remote

// ScreenRegion 表示物理像素坐标系下的屏幕矩形区域。
type ScreenRegion struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// MonitorInfo 描述单个物理显示器信息。
type MonitorInfo struct {
	Index   int          `json:"index"`
	Primary bool         `json:"primary"`
	Region  ScreenRegion `json:"region"`
}

// CaptureResult 描述单帧截屏编码结果。
type CaptureResult struct {
	JPEG         []byte       `json:"-"`
	Width        int          `json:"width"`
	Height       int          `json:"height"`
	MonitorIndex int          `json:"monitorIndex"`
	MonitorCount int          `json:"monitorCount"`
	Region       ScreenRegion `json:"region"`
}

// InputEvent 描述服务端通过 0x02 DESKTOP_STREAM 控制帧下发的键鼠事件。
type InputEvent struct {
	Type   string  `json:"t"`              // move | down | up | dblclick | wheel | key | char
	X      float64 `json:"x,omitempty"`    // 归一化坐标 [0,1]
	Y      float64 `json:"y,omitempty"`    // 归一化坐标 [0,1]
	Button string  `json:"b,omitempty"`    // left | right | middle
	Delta  int32   `json:"d,omitempty"`    // 滚轮偏移量
	VK     uint16  `json:"vk,omitempty"`   // Win32 虚拟键码
	Down   bool    `json:"down,omitempty"` // 按键按下或松开
	Char   string  `json:"c,omitempty"`    // Unicode 文本字符
}

// ControlPacket 是 0x02 DESKTOP_STREAM 控制通道 JSON 载荷（完整兼容服务端/浏览器全部控制事件格式）。
type ControlPacket struct {
	Type         string      `json:"type"`                   // start | config | mode | set_mode | switch_monitor | set_quality | mouse | key | keyboard | hotkey | input | clipboard | stop
	Action       string      `json:"action,omitempty"`       // move | down | up | wheel | char (mouse/key)
	Mode         string      `json:"mode,omitempty"`         // observe | control
	Monitor      *int        `json:"monitor,omitempty"`      // 服务端 start/config 使用的显示器索引
	MonitorIndex int         `json:"monitorIndex,omitempty"` // 兼容别名
	Quality      int         `json:"quality,omitempty"`      // 1..100
	FPS          int         `json:"fps,omitempty"`          // 1..30
	MaxWidth     int         `json:"maxWidth,omitempty"`     // 缩放最大宽度
	X            float64     `json:"x,omitempty"`
	Y            float64     `json:"y,omitempty"`
	Button       string      `json:"button,omitempty"`
	Delta        int32       `json:"delta,omitempty"`
	VK           uint16      `json:"vk,omitempty"`
	Char         string      `json:"char,omitempty"`         // 浏览器按键字符事件 {"type":"key","action":"char","char":"a"}
	Combo        string      `json:"combo,omitempty"`        // 组合快捷键 lock | taskmgr | ctrl_alt_del | alt_tab | win_d
	Input        *InputEvent `json:"input,omitempty"`
	Text         string      `json:"text,omitempty"`
}

// Capturer 抽象抓屏提供者（默认使用本机 GDI，系统服务模式下可路由至 Named Pipe IPC 桌面托盘）。
type Capturer interface {
	CaptureMonitorJPEG(monitorIdx, quality, maxWidth int) (*CaptureResult, error)
}

// InputInjector 抽象键鼠输入注入器（仅控制模式启用）。
type InputInjector interface {
	InjectInput(ev InputEvent, region ScreenRegion) error
}

// BannerController 抽象顶部控制提示条生命周期。
type BannerController interface {
	SetVisible(visible bool)
}
