package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ---- extensions turned off

// ExtensionsOff returns the extensions turned off, by kind.
func (s *Store) ExtensionsOff(ctx context.Context) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, name FROM extensions_off ORDER BY kind, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var k, n string
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = append(out[k], n)
	}
	return out, rows.Err()
}

// SetExtension turns an extension on or off.
func (s *Store) SetExtension(ctx context.Context, kind, name string, on bool) error {
	var err error
	if on {
		_, err = s.db.ExecContext(ctx, `DELETE FROM extensions_off WHERE kind = ? AND name = ?`, kind, name)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO extensions_off (kind, name) VALUES (?, ?)`, kind, name)
	}
	return err
}

// ---- global settings

// Setting is a global setting's stored value; ok false when it has none
// (its default applies).
func (s *Store) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// SetSetting stores a global setting's value.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ---- API tokens

// Token scopes: read changes nothing; full changes everything the UI
// does, except the tokens themselves.
const (
	ScopeRead = "read"
	ScopeFull = "full"
)

var tokenNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// CheckToken says why a token cannot have this name or scope.
func CheckToken(name, scope string) error {
	if !tokenNameRE.MatchString(name) {
		return errors.New("a token's name is 1 to 64 letters, digits, dots, dashes or underscores")
	}
	if scope != ScopeRead && scope != ScopeFull {
		return fmt.Errorf("scope %q: read or full", scope)
	}
	return nil
}

// TokenPrefix starts every secret, so a leaked one is recognizable.
const TokenPrefix = "plt_"

// Token is an API token, without its secret.
type Token struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Scope    string    `json:"scope"`
	Prefix   string    `json:"prefix"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used,omitzero"`
}

// AddToken creates a token and returns its secret, which nothing keeps.
// The caller checks the name and scope.
func (s *Store) AddToken(ctx context.Context, name, scope string) (Token, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return Token{}, "", err
	}
	secret := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	t := Token{Name: name, Scope: scope, Prefix: secret[:len(TokenPrefix)+6], Created: time.Now()}
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_tokens (name, scope, hash, prefix, created_at) VALUES (?, ?, ?, ?, ?)`,
		name, scope, hashToken(secret), t.Prefix, t.Created.UnixMilli())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Token{}, "", ErrConflict
		}
		return Token{}, "", err
	}
	t.ID, _ = res.LastInsertId()
	return t, secret, nil
}

func hashToken(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

const tokenCols = `id, name, scope, prefix, created_at, last_used`

// Tokens lists the tokens, by name.
func (s *Store) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+tokenCols+` FROM api_tokens ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TokenBySecret is the token a secret belongs to, or ErrNotFound.
func (s *Store) TokenBySecret(ctx context.Context, secret string) (Token, error) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return Token{}, ErrNotFound
	}
	t, err := scanToken(s.db.QueryRowContext(ctx, `SELECT `+tokenCols+` FROM api_tokens WHERE hash = ?`, hashToken(secret)))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	return t, err
}

// DeleteToken revokes a token.
func (s *Store) DeleteToken(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	return affected(res, err)
}

// TouchToken records when a token was last used.
func (s *Store) TouchToken(ctx context.Context, id int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used = ? WHERE id = ?`, at.UnixMilli(), id)
	return err
}

type rowScanner interface{ Scan(...any) error }

func scanToken(r rowScanner) (Token, error) {
	var t Token
	var created, used int64
	if err := r.Scan(&t.ID, &t.Name, &t.Scope, &t.Prefix, &created, &used); err != nil {
		return Token{}, err
	}
	t.Created = time.UnixMilli(created)
	if used > 0 {
		t.LastUsed = time.UnixMilli(used)
	}
	return t, nil
}

// ---- connections

// Connection is one connection a server took or refused.
type Connection struct {
	ID       int64     `json:"id"`
	Listener int64     `json:"listener_id"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended,omitzero"`
	Remote   string    `json:"remote"`
	// Via is "network", "admin" (the admin UI's terminal) or "proxy" (a
	// proxy server's tunnel, ProxyID).
	Via     string `json:"via"`
	User    string `json:"user,omitempty"`
	In      int64  `json:"bytes_in"`
	Out     int64  `json:"bytes_out"`
	Outcome string `json:"outcome"` // closed, error, refused, open
	Error   string `json:"error,omitempty"`
	// ProxyID is the proxy server it came through (Via "proxy");
	// ReachedID, on a proxy server's connection, the server its tunnel
	// reached. Listener ids, 0 for none; a removed one stays a number.
	ProxyID   int64 `json:"proxy_id,omitempty"`
	ReachedID int64 `json:"reached_id,omitempty"`
}

// KeepConnections is how many connections of each server are kept.
const KeepConnections = 500

// AddConnection records a finished connection and drops the oldest of
// its server beyond KeepConnections.
func (s *Store) AddConnection(ctx context.Context, c Connection) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO connections (listener_id, started_at, ended_at, remote, via, user, bytes_in, bytes_out, outcome, error, proxy_id, reached_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Listener, c.Started.UnixMilli(), c.Ended.UnixMilli(), c.Remote, c.Via, c.User, c.In, c.Out, c.Outcome, c.Error, c.ProxyID, c.ReachedID)
	if err != nil {
		return fmt.Errorf("record connection: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM connections WHERE listener_id = ? AND id <= (
		SELECT id FROM connections WHERE listener_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`, c.Listener, c.Listener, KeepConnections)
	return err
}

// Connections returns the latest connections, newest first: of one
// server (listener > 0) or of all.
func (s *Store) Connections(ctx context.Context, listener int64, limit int) ([]Connection, error) {
	q := `SELECT id, listener_id, started_at, ended_at, remote, via, user, bytes_in, bytes_out, outcome, error, proxy_id, reached_id FROM connections`
	args := []any{}
	if listener > 0 {
		q += ` WHERE listener_id = ?`
		args = append(args, listener)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Connection{}
	for rows.Next() {
		var c Connection
		var st, en int64
		if err := rows.Scan(&c.ID, &c.Listener, &st, &en, &c.Remote, &c.Via, &c.User, &c.In, &c.Out, &c.Outcome, &c.Error, &c.ProxyID, &c.ReachedID); err != nil {
			return nil, err
		}
		c.Started, c.Ended = time.UnixMilli(st), time.UnixMilli(en)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- the admin API's log

// APIRequest is one admin API call.
type APIRequest struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Who    string    `json:"who"` // "admin" (signed in) or "token:<name>"
	Method string    `json:"method"`
	Path   string    `json:"path"`
	Status int       `json:"status"`
	// DurationMS is how long the answer took.
	DurationMS int64  `json:"duration_ms"`
	Remote     string `json:"remote,omitempty"`
}

// KeepAPIRequests is how many API calls are kept.
const KeepAPIRequests = 1000

// AddAPIRequest records an API call and drops the oldest beyond
// KeepAPIRequests.
func (s *Store) AddAPIRequest(ctx context.Context, r APIRequest) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO api_requests (at, who, method, path, status, duration_ms, remote) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.At.UnixMilli(), r.Who, r.Method, r.Path, r.Status, r.DurationMS, r.Remote)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM api_requests WHERE id <= (SELECT id FROM api_requests ORDER BY id DESC LIMIT 1 OFFSET ?)`, KeepAPIRequests)
	return err
}

// APIRequests returns the latest API calls, newest first.
func (s *Store) APIRequests(ctx context.Context, limit int) ([]APIRequest, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, who, method, path, status, duration_ms, remote FROM api_requests ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIRequest{}
	for rows.Next() {
		var r APIRequest
		var at int64
		if err := rows.Scan(&r.ID, &at, &r.Who, &r.Method, &r.Path, &r.Status, &r.DurationMS, &r.Remote); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- public ids

// NewUID returns a random UUID (version 4).
func NewUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Kind is a table whose rows have a public UID.
type Kind string

const (
	Listeners Kind = "listeners"
	Accounts  Kind = "accounts"
)

// IDOf is the row id of the server or account (kind) with this UID; a
// UID of the other kind is not found.
func (s *Store) IDOf(ctx context.Context, kind Kind, uid string) (int64, error) {
	if kind != Listeners && kind != Accounts {
		return 0, fmt.Errorf("no UIDs in %q", kind)
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM `+string(kind)+` WHERE uid = ?`, uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}
