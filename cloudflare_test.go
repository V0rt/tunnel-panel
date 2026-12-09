package main

import "testing"

func TestVersionText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"cloudflared version 2026.12.0 (built 2026-12-04-03:58 UTC)\n", "version 2026.12.0 (built 2026-12-04-03:58 UTC)"},
		{"cloudflared version 2026.12.0\n", "version 2026.12.0"},
		{"2026.12.0", "2026.12.0"},
		{"", ""},
	}
	for _, c := range cases {
		if got := versionText(c.in); got != c.want {
			t.Errorf("versionText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
