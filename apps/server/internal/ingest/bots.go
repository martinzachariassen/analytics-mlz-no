package ingest

import (
	"strings"

	"github.com/mileusna/useragent"
)

var botMarkers = []string{
	"bot", "crawl", "spider", "slurp", "headless", "lighthouse", "pingdom", "uptime", "phantomjs",
	"curl/", "wget/", "python-requests", "python-urllib", "aiohttp", "httpx", "go-http-client",
	"node-fetch", "axios/", "undici", "okhttp", "java/", "libwww", "scrapy", "postman",
	// Monitoring, benchmark and link-preview clients that don't say "bot".
	"gtmetrix", "check_http", "nagios", "site24x7", "statuscake", "apachebench", "whatsapp/",
}

func isBot(raw string, parsed useragent.UserAgent) bool {
	if raw == "" || parsed.Bot {
		return true
	}

	lower := strings.ToLower(raw)
	for _, marker := range botMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func deviceType(parsed useragent.UserAgent) string {
	switch {
	case parsed.Tablet:
		return "tablet"
	case parsed.Mobile:
		return "mobile"
	case parsed.Desktop:
		return "desktop"
	default:
		return "other"
	}
}
