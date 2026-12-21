-- settings: the admin's global settings (Settings), one value per key, as
-- text; a key not here has its default. The first: max_conns, the
-- connections at most of every server together.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
