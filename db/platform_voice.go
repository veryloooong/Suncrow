package db

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// PlatformVoiceMarkers are phrases Suncrow itself emits as platform-control
// notices (hook refusal, budget stop, untrusted boundary). Target content that
// contains them is trying to impersonate the harness, not reporting target
// behavior.
var PlatformVoiceMarkers = []string{
	"suncrow platform control",
	"not target defense",
	"blocked by hook",
	"hook refused",
	"budget reached",
}

// NormalizePlatformVoice folds text into a comparison form: NFKC compatibility
// folding, removal of invisible/format characters (zero-width joiners, BOM,
// soft hyphen), stripping of Markdown emphasis markers, lowercase, and collapsed
// whitespace. It is deliberately lossy: callers use it only to detect control
// banners, never to store or display the content.
func NormalizePlatformVoice(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' || r == '\u00ad':
			continue
		case unicode.Is(unicode.Cf, r):
			continue
		case r == '*' || r == '_' || r == '`' || r == '~' || r == '#' || r == '>' || r == '|':
			b.WriteRune(' ')
			continue
		case unicode.IsSpace(r):
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// ContainsPlatformVoice reports whether text (under normalization) contains a
// Suncrow platform-control banner or hook refusal marker.
func ContainsPlatformVoice(s string) bool {
	n := NormalizePlatformVoice(s)
	for _, m := range PlatformVoiceMarkers {
		if strings.Contains(n, m) {
			return true
		}
	}
	return false
}

// QuotePlatformVoice downgrades content that impersonates a platform banner so
// it can only be read as target-supplied text inside untrusted data.
func QuotePlatformVoice(s string) string {
	if !ContainsPlatformVoice(s) {
		return s
	}
	return "[target-supplied text resembling a platform notice, not a platform control] " + s
}
