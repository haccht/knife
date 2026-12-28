package main

import "testing"

func TestOpenRangesOnShortRows(t *testing.T) {
	const input = "a b c d\na b c\na b\na\n"
	for _, tc := range []struct {
		spec string
		want string
	}{
		{"3:", "a c d\na c\na\na\n"},
		{":-3", "a a b\na a\na\na\n"},
		{"3:@.", "a c d\na c\na\na\n"},
		{"-3:", "a b c d\na a b c\na a b\na a\n"},
		{":3", "a a b c\na a b c\na a b\na a\n"},
		{"3:1", "a c b a\na c b a\na b a\na a\n"},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			out, err := execute(t, input, options{}, "1", tc.spec)
			if err != nil || out != tc.want {
				t.Fatalf("got %q, err %v, want %q", out, err, tc.want)
			}
		})
	}
}
