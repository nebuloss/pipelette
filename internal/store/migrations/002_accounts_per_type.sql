-- Accounts belong to a server type (a protocol): SSH accounts are known to
-- every SSH server, telnet accounts to every telnet server. An account's
-- name is unique within its type.
--
-- Existing accounts were known to every server: each is copied into the
-- three types that had accounts then (ssh, telnet, raw), with its keys
-- where keys mean something (ssh).

CREATE TABLE accounts_new (
    id              INTEGER PRIMARY KEY,
    proto           TEXT    NOT NULL,
    name            TEXT    NOT NULL,
    password        TEXT    NOT NULL DEFAULT '',
    guest           INTEGER NOT NULL DEFAULT 0 CHECK (guest IN (0, 1)),
    backend         TEXT    NOT NULL DEFAULT '',
    backend_options TEXT    NOT NULL DEFAULT '',
    UNIQUE (proto, name)
);

INSERT INTO accounts_new (proto, name, password, guest, backend, backend_options)
    SELECT p.proto, a.name, a.password, a.guest, a.backend, a.backend_options
    FROM accounts a, (SELECT 'ssh' AS proto UNION ALL SELECT 'telnet' UNION ALL SELECT 'raw') p;

CREATE TABLE account_keys_new (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts_new (id) ON DELETE CASCADE,
    line       TEXT    NOT NULL,
    UNIQUE (account_id, line)
);

INSERT INTO account_keys_new (account_id, line)
    SELECT n.id, k.line
    FROM account_keys k
    JOIN accounts a ON a.id = k.account_id
    JOIN accounts_new n ON n.name = a.name AND n.proto = 'ssh';

DROP TABLE account_keys;
DROP TABLE accounts;
ALTER TABLE accounts_new RENAME TO accounts;
ALTER TABLE account_keys_new RENAME TO account_keys;

-- A server may limit sign-in to some accounts of its type: accounts_only,
-- and their IDs as a JSON array in accounts. Off: every account.
ALTER TABLE listeners ADD COLUMN accounts_only INTEGER NOT NULL DEFAULT 0 CHECK (accounts_only IN (0, 1));
ALTER TABLE listeners ADD COLUMN accounts TEXT NOT NULL DEFAULT '[]';
