package validation

import "testing"

func TestNormalizeMobile(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"13800001111", "13800001111"},
		{" 138 0000 1111 ", "13800001111"},
		{"+86 138-0000-1111", "13800001111"},
		{"+8613800001111", "13800001111"},
		{"008613800001111", "13800001111"},
		{"8613800001111", "13800001111"},
		{"(138) 0000.1111", "13800001111"},
		{"+14155552671", "+14155552671"},
		{"+1 (415) 555-2671", "+14155552671"},
		{"+442079460958", "+442079460958"},
		{"+819012345678", "+819012345678"},
	}
	for _, tc := range cases {
		got, err := NormalizeMobile(tc.in)
		if err != nil {
			t.Errorf("NormalizeMobile(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeMobile(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeMobileInvalid(t *testing.T) {
	for _, in := range []string{"12800001111", "1380000111", "12345", "+8612800001111", "+1234567", "+86 12345", "861234567890", "+14155550100x"} {
		if got, err := NormalizeMobile(in); err != ErrInvalidMobile {
			t.Errorf("NormalizeMobile(%q) = (%q, %v), want ErrInvalidMobile", in, got, err)
		}
	}
}
