package intercept

import (
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

// A deny or ask text rule also meets the input with its %XX escapes decoded: the
// target's router decodes a path before it matches a route, so /%64elete reaches
// the same handler as /delete. An allow rule keeps meeting the text as written.
func TestTextRulesMatchPercentDecodedInput(t *testing.T) {
	const pattern = `(?i)/delete`

	decodedHits := [][]byte{
		[]byte(`{"url":"http://x/api/%64elete"}`),
		[]byte(`{"url":"http://x/api/%2564elete"}`),
		[]byte(`{"command":"curl http://x/api/%64elete.json"}`),
		[]byte(`{"url":"http://x/api/%64%65lete"}`),
	}
	for _, action := range []string{"deny", "ask"} {
		ic := New(nil)
		ic.SetRulesForTest([]db.InterceptRule{{ID: 1, Name: "delete path", Enabled: true, Priority: 80,
			MatchTarget: "tool_input", MatchType: "regex", Pattern: pattern, Action: action}})
		for _, in := range decodedHits {
			if _, ok := ic.Match("WebFetch", in); !ok {
				t.Errorf("%s rule missed %s", action, in)
			}
		}
		for _, in := range [][]byte{
			[]byte(`{"url":"http://x/api/delivery"}`),
			[]byte(`{"url":"http://x/api/%zzelete"}`),
			[]byte(`{"url":"http://x/api/100%"}`),
		} {
			if _, ok := ic.Match("WebFetch", in); ok {
				t.Errorf("%s rule matched %s", action, in)
			}
		}
	}

	// An allow rule is matched on the text as written only, so decoding never
	// widens what it permits.
	ic := New(nil)
	ic.SetRulesForTest([]db.InterceptRule{{ID: 1, Name: "allow delete", Enabled: true, Priority: 80,
		MatchTarget: "tool_input", MatchType: "regex", Pattern: pattern, Action: "allow"}})
	if _, ok := ic.Match("WebFetch", []byte(`{"url":"http://x/api/%64elete"}`)); ok {
		t.Error("an allow rule matched percent-encoded text")
	}
}
