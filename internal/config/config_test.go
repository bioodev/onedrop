package config

import "testing"

func TestLoadErrores(t *testing.T) {
	base := map[string]string{
		"ONEDROP_TOKEN":         "token-compartido",
		"ONEDROP_STORAGE":       "local",
		"ONEDROP_S3_ENDPOINT":   "",
		"ONEDROP_S3_BUCKET":     "",
		"ONEDROP_S3_ACCESS_KEY": "",
		"ONEDROP_S3_SECRET_KEY": "",
		"ONEDROP_PART_SIZE":     "32MiB",
		"ONEDROP_MAX_SIZE":      "10GiB",
		"ONEDROP_TTL":           "24h",
		"ONEDROP_MAX_TTL":       "168h",
	}

	casos := []struct {
		nombre string
		env    map[string]string
	}{
		{
			nombre: "token vacío",
			env:    map[string]string{"ONEDROP_TOKEN": ""},
		},
		{
			nombre: "storage desconocido",
			env:    map[string]string{"ONEDROP_STORAGE": "bogus"},
		},
		{
			nombre: "s3 sin variables",
			env:    map[string]string{"ONEDROP_STORAGE": "s3"},
		},
		{
			nombre: "part size demasiado pequeño",
			env:    map[string]string{"ONEDROP_PART_SIZE": "1"},
		},
		{
			nombre: "max size menor que part size",
			env: map[string]string{
				"ONEDROP_PART_SIZE": "8MiB",
				"ONEDROP_MAX_SIZE":  "1MiB",
			},
		},
		{
			nombre: "ttl cero",
			env:    map[string]string{"ONEDROP_TTL": "0s"},
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			for k, v := range base {
				t.Setenv(k, v)
			}
			for k, v := range caso.env {
				t.Setenv(k, v)
			}

			if _, err := Load(); err == nil {
				t.Fatal("Load() debería devolver error")
			}
		})
	}
}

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
