package traffic

import "regexp"

// citedExchangeIDRe matches exchange ids a traffic record can carry: the native
// "<unix-seconds>-<4+ sequence digits>" format from newExchangeID and the
// "har-<sha256>" format assigned to external HAR entries.
var citedExchangeIDRe = regexp.MustCompile(`(?:[0-9]{10}-[0-9]{4,}|har-[0-9a-f]{64})`)

// CitedExchangeIDs returns distinct traffic exchange ids found in text, in
// order of first appearance.
func CitedExchangeIDs(text string) []string {
	locs := citedExchangeIDRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(locs))
	out := make([]string, 0, len(locs))
	for _, loc := range locs {
		// Keep alphanumeric tokens intact while allowing punctuation, slashes,
		// underscores and non-ASCII prose around a cited id.
		if loc[0] > 0 && isASCIIAlnum(text[loc[0]-1]) {
			continue
		}
		if loc[1] < len(text) && isASCIIAlnum(text[loc[1]]) {
			continue
		}
		id := text[loc[0]:loc[1]]
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func isASCIIAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
