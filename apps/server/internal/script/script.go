// Package script serves the embedded tracking script (built from apps/tracker with `make tracker`).
package script

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
)

//go:embed script.js
var script []byte

// scriptGz is the script compressed once at startup; most clients accept gzip.
var scriptGz = compress(script)

var etag = contentTag(script)

func compress(data []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) // error only for an invalid level
	_, _ = zw.Write(data)                                    // writes to a bytes.Buffer don't fail
	_ = zw.Close()
	return buf.Bytes()
}

// contentTag is a strong ETag from the first 8 bytes of the content's SHA-256.
func contentTag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// etagGz differs from etag because the encoded bytes differ (RFC 9110 §8.8.3).
var etagGz = etag[:len(etag)-1] + `-gz"`

// Handler serves GET /api/script.js.
func Handler() http.Handler {
	return http.HandlerFunc(serve)
}

func serve(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Content-Type", "text/javascript; charset=utf-8")
	// Short cache so tracker updates roll out quickly, with a cheap ETag revalidation. s-maxage
	// lets the CDN in front (Firebase Hosting) absorb floods of script requests.
	header.Set("Cache-Control", "public, max-age=3600, s-maxage=3600, stale-while-revalidate=86400")
	header.Set("Access-Control-Allow-Origin", "*")
	header.Set("Cross-Origin-Resource-Policy", "cross-origin")
	header.Add("Vary", "Accept-Encoding")

	body := script
	tag := etag
	if httpx.AcceptsGzip(r.Header.Get("Accept-Encoding")) {
		body = scriptGz
		tag = etagGz
		header.Set("Content-Encoding", "gzip")
	}
	header.Set("ETag", tag)
	http.ServeContent(w, r, "script.js", time.Time{}, bytes.NewReader(body))
}
