package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"

	"github.com/nebuloss/pipelette/internal/secret"
)

// afterMigration runs, by schema version, what a migration needs beyond
// SQL, in the same transaction, right after its file.
var afterMigration = map[int]func(context.Context, *sql.Tx) error{
	12: lockMarked,
}

// lockedMark is what migration 012 writes in the password of an account
// that could not log in (no password, no keys, not a guest): such an
// account would now log on without a password. lockMarked gives each a
// fresh random password nobody knows, hashed as any other (package
// secret), so it still cannot log in until the administrator sets one.
const lockedMark = "!migration-012"

func lockMarked(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM accounts WHERE password = ?`, lockedMark)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		h, err := secret.Hash(base64.RawStdEncoding.EncodeToString(b))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET password = ? WHERE id = ?`, h, id); err != nil {
			return err
		}
	}
	return nil
}
