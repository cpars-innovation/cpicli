package graphfetch

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxPathLen is the longest path the gateway serves, in bytes.
const MaxPathLen = 512

// The gateway's rules for the paths it serves (skills, catalogue): the
// same on both sides (cpicli#105).

// CheckPath refuses a path the gateway does not serve: relative and
// slash-separated, no way out of its folder, NFC, nothing invisible.
func CheckPath(p string) error {
	if p == "" || len(p) > MaxPathLen {
		return errors.New("empty or too long")
	}
	if strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\:`) {
		return errors.New(`must be relative and slash-separated, without "\" or ":"`)
	}
	if !utf8.ValidString(p) || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return errors.New("control characters or invalid UTF-8")
	}
	if strings.IndexFunc(p, invisible) >= 0 {
		return errors.New("invisible characters (format characters, spaces other than U+0020, variation selectors, other default-ignorable characters)")
	}
	if !norm.NFC.IsNormalString(p) {
		// a decomposed (NFD) "ä" and a composed one are different paths
		// that look the same
		return errors.New("not in Unicode normal form C (NFC)")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New(`empty, "." or ".." segment`)
		}
	}
	return nil
}

// FoldPath is the form in which two paths count as the same: each rune
// folded through upper to lower case (so that s and ſ, σ and ς, i and ı
// meet), then NFC; the cpictl gateway folds the same way.
func FoldPath(p string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }, p))
}

// invisible reports a format character, a separator other than the
// plain space (U+200B, U+00A0, U+2028, ...) or another default-ignorable
// character (U+034F, variation selectors, Hangul fillers): paths with them
// look like other paths.
func invisible(r rune) bool {
	return r != ' ' && (unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Z, r) ||
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) || unicode.Is(unicode.Variation_Selector, r))
}
