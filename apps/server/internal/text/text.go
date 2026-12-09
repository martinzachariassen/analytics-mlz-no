// Package text cleans strings that come from browsers before they are stored, so ingest and
// everything that must match stored values (goals) agree on what a value looks like.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clean drops invalid UTF-8, control characters (newlines, NUL, escapes), bidi controls and
// invisible characters, so stored strings are safe to log, cannot reorder text in the dashboard,
// and two values that look the same are the same. Zero-width joiners and non-joiners stay, since
// emoji sequences and scripts such as Persian need them.
func Clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.Map(keepSafe, s)
}

// Bidi embedding, override and isolate characters: LRE..RLO and LRI..PDI.
const (
	bidiEmbeddingFirst = 0x202A
	bidiEmbeddingLast  = 0x202E
	bidiIsolateFirst   = 0x2066
	bidiIsolateLast    = 0x2069
)

// Characters that change nothing visible but make two values differ, or break lines in logs.
const (
	arabicLetterMark   = 0x061C
	zeroWidthSpace     = 0x200B
	leftToRightMark    = 0x200E
	rightToLeftMark    = 0x200F
	lineSeparator      = 0x2028
	paragraphSeparator = 0x2029
	wordJoiner         = 0x2060
	byteOrderMark      = 0xFEFF
)

// keepSafe is the strings.Map callback for Clean: it returns -1 to drop r.
func keepSafe(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	if r >= bidiEmbeddingFirst && r <= bidiEmbeddingLast {
		return -1
	}
	if r >= bidiIsolateFirst && r <= bidiIsolateLast {
		return -1
	}
	switch r {
	case arabicLetterMark, zeroWidthSpace, leftToRightMark, rightToLeftMark,
		lineSeparator, paragraphSeparator, wordJoiner, byteOrderMark:
		return -1
	}
	return r
}

// Truncate cuts s to at most n bytes without splitting a UTF-8 sequence.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
