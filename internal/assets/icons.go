package assets

import _ "embed"

// TrayIconTemplatePNG is a monochrome alpha PNG used for the macOS menu bar template icon.
//
//go:embed icon_tray_template.png
var TrayIconTemplatePNG []byte

// TrayIconColorPNG is a full-color PNG used on Linux tray and as fallback.
//
//go:embed icon_tray_color.png
var TrayIconColorPNG []byte

// TrayIconICO is a multi-resolution Windows ICO used for the Windows system tray.
//
//go:embed icon_tray.ico
var TrayIconICO []byte
