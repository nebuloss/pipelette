-- pipelette's log, kept across restarts: the latest records (KeepLogs),
-- debug included, as the admin UI's Logs pages show them. seq is the
-- record's number in the in-memory ring, which goes on from the last one.
CREATE TABLE logs (
    seq   INTEGER PRIMARY KEY,
    at    INTEGER NOT NULL,
    level TEXT NOT NULL,
    msg   TEXT NOT NULL,
    attrs TEXT NOT NULL DEFAULT ''
);
