-- Settings, API tokens and the connection log.
--
-- extensions_off: extensions the admin turned off (Settings), by registry
-- kind and name; the others are on. A name a build no longer has is
-- ignored.
CREATE TABLE extensions_off (
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (kind, name)
);

-- api_tokens: credentials for scripts and agents (as ozone's), sent as
-- Authorization: Bearer <secret>. Only a SHA-256 of the secret is kept:
-- it is random and long, there is nothing to guess.
CREATE TABLE api_tokens (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    scope      TEXT NOT NULL,
    hash       TEXT NOT NULL UNIQUE,
    prefix     TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    last_used  INTEGER NOT NULL DEFAULT 0
);

-- connections: one row per connection a server took (or refused), written
-- when it ends; the latest few hundred of each server are kept. Times in
-- Unix milliseconds.
CREATE TABLE connections (
    id          INTEGER PRIMARY KEY,
    listener_id INTEGER NOT NULL REFERENCES listeners(id) ON DELETE CASCADE,
    started_at  INTEGER NOT NULL,
    ended_at    INTEGER NOT NULL,
    remote      TEXT NOT NULL,
    via         TEXT NOT NULL DEFAULT 'network',
    user        TEXT NOT NULL DEFAULT '',
    bytes_in    INTEGER NOT NULL DEFAULT 0,
    bytes_out   INTEGER NOT NULL DEFAULT 0,
    outcome     TEXT NOT NULL DEFAULT 'closed',
    error       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX connections_by_listener ON connections (listener_id, id);
