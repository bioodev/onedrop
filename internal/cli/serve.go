// Paquete cli implementa los subcomandos del binario.
package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/bioodev/onedrop/internal/api"
	"github.com/bioodev/onedrop/internal/blob"
	"github.com/bioodev/onedrop/internal/config"
	"github.com/bioodev/onedrop/internal/store"
)

// Serve arranca el servidor HTTP y el barrido periódico.
func Serve(version string, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	applyServeFlags(&cfg, args)

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	log.Info("almacenamiento", "tipo", cfg.Storage)

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return fmt.Errorf("creando directorio de datos: %w", err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("abriendo base de datos: %w", err)
	}
	defer st.Close()

	bl, err := newBlob(cfg, log)
	if err != nil {
		return err
	}

	srv, err := api.New(cfg, st, bl, log)
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go janitor(ctx, st, bl, log)

	errCh := make(chan error, 1)
	go func() {
		log.Info("onedrop escuchando",
			"version", version,
			"addr", cfg.Addr,
			"base_url", cfg.BaseURL,
			"data", cfg.DataDir,
			"part_size", api.HumanSize(cfg.PartSize),
			"max_size", api.HumanSize(cfg.MaxSize),
			"ttl", cfg.DefaultTTL.String(),
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("apagando")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}

// newBlob elige el backend de almacenamiento según la configuración.
func newBlob(cfg config.Server, log *slog.Logger) (blob.Blob, error) {
	if cfg.Storage != "s3" {
		bl, err := blob.NewLocal(filepath.Join(cfg.DataDir, "blobs"))
		if err != nil {
			return nil, fmt.Errorf("preparando almacenamiento local: %w", err)
		}
		return bl, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	bl, err := blob.NewS3(ctx, blob.S3Config{
		Endpoint:  cfg.S3.Endpoint,
		Bucket:    cfg.S3.Bucket,
		AccessKey: cfg.S3.AccessKey,
		SecretKey: cfg.S3.SecretKey,
		Region:    cfg.S3.Region,
		PathStyle: cfg.S3.PathStyle,
	})
	if err != nil {
		return nil, fmt.Errorf("conectando con S3: %w", err)
	}
	log.Info("s3 conectado", "endpoint", cfg.S3.Endpoint, "bucket", cfg.S3.Bucket)
	return bl, nil
}

// janitor borra envíos caducados y restos de descargas fallidas.
func janitor(ctx context.Context, st *store.Store, bl blob.Blob, log *slog.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	sweep := func() {
		shs, err := st.Expired(ctx, time.Now())
		if err != nil {
			log.Error("barrido: consultando", "err", err)
			return
		}
		for _, sh := range shs {
			if sh.StorageKey != "" {
				if err := bl.Delete(ctx, sh.StorageKey); err != nil {
					log.Error("barrido: borrando blob", "id", sh.ID, "err", err)
					continue
				}
			}
			if err := st.Purge(ctx, sh.ID); err != nil {
				log.Error("barrido: borrando registro", "id", sh.ID, "err", err)
				continue
			}
			log.Info("barrido: envío eliminado", "id", sh.ID, "state", sh.State)
		}
	}

	sweep()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
