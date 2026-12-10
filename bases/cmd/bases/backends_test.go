package main

import "testing"

func TestLoopbackAddr(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		":8090":          "127.0.0.1:8090",
		"0.0.0.0:8090":   "127.0.0.1:8090",
		"127.0.0.1:8090": "127.0.0.1:8090",
		"[::]:8090":      "127.0.0.1:8090",
	} {
		if got := loopbackAddr(in); got != want {
			t.Errorf("loopbackAddr(%q) = %q; want %q", in, got, want)
		}
	}
}
