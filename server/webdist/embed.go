package webdist

import "embed"

// DistFS embeds the compiled Ant Design Pro V6 frontend assets from web/dist.
// A minimal placeholder index.html is tracked under dist/ so `server/` compiles standalone.
//
//go:embed all:dist
var DistFS embed.FS
