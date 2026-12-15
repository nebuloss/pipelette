-- Listeners and accounts: what the administrator edits while pipelette
-- runs. Extension options are JSON objects kept as text ('' for none);
-- the extension that owns them decodes them.

CREATE TABLE listeners (
    id                INTEGER PRIMARY KEY,
    name              TEXT    NOT NULL UNIQUE,
    enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    proto             TEXT    NOT NULL,
    options           TEXT    NOT NULL DEFAULT '',
    transport         TEXT    NOT NULL,
    transport_options TEXT    NOT NULL DEFAULT '',
    addr              TEXT    NOT NULL,
    backend           TEXT    NOT NULL DEFAULT '',
    backend_options   TEXT    NOT NULL DEFAULT '',
    term              TEXT    NOT NULL,
    max_conns         INTEGER NOT NULL CHECK (max_conns >= 0)
);

CREATE TABLE accounts (
    id              INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL UNIQUE,
    -- A package secret hash, '' for no password login.
    password        TEXT    NOT NULL DEFAULT '',
    guest           INTEGER NOT NULL DEFAULT 0 CHECK (guest IN (0, 1)),
    backend         TEXT    NOT NULL DEFAULT '',
    backend_options TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE account_keys (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    -- The key in authorized_keys format.
    line       TEXT    NOT NULL,
    UNIQUE (account_id, line)
);
