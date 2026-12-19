// Package notify pushes new requests to the phone through ntfy, with "Feito"
// and "Ignorar" buttons that call the core back with a one-time token.
package notify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"time"
)

// TokenTTL is how long a button keeps working if nobody presses it.
const TokenTTL = 7 * 24 * time.Hour

// Tokens issues and checks one-time action tokens, one per request. Only the
// SHA-256 of a token is stored.
type Tokens struct {
	DB *sql.DB
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Issue creates a new token for a request, replacing any earlier one.
func (t *Tokens) Issue(ctx context.Context, requestID int64, now time.Time) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	_, err := t.DB.ExecContext(ctx, `
		INSERT INTO action_tokens(request_id, token_hash, expires_at) VALUES (?, ?, ?)
		ON CONFLICT(request_id) DO UPDATE SET token_hash = excluded.token_hash,
			expires_at = excluded.expires_at, used_at = NULL`,
		requestID, hashToken(token), now.Add(TokenTTL).Unix())
	return token, err
}

// Consume marks the token of a request as used. It returns false when the
// token is wrong, belongs to another request, expired or was already used.
func (t *Tokens) Consume(ctx context.Context, requestID int64, token string, now time.Time) (bool, error) {
	if token == "" {
		return false, nil
	}
	res, err := t.DB.ExecContext(ctx, `
		UPDATE action_tokens SET used_at = ?
		WHERE request_id = ? AND token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		now.Unix(), requestID, hashToken(token), now.Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
