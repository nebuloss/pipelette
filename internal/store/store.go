// Package store keeps listeners and accounts in an SQLite database in the
// state directory, so the admin UI can change them while pipelette runs
// and the changes survive a restart.
//
// The schema is a series of SQL files in migrations/, applied in order,
// each with what it needs beyond SQL (after.go) in the same transaction;
// PRAGMA user_version counts those applied. The store only stores: it
// checks nothing a constraint does not, and package control validates
// before writing.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/nebuloss/pipelette/internal/model"
)

//go:embed res/migrations/*.sql
var migrations embed.FS

// Errors the admin API turns into status codes.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

// Store is the database.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the database file and brings its schema up to
// date. created reports a database that had no schema yet.
func Open(ctx context.Context, file string) (s *Store, created bool, err error) {
	dsn := "file:" + file +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(ON)" +
		"&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, err
	}
	// One connection: writes are rare and small, and a single writer
	// never meets SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	s = &Store{db: db}
	created, err = s.migrate(ctx)
	if err != nil {
		db.Close()
		return nil, false, fmt.Errorf("%s: %w", file, err)
	}
	return s, created, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) (bool, error) {
	var have int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&have); err != nil {
		return false, err
	}
	names, err := fs.Glob(migrations, "res/migrations/*.sql")
	if err != nil {
		return false, err
	}
	sort.Strings(names)
	if have > len(names) {
		return false, fmt.Errorf("schema version %d is newer than this build (%d)", have, len(names))
	}
	for i := have; i < len(names); i++ {
		body, err := migrations.ReadFile(names[i])
		if err != nil {
			return false, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return false, fmt.Errorf("migration %s: %w", path.Base(names[i]), err)
		}
		if after := afterMigration[i+1]; after != nil {
			if err := after(ctx, tx); err != nil {
				tx.Rollback()
				return false, fmt.Errorf("migration %s: %w", path.Base(names[i]), err)
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
	}
	return have == 0, nil
}

// ---- listeners

const listenerCols = `id, uid, name, enabled, proto, options, transport, transport_options, addrs, backend, backend_options, term, max_conns, term_force, charset`

type scanner interface{ Scan(...any) error }

func scanListener(r scanner) (model.Listener, error) {
	var l model.Listener
	var opts, topts, bopts, addrs string
	err := r.Scan(&l.ID, &l.UID, &l.Name, &l.Enabled, &l.Proto, &opts, &l.Transport, &topts, &addrs, &l.Backend, &bopts, &l.Term, &l.MaxConns, &l.TermForce, &l.Charset)
	l.Options, l.TransportOptions, l.BackendOptions = raw(opts), raw(topts), raw(bopts)
	if err == nil {
		if jerr := json.Unmarshal([]byte(addrs), &l.Addrs); jerr != nil {
			return l, fmt.Errorf("listener %d: addrs: %w", l.ID, jerr)
		}
		if len(l.Addrs) > 0 {
			l.Addr = l.Addrs[0]
		}
	}
	return l, err
}

// Listeners returns every listener, by name.
func (s *Store) Listeners(ctx context.Context) ([]model.Listener, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+listenerCols+` FROM listeners ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Listener{}
	for rows.Next() {
		l, err := scanListener(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Listener returns one listener.
func (s *Store) Listener(ctx context.Context, id int64) (model.Listener, error) {
	l, err := scanListener(s.db.QueryRowContext(ctx, `SELECT `+listenerCols+` FROM listeners WHERE id = ?`, id))
	return l, notFound(err)
}

// CreateListener stores a new listener and returns it with its ID.
func (s *Store) CreateListener(ctx context.Context, l model.Listener) (model.Listener, error) {
	l.UID = NewUID()
	res, err := s.db.ExecContext(ctx, `INSERT INTO listeners (uid, name, enabled, proto, options, transport, transport_options, addrs, backend, backend_options, term, max_conns, term_force, charset)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.UID, l.Name, l.Enabled, l.Proto, text(l.Options), l.Transport, text(l.TransportOptions), addrsText(l), l.Backend, text(l.BackendOptions), l.Term, l.MaxConns, l.TermForce, l.Charset)
	if err != nil {
		return l, conflict(err)
	}
	l.ID, err = res.LastInsertId()
	return l, err
}

// UpdateListener replaces the listener with l.ID.
func (s *Store) UpdateListener(ctx context.Context, l model.Listener) error {
	res, err := s.db.ExecContext(ctx, `UPDATE listeners SET name = ?, enabled = ?, proto = ?, options = ?, transport = ?, transport_options = ?,
		addrs = ?, backend = ?, backend_options = ?, term = ?, max_conns = ?, term_force = ?, charset = ? WHERE id = ?`,
		l.Name, l.Enabled, l.Proto, text(l.Options), l.Transport, text(l.TransportOptions), addrsText(l), l.Backend, text(l.BackendOptions), l.Term, l.MaxConns, l.TermForce, l.Charset, l.ID)
	return affected(res, conflict(err))
}

// DeleteListener removes a listener.
func (s *Store) DeleteListener(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM listeners WHERE id = ?`, id)
	return affected(res, err)
}

// ---- accounts

const accountCols = `id, uid, listener_id, name, password, backend, backend_options, term, charset`

func scanAccount(r scanner) (model.Account, error) {
	var a model.Account
	var bopts string
	err := r.Scan(&a.ID, &a.UID, &a.Listener, &a.Name, &a.Password, &a.Backend, &bopts, &a.Term, &a.Charset)
	a.BackendOptions = raw(bopts)
	a.Keys = []model.Key{}
	return a, err
}

// Accounts returns every account with its keys, by server and name.
func (s *Store) Accounts(ctx context.Context) ([]model.Account, error) {
	return s.accounts(ctx, `SELECT `+accountCols+` FROM accounts ORDER BY listener_id, name`)
}

// AccountsOf returns one server's accounts with their keys, by name.
func (s *Store) AccountsOf(ctx context.Context, listener int64) ([]model.Account, error) {
	return s.accounts(ctx, `SELECT `+accountCols+` FROM accounts WHERE listener_id = ? ORDER BY name`, listener)
}

func (s *Store) accounts(ctx context.Context, query string, args ...any) ([]model.Account, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := []model.Account{}
	byID := map[int64]int{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		byID[a.ID] = len(out)
		out = append(out, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	keys, err := s.db.QueryContext(ctx, `SELECT id, account_id, line FROM account_keys ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer keys.Close()
	for keys.Next() {
		var k model.Key
		var owner int64
		if err := keys.Scan(&k.ID, &owner, &k.Line); err != nil {
			return nil, err
		}
		if i, ok := byID[owner]; ok {
			out[i].Keys = append(out[i].Keys, k)
		}
	}
	return out, keys.Err()
}

// Account returns one account with its keys.
func (s *Store) Account(ctx context.Context, id int64) (model.Account, error) {
	a, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ?`, id))
	if err != nil {
		return a, notFound(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, line FROM account_keys WHERE account_id = ? ORDER BY id`, id)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var k model.Key
		if err := rows.Scan(&k.ID, &k.Line); err != nil {
			return a, err
		}
		a.Keys = append(a.Keys, k)
	}
	return a, rows.Err()
}

// CreateAccount stores a new account, its password hash and keys, and
// returns it with its IDs.
func (s *Store) CreateAccount(ctx context.Context, a model.Account) (model.Account, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	a.UID = NewUID()
	res, err := tx.ExecContext(ctx, `INSERT INTO accounts (uid, listener_id, name, password, backend, backend_options, term, charset) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.UID, a.Listener, a.Name, a.Password, a.Backend, text(a.BackendOptions), a.Term, a.Charset)
	if err != nil {
		return a, conflict(err)
	}
	if a.ID, err = res.LastInsertId(); err != nil {
		return a, err
	}
	for i := range a.Keys {
		res, err := tx.ExecContext(ctx, `INSERT INTO account_keys (account_id, line) VALUES (?, ?)`, a.ID, a.Keys[i].Line)
		if err != nil {
			return a, conflict(err)
		}
		if a.Keys[i].ID, err = res.LastInsertId(); err != nil {
			return a, err
		}
	}
	if a.Keys == nil {
		a.Keys = []model.Key{}
	}
	return a, tx.Commit()
}

// UpdateAccount changes an account's name, backend and term. Its
// password and keys have their own calls; its server never changes.
func (s *Store) UpdateAccount(ctx context.Context, a model.Account) error {
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET name = ?, backend = ?, backend_options = ?, term = ?, charset = ? WHERE id = ?`,
		a.Name, a.Backend, text(a.BackendOptions), a.Term, a.Charset, a.ID)
	return affected(res, conflict(err))
}

// SetPassword stores a password hash; "" removes the password.
func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET password = ? WHERE id = ?`, hash, id)
	return affected(res, err)
}

// AddKey adds an SSH public key to an account.
func (s *Store) AddKey(ctx context.Context, account int64, line string) (model.Key, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO account_keys (account_id, line) VALUES (?, ?)`, account, line)
	if err != nil {
		if isConstraint(err, sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY) {
			return model.Key{}, ErrNotFound
		}
		return model.Key{}, conflict(err)
	}
	id, err := res.LastInsertId()
	return model.Key{ID: id, Line: line}, err
}

// DeleteKey removes one key of an account.
func (s *Store) DeleteKey(ctx context.Context, account, key int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM account_keys WHERE id = ? AND account_id = ?`, key, account)
	return affected(res, err)
}

// DeleteAccount removes an account and its keys.
func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	return affected(res, err)
}

// ---- helpers

func raw(s string) json.RawMessage {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return json.RawMessage(s)
}

func text(r json.RawMessage) string { return string(r) }

// addrsText is a listener's addresses as stored: a JSON array.
func addrsText(l model.Listener) string {
	as := l.AddrList()
	if as == nil {
		as = []string{}
	}
	j, _ := json.Marshal(as)
	return string(j)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func conflict(err error) error {
	if isConstraint(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return ErrConflict
	}
	return err
}

func isConstraint(err error, code int) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == code
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
