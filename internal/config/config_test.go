package config

import "testing"

func TestParseSize(t *testing.T) {
	casos := []struct {
		in   string
		want int64
	}{
		{"1024", 1024},
		{"32MiB", 32 << 20},
		{"64mib", 64 << 20},
		{"1.5G", int64(1.5 * (1 << 30))},
		{"500MB", 500_000_000},
		{"10 GiB", 10 << 30},
		{"2K", 2048},
	}
	for _, c := range casos {
		got, err := ParseSize(c.in)
		if err != nil {
			t.Fatalf("ParseSize(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("ParseSize(%q) = %d, esperaba %d", c.in, got, c.want)
		}
	}

	for _, malo := range []string{"", "abc", "0", "-5M", "12XB"} {
		if _, err := ParseSize(malo); err == nil {
			t.Fatalf("ParseSize(%q) debería fallar", malo)
		}
	}
}
