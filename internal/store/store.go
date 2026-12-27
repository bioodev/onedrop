// Paquete store guarda los metadatos de los envíos en SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Estados posibles de un envío.
const (
	StatePending  = "pending"  // creado, esperando trozos
	StateReady    = "ready"    // listo para descargar
	StateConsumed = "consumed" // descargado, pendiente de borrar el blob
	StateDeleted  = "deleted"  // lápida: el blob ya no existe
)

// ErrNotFound indica que no existe el envío.
var ErrNotFound = errors.New("envío no encontrado")

// Shipment es un envío registrado.
type Shipment struct {
	ID           string
	StorageKey   string
	Filename     string
	ContentType  string
	Size         int64
	PartSize     int64
	CreatedAt    time.Time
	ExpiresAt    time.Time
	MaxDownloads int
	Downloads    int
	State        string
	ConsumedAt   *time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS shipments (
	id            TEXT PRIMARY KEY,
	token_hash    BLOB NOT NULL UNIQUE,
	storage_key   TEXT NOT NULL,
	filename      TEXT NOT NULL,
	content_type  TEXT NOT NULL,
	size_bytes    INTEGER NOT NULL,
	part_size     INTEGER NOT NULL,
	created_at    INTEGER NOT NULL,
	expires_at    INTEGER NOT NULL,
	max_downloads INTEGER NOT NULL DEFAULT 1,
	downloads     INTEGER NOT NULL DEFAULT 0,
	state         TEXT NOT NULL DEFAULT 'pending',
	consumed_at   INTEGER
);

CREATE TABLE IF NOT EXISTS parts (
	shipment_id TEXT NOT NULL REFERENCES shipments(id) ON DELETE CASCADE,
	n           INTEGER NOT NULL,
	bytes       INTEGER NOT NULL,
	PRIMARY KEY (shipment_id, n)
);
`

// Store envuelve la base de datos.
type Store struct {
	db *sql.DB
}

// Open abre (y crea si hace falta) la base de datos.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	// SQLite y este volumen de trabajo no necesitan concurrencia de escritura:
	// una sola conexión evita bloqueos y mantiene el consumo bajo.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creando esquema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close cierra la base de datos.
func (s *Store) Close() error { return s.db.Close() }

// Create registra un envío nuevo en estado pending.
func (s *Store) Create(ctx context.Context, sh Shipment, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO shipments (id, token_hash, storage_key, filename, content_type,
			size_bytes, part_size, created_at, expires_at, max_downloads, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sh.ID, tokenHash, sh.StorageKey, sh.Filename, sh.ContentType,
		sh.Size, sh.PartSize, sh.CreatedAt.Unix(), sh.ExpiresAt.Unix(),
		sh.MaxDownloads, StatePending)
	return err
}

// Get devuelve un envío por id.
func (s *Store) Get(ctx context.Context, id string) (Shipment, error) {
	row := s.db.QueryRowContext(ctx, selectShipment+` WHERE id = ?`, id)
	sh, err := scanShipment(row)
	return sh, wrapNotFound(err)
}

// ByToken busca por hash de token sin consumirlo.
func (s *Store) ByToken(ctx context.Context, tokenHash []byte) (Shipment, error) {
	row := s.db.QueryRowContext(ctx, selectShipment+` WHERE token_hash = ?`, tokenHash)
	sh, err := scanShipment(row)
	return sh, wrapNotFound(err)
}

// AddPart registra un trozo recibido (idempotente).
func (s *Store) AddPart(ctx context.Context, id string, n int, bytes int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO parts (shipment_id, n, bytes) VALUES (?, ?, ?)
		ON CONFLICT (shipment_id, n) DO UPDATE SET bytes = excluded.bytes`, id, n, bytes)
	return err
}

// PartCount devuelve cuántos trozos distintos se han recibido.
func (s *Store) PartCount(ctx context.Context, id string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM parts WHERE shipment_id = ?`, id).Scan(&n)
	return n, err
}

// Ready marca el envío como descargable.
func (s *Store) Ready(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE shipments SET state = ? WHERE id = ? AND state = ?`, StateReady, id, StatePending)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Consume quema una descarga de forma atómica. Devuelve ErrNotFound si el
// token no existe y ErrNotAvailable si ya se consumió o caducó.
func (s *Store) Consume(ctx context.Context, tokenHash []byte, now time.Time) (Shipment, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE shipments
		SET downloads = downloads + 1, consumed_at = ?,
		    state = CASE WHEN downloads + 1 >= max_downloads THEN ? ELSE state END
		WHERE token_hash = ? AND state = ? AND expires_at > ? AND downloads < max_downloads
		RETURNING `+columns,
		now.Unix(), StateConsumed, tokenHash, StateReady, now.Unix())

	sh, err := scanShipment(row)
	if err == nil {
		return sh, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return sh, err
	}

	// Distinguir "no existe" de "ya no está disponible" para el código HTTP.
	if _, err := s.ByToken(ctx, tokenHash); errors.Is(err, ErrNotFound) {
		return Shipment{}, ErrNotFound
	}
	return Shipment{}, ErrNotAvailable
}

// Purge elimina el registro y sus trozos.
func (s *Store) Purge(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM shipments WHERE id = ?`, id)
	return err
}

// MarkDeleted deja una lápida para poder responder 410 (en vez de 404) si
// alguien reintenta el enlace. El barrido la purga al día siguiente.
func (s *Store) MarkDeleted(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE shipments SET state = ?, storage_key = '' WHERE id = ?`, StateDeleted, id)
	return err
}

// Expired devuelve los envíos que deben borrarse: caducados, ya consumidos
// (restos de una descarga en la que falló el borrado del blob) y lápidas
// antiguas.
func (s *Store) Expired(ctx context.Context, now time.Time) ([]Shipment, error) {
	rows, err := s.db.QueryContext(ctx, selectShipment+`
		WHERE state = ?
		   OR (state = ? AND consumed_at < ?)
		   OR (expires_at < ? AND state IN (?, ?))
		LIMIT 500`,
		StateConsumed, StateDeleted, now.Add(-24*time.Hour).Unix(),
		now.Unix(), StatePending, StateReady)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Shipment
	for rows.Next() {
		sh, err := scanShipment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// ErrNotAvailable indica que el envío existió pero ya no se puede descargar.
var ErrNotAvailable = errors.New("envío ya consumido o caducado")

const columns = `id, storage_key, filename, content_type, size_bytes, part_size,
	created_at, expires_at, max_downloads, downloads, state, consumed_at`

const selectShipment = `SELECT ` + columns + ` FROM shipments`

type scanner interface {
	Scan(dest ...any) error
}

func scanShipment(row scanner) (Shipment, error) {
	var (
		sh         Shipment
		created    int64
		expires    int64
		consumedAt sql.NullInt64
	)
	err := row.Scan(&sh.ID, &sh.StorageKey, &sh.Filename, &sh.ContentType, &sh.Size,
		&sh.PartSize, &created, &expires, &sh.MaxDownloads, &sh.Downloads,
		&sh.State, &consumedAt)
	if err != nil {
		return Shipment{}, err
	}
	sh.CreatedAt = time.Unix(created, 0)
	sh.ExpiresAt = time.Unix(expires, 0)
	if consumedAt.Valid {
		t := time.Unix(consumedAt.Int64, 0)
		sh.ConsumedAt = &t
	}
	return sh, nil
}

func wrapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
