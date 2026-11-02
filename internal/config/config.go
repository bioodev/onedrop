// Paquete config centraliza la configuración por variables de entorno.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Server es la configuración del proceso servidor.
type Server struct {
	Addr       string
	DataDir    string
	DBPath     string
	BaseURL    string
	Token      string
	PartSize   int64
	MaxSize    int64
	DefaultTTL time.Duration
	MaxTTL     time.Duration

	// Almacenamiento: "local" (por defecto) o "s3".
	Storage string
	S3      S3Config
}

// S3Config configura un backend compatible con S3 (Garage, MinIO, R2...).
type S3Config struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
	PathStyle bool
}

// Client es la configuración del cliente (send/get).
type Client struct {
	Server string
	Token  string
	Basic  string // usuario:clave del basic auth del proxy (opcional)
}

// Load lee la configuración del servidor desde el entorno.
func Load() (Server, error) {
	c := Server{
		Addr:       envOr("ONEDROP_ADDR", ":8080"),
		DataDir:    envOr("ONEDROP_DATA", "data"),
		BaseURL:    strings.TrimRight(envOr("ONEDROP_BASE_URL", "http://localhost:8080"), "/"),
		Token:      os.Getenv("ONEDROP_TOKEN"),
		PartSize:   32 << 20,
		MaxSize:    10 << 30,
		DefaultTTL: 24 * time.Hour,
		MaxTTL:     7 * 24 * time.Hour,
	}
	c.DBPath = envOr("ONEDROP_DB", filepath.Join(c.DataDir, "onedrop.db"))

	c.Storage = strings.ToLower(envOr("ONEDROP_STORAGE", "local"))
	switch c.Storage {
	case "local":
	case "s3":
		c.S3 = S3Config{
			Endpoint:  strings.TrimRight(os.Getenv("ONEDROP_S3_ENDPOINT"), "/"),
			Bucket:    os.Getenv("ONEDROP_S3_BUCKET"),
			AccessKey: os.Getenv("ONEDROP_S3_ACCESS_KEY"),
			SecretKey: os.Getenv("ONEDROP_S3_SECRET_KEY"),
			Region:    envOr("ONEDROP_S3_REGION", "garage"),
			PathStyle: envOr("ONEDROP_S3_PATH_STYLE", "true") != "false",
		}
		if c.S3.Endpoint == "" || c.S3.Bucket == "" ||
			c.S3.AccessKey == "" || c.S3.SecretKey == "" {
			return c, errors.New("con ONEDROP_STORAGE=s3 hacen falta ONEDROP_S3_ENDPOINT, ONEDROP_S3_BUCKET, ONEDROP_S3_ACCESS_KEY y ONEDROP_S3_SECRET_KEY")
		}
	default:
		return c, fmt.Errorf("ONEDROP_STORAGE=%q no válido (local|s3)", c.Storage)
	}

	var err error
	if c.PartSize, err = sizeEnv("ONEDROP_PART_SIZE", c.PartSize); err != nil {
		return c, err
	}
	if c.MaxSize, err = sizeEnv("ONEDROP_MAX_SIZE", c.MaxSize); err != nil {
		return c, err
	}
	if c.DefaultTTL, err = durationEnv("ONEDROP_TTL", c.DefaultTTL); err != nil {
		return c, err
	}
	if c.MaxTTL, err = durationEnv("ONEDROP_MAX_TTL", c.MaxTTL); err != nil {
		return c, err
	}

	switch {
	case c.Token == "":
		return c, errors.New("ONEDROP_TOKEN es obligatorio (token compartido para crear envíos)")
	case c.PartSize < 1<<20:
		return c, fmt.Errorf("ONEDROP_PART_SIZE demasiado pequeño: %d", c.PartSize)
	case c.MaxSize < c.PartSize:
		return c, fmt.Errorf("ONEDROP_MAX_SIZE (%d) debe ser mayor que ONEDROP_PART_SIZE (%d)", c.MaxSize, c.PartSize)
	case c.DefaultTTL <= 0 || c.MaxTTL < c.DefaultTTL:
		return c, fmt.Errorf("TTL inválido: default=%s max=%s", c.DefaultTTL, c.MaxTTL)
	}
	return c, nil
}

// LoadClient lee la configuración del cliente desde el entorno.
func LoadClient() Client {
	return Client{
		Server: strings.TrimRight(os.Getenv("ONEDROP_SERVER"), "/"),
		Token:  os.Getenv("ONEDROP_TOKEN"),
		Basic:  os.Getenv("ONEDROP_BASIC_AUTH"),
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func sizeEnv(key string, def int64) (int64, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := ParseSize(v)
	if err != nil {
		return def, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

// ParseSize acepta bytes o sufijos tipo 32MiB, 1.5G, 500MB.
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return 0, errors.New("tamaño vacío")
	}

	units := []struct {
		suffix string
		mult   float64
	}{
		{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30}, {"TIB", 1 << 40},
		{"KB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12},
		{"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30}, {"T", 1 << 40},
		{"B", 1},
	}

	mult := 1.0
	num := s
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			mult = u.mult
			num = strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			break
		}
	}

	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, fmt.Errorf("tamaño inválido %q", s)
	}
	if f <= 0 {
		return 0, fmt.Errorf("tamaño inválido %q", s)
	}
	return int64(f * mult), nil
}
