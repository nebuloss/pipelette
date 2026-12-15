-- api_requests: the admin API's log: every call an API token made, and
-- every change made signed in (the UI's own reads, polled every few
-- seconds, are left out). The latest 1000 are kept. Times in Unix ms.
CREATE TABLE api_requests (
    id          INTEGER PRIMARY KEY,
    at          INTEGER NOT NULL,
    who         TEXT NOT NULL,
    method      TEXT NOT NULL,
    path        TEXT NOT NULL,
    status      INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    remote      TEXT NOT NULL DEFAULT ''
);
