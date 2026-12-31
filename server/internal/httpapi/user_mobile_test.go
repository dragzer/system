package httpapi

import "testing"

// canonicalMobile normalizes a previously validated mobile into storage form;
// on invalid input the trimmed original is preserved so the field never gets
// silently cleared.
func TestCanonicalMobile(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty stays empty", "", ""},
		{"blank stays blank", "   ", ""},
		{"mainland formatting stripped", "138 0013 8000", "13800138000"},
		{"mainland 0086 prefix", "0086 13800138000", "13800138000"},
		{"international becomes e164", "+1 (415) 555-2671", "+14155552671"},
		{"invalid input returned trimmed", " not-a-phone ", "not-a-phone"},
		{"letters rejected verbatim", "abc", "abc"},
	}
	for _, c := range cases {
		if got := canonicalMobile(c.in); got != c.want {
			t.Errorf("%s: canonicalMobile(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}
