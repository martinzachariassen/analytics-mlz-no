package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mileusna/useragent"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/text"
)

const (
	maxNameLen    = 64
	maxPathLen    = 1024
	maxProps      = 20
	maxPropKeyLen = 64
	maxPropValLen = 256

	maxHostnameLength = 253 // the longest name DNS allows
)

// The tracker's automatic outbound-link event carries the link target. Only its origin and
// path are kept: query strings, fragments and credentials in a link are not ours to store.
const (
	outboundEvent   = "outbound-link"
	outboundURLProp = "url"
)

func (h *Handler) buildEvent(ctx context.Context, r *http.Request, payload Payload, ip, userAgent string, parsed useragent.UserAgent) (store.Event, error) {
	site, err := h.findSite(ctx, payload.Site)
	if err != nil {
		return store.Event{}, err
	}

	pageURL, host, err := pageOnSite(payload.URL, site)
	if err != nil {
		return store.Event{}, err
	}

	err = checkOrigin(r, site)
	if err != nil {
		return store.Event{}, err
	}

	event := store.Event{
		SiteID:   site.ID,
		Time:     h.now(),
		Type:     "pageview",
		Hostname: host,
		Path:     storedPath(pageURL),
		Browser:  parsed.Name,
		OS:       parsed.OS,
		Device:   deviceType(parsed),
	}

	err = setType(&event, payload)
	if err != nil {
		return store.Event{}, err
	}

	if payload.Referrer != "" {
		referrer, err := url.Parse(payload.Referrer)
		if err == nil {
			event.ReferrerHost = referrerHost(referrer.Hostname(), site.Domain)
		}
	}

	setUTM(&event, pageURL.Query())

	event.Props, err = parseProps(payload.Props)
	if err != nil {
		return store.Event{}, err
	}
	stripOutboundURL(&event)

	event.Country = h.Geo.Country(ip)
	event.VisitorID, err = h.Visitors.ID(ctx, site.ID, ip, userAgent)
	if err != nil {
		return store.Event{}, err
	}
	return event, nil
}

func (h *Handler) findSite(ctx context.Context, siteID string) (store.Site, error) {
	// Junk ids never reach the database or its negative cache.
	if !store.ValidSiteID(siteID) {
		return store.Site{}, notForThisSite("unknown site")
	}

	site, err := h.Store.GetSite(ctx, siteID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Site{}, notForThisSite("unknown site")
	}
	if err != nil {
		return store.Site{}, err
	}
	return site, nil
}

// pageOnSite parses the page URL and checks that it is on the site's domain.
func pageOnSite(rawURL string, site store.Site) (*url.URL, string, error) {
	pageURL, err := url.Parse(rawURL)
	if err != nil || pageURL.Host == "" {
		return nil, "", notForThisSite("invalid page url")
	}
	if pageURL.Scheme != "http" && pageURL.Scheme != "https" {
		return nil, "", notForThisSite("invalid page url")
	}

	host := normalizeHost(pageURL.Hostname())
	if !validHostname(host) || !hostMatches(host, site.Domain) {
		return nil, "", notForThisSite("page url does not match the site's domain")
	}
	return pageURL, host, nil
}

// checkOrigin requires an Origin header on the site's domain. Browsers always send Origin on a
// POST, sendBeacon included. "null" (a sandboxed iframe, a data: URL) is rejected: any page
// anywhere can create one, so it would let a third party post events for every site from its
// visitors' browsers. This does not stop a deliberate script, but it drops naive replays from
// curl and similar tools.
func checkOrigin(r *http.Request, site store.Site) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return notForThisSite("missing origin")
	}

	parsed, err := url.Parse(origin)
	if err != nil || !hostMatches(normalizeHost(parsed.Hostname()), site.Domain) {
		return notForThisSite("origin does not match the site's domain")
	}
	return nil
}

func setType(event *store.Event, payload Payload) error {
	switch payload.Type {
	case "", "pageview":
		return nil
	case "event":
		event.Type = "event"
		name := strings.TrimSpace(text.Clean(payload.Name))
		event.Name = text.Truncate(name, maxNameLen)
		if event.Name == "" {
			return badPayload("event name is required")
		}
		return nil
	default:
		return badPayload("unknown event type")
	}
}

// setUTM copies the campaign tags. Source and medium are lowercased, so "Newsletter" and
// "newsletter" count as one; campaign names keep their case.
func setUTM(event *store.Event, query url.Values) {
	source := strings.ToLower(text.Clean(query.Get("utm_source")))
	medium := strings.ToLower(text.Clean(query.Get("utm_medium")))
	campaign := text.Clean(query.Get("utm_campaign"))

	event.UTMSource = text.Truncate(source, maxPropValLen)
	event.UTMMedium = text.Truncate(medium, maxPropValLen)
	event.UTMCampaign = text.Truncate(campaign, maxPropValLen)
}

func parseProps(raw map[string]json.RawMessage) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > maxProps {
		return nil, badPayload("too many props")
	}

	props := make(map[string]string, len(raw))
	for rawKey, rawValue := range raw {
		key := text.Truncate(strings.TrimSpace(text.Clean(rawKey)), maxPropKeyLen)
		if key == "" {
			continue
		}
		value, err := propValue(rawValue)
		if err != nil {
			return nil, err
		}
		props[key] = value
	}
	return props, nil
}

func propValue(raw json.RawMessage) (string, error) {
	var value any
	err := json.Unmarshal(raw, &value)
	if err != nil {
		return "", badPayload("invalid prop value")
	}

	switch typed := value.(type) {
	case string:
		return text.Truncate(text.Clean(typed), maxPropValLen), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(typed), nil
	default:
		return "", badPayload("prop values must be strings, numbers or booleans")
	}
}

// stripOutboundURL keeps only the origin and path of an outbound link's target.
func stripOutboundURL(event *store.Event) {
	if event.Type != "event" || event.Name != outboundEvent {
		return
	}
	raw, ok := event.Props[outboundURLProp]
	if !ok {
		return
	}

	stripped := stripURL(raw)
	if stripped == "" {
		delete(event.Props, outboundURLProp)
		return
	}
	event.Props[outboundURLProp] = stripped
}

func stripURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return ""
	}
	kept := url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: parsed.Path}
	return kept.String()
}

func storedPath(pageURL *url.URL) string {
	path := text.Clean(pagePath(pageURL))
	if path == "" {
		path = "/"
	}
	return text.Truncate(path, maxPathLen)
}

// pagePath is the URL path, plus the fragment when it names a route in a hash-based router
// ("#/docs" or "#!/docs"). Other fragments (in-page anchors) are dropped, and so is a query
// string inside the route ("#/reset?token=…"), which can carry tokens.
func pagePath(pageURL *url.URL) string {
	fragment := pageURL.Fragment
	isRoute := strings.HasPrefix(fragment, "/") || strings.HasPrefix(fragment, "!")
	if !isRoute {
		return pageURL.Path
	}

	route, _, _ := strings.Cut(fragment, "?")
	return pageURL.Path + "#" + route
}

// referrerHost is host as a stored referrer: normalised, a plausible public DNS name, and not
// the site itself (internal navigation is not a source). Otherwise "".
func referrerHost(host, domain string) string {
	host = normalizeHost(host)
	if !validHostname(host) || !strings.Contains(host, ".") || hostMatches(host, domain) {
		return ""
	}
	return host
}

func normalizeHost(host string) string {
	host = strings.ToLower(host)
	host = strings.TrimSuffix(host, ".")
	host = strings.TrimPrefix(host, "www.")
	return host
}

// hostMatches reports whether host is domain or one of its subdomains.
func hostMatches(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// validHostname reports whether host is a plausible DNS name: lowercase letters, digits, dots
// and hyphens. It rejects IP literals with ports, userinfo leftovers and anything that could
// carry markup into the dashboard.
func validHostname(host string) bool {
	if host == "" || len(host) > maxHostnameLength {
		return false
	}
	for i := 0; i < len(host); i++ {
		if !isHostnameByte(host[i]) {
			return false
		}
	}
	return true
}

func isHostnameByte(b byte) bool {
	isLetter := b >= 'a' && b <= 'z'
	isDigit := b >= '0' && b <= '9'
	return isLetter || isDigit || b == '.' || b == '-'
}
