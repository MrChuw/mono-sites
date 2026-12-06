package handlers

import "testing"

func TestCleanRequestPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"abc123.png", "abc123.png"},
		{"sub/abc123.png", "sub/abc123.png"},
		{"sub//abc123.png", "sub/abc123.png"},
		{"sub/../abc123.png", "abc123.png"},
		{"/../etc/passwd", "etc/passwd"},
		{"a/../../b", "b"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := cleanRequestPath(tc.in); got != tc.want {
			t.Errorf("cleanRequestPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
