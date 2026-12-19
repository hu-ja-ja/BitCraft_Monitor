package main

import "testing"

func TestParseToastLaunch(t *testing.T) {
	cases := []struct {
		raw  string
		id   uint64
		want bool
	}{
		{toastLaunch(0), 0, true},
		{toastLaunch(42), 42, true},
		{" account=7 ", 7, true},
		{"", 0, false},
		{"account=", 0, false},
		{"account=-1", 0, false},
		{"account=x", 0, false},
		{"other=7", 0, false},
	}
	for _, tc := range cases {
		id, ok := parseToastLaunch(tc.raw)
		if id != tc.id || ok != tc.want {
			t.Errorf("parseToastLaunch(%q) = %d, %v; want %d, %v", tc.raw, id, ok, tc.id, tc.want)
		}
	}
}
