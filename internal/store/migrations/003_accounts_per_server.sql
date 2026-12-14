-- Accounts belong to a server: each server has its own, made on its page
-- (pipelette is a test server; sharing accounts between servers only made
-- them harder to follow). Migration 002's accounts belonged to a server
-- type: each is copied into every server of its type that let it sign in
-- (every one, or those whose selection named it), keys and all. The
-- servers' selection goes.

CREATE TABLE accounts_new (
    id              INTEGER PRIMARY KEY,
    listener_id     INTEGER NOT NULL REFERENCES listeners (id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    password        TEXT    NOT NULL DEFAULT '',
    guest           INTEGER NOT NULL DEFAULT 0 CHECK (guest IN (0, 1)),
    backend         TEXT    NOT NULL DEFAULT '',
    backend_options TEXT    NOT NULL DEFAULT '',
    old_id          INTEGER,
    UNIQUE (listener_id, name)
);

INSERT INTO accounts_new (listener_id, name, password, guest, backend, backend_options, old_id)
    SELECT l.id, a.name, a.password, a.guest, a.backend, a.backend_options, a.id
    FROM listeners l JOIN accounts a ON a.proto = l.proto
    WHERE l.accounts_only = 0
       OR EXISTS (SELECT 1 FROM json_each(l.accounts) j WHERE j.value = a.id)
    ORDER BY l.id, a.name;

CREATE TABLE account_keys_new (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts_new (id) ON DELETE CASCADE,
    line       TEXT    NOT NULL,
    UNIQUE (account_id, line)
);

INSERT INTO account_keys_new (account_id, line)
    SELECT n.id, k.line
    FROM account_keys k JOIN accounts_new n ON n.old_id = k.account_id
    ORDER BY n.id, k.id;

DROP TABLE account_keys;
DROP TABLE accounts;
ALTER TABLE accounts_new DROP COLUMN old_id;
ALTER TABLE accounts_new RENAME TO accounts;
ALTER TABLE account_keys_new RENAME TO account_keys;
ALTER TABLE listeners DROP COLUMN accounts_only;
ALTER TABLE listeners DROP COLUMN accounts;
