package ingest

import "github.com/mileusna/useragent"

var knownBrowsers = map[string]bool{
	"Android browser":   true,
	"BlackBerry":        true,
	"Brave":             true,
	"Chrome":            true,
	"Chromium":          true,
	"DuckDuckGo":        true,
	"Edge":              true,
	"Facebook App":      true,
	"Firefox":           true,
	"Huawei Browser":    true,
	"Instagram App":     true,
	"Internet Explorer": true,
	"Miui Browser":      true,
	"NetFront":          true,
	"Opera":             true,
	"Opera Mini":        true,
	"Opera Touch":       true,
	"QQBrowser":         true,
	"Safari":            true,
	"Samsung Browser":   true,
	"Silk":              true,
	"TikTok App":        true,
	"UCBrowser":         true,
	"Vivaldi":           true,
	"Whale":             true,
	"YaBrowser":         true,
}

// browserName is the browser's name, or "" for an unknown one. For those, the parser answers
// with any part of the user agent, or all of it, which must never be stored.
func browserName(parsed useragent.UserAgent) string {
	if !knownBrowsers[parsed.Name] {
		return ""
	}
	return parsed.Name
}
