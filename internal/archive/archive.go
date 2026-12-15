// Package archive stores every response of an external source unmodified, before anything parses it.
//
// Bodies are compressed with zstd and content-addressed by the sha256 of the uncompressed body, so
// repeated identical responses cost one row in raw_fetch and nothing more.
package archive

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/klauspost/compress/zstd"
)

// Record is one request to an external source and its outcome.
type Record struct {
	FetchedAt  time.Time
	Source     string // e.g. "db-openboards"
	Endpoint   string // e.g. "departures"
	Request    any    // request parameters, marshalled to JSON. Never include credentials.
	HTTPStatus int    // 0 when no response was received
	Duration   time.Duration
	Err        error
	Body       []byte // nil when there was no body
}

// Archive writes records to the raw_fetch and raw_body tables.
type Archive struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Archive { return &Archive{pool: pool} }

// Write stores the record and its body in one transaction.
func (a *Archive) Write(ctx context.Context, r Record) error {
	req, err := json.Marshal(r.Request)
	if err != nil {
		return fmt.Errorf("archive: marshal request: %w", err)
	}
	if r.Request == nil {
		req = []byte("{}")
	}

	var hash []byte
	var compressed []byte
	if r.Body != nil {
		hash = Hash(r.Body)
		compressed = Compress(r.Body)
	}

	return pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
		if hash != nil {
			if _, err := tx.Exec(ctx,
				`INSERT INTO raw_body (hash, encoding, size, body) VALUES ($1, 'zstd', $2, $3)
				 ON CONFLICT (hash) DO NOTHING`,
				hash, len(r.Body), compressed); err != nil {
				return fmt.Errorf("archive: insert body: %w", err)
			}
		}
		var status *int
		if r.HTTPStatus != 0 {
			status = &r.HTTPStatus
		}
		var errText *string
		if r.Err != nil {
			s := r.Err.Error()
			errText = &s
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO raw_fetch (fetched_at, source, endpoint, request, http_status, duration_ms, error, body_hash)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			r.FetchedAt, r.Source, r.Endpoint, req, status, r.Duration.Milliseconds(), errText, hash); err != nil {
			return fmt.Errorf("archive: insert fetch: %w", err)
		}
		return nil
	})
}

// Body loads and decompresses an archived body by its hash.
func (a *Archive) Body(ctx context.Context, hash []byte) ([]byte, error) {
	var encoding string
	var body []byte
	if err := a.pool.QueryRow(ctx, `SELECT encoding, body FROM raw_body WHERE hash = $1`, hash).Scan(&encoding, &body); err != nil {
		return nil, fmt.Errorf("archive: load body: %w", err)
	}
	if encoding != "zstd" {
		return nil, fmt.Errorf("archive: unknown encoding %q", encoding)
	}
	return Decompress(body)
}

// Hash returns the content address of an uncompressed body.
func Hash(body []byte) []byte {
	sum := sha256.Sum256(body)
	return sum[:]
}

var (
	encoder, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	decoder, _ = zstd.NewReader(nil)
)

// Compress compresses a body with zstd. Safe for concurrent use.
func Compress(body []byte) []byte { return encoder.EncodeAll(body, nil) }

// Decompress reverses Compress. Safe for concurrent use.
func Decompress(data []byte) ([]byte, error) { return decoder.DecodeAll(data, nil) }
