package assets

import _ "embed"

// AppIconPNG 是嵌入的 64x64 高清品牌图标（与 Windows .exe .rsrc 图标完全统一）。
//
//go:embed app.png
var AppIconPNG []byte

// AppIconICO 是多尺寸（16/32/48/64/128/256）品牌图标文件。
//
//go:embed app.ico
var AppIconICO []byte
