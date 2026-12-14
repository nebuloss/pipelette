-- Stable public ids: a server's and an account's URLs in the admin UI use
-- a random UUID rather than the row number, which says how many came
-- before and is reused after a restore.
ALTER TABLE listeners ADD COLUMN uid TEXT NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN uid TEXT NOT NULL DEFAULT '';
UPDATE listeners SET uid = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-'
    || substr('89ab', 1 + abs(random()) % 4, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)));
UPDATE accounts SET uid = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-'
    || substr('89ab', 1 + abs(random()) % 4, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)));
CREATE UNIQUE INDEX listeners_uid ON listeners (uid);
CREATE UNIQUE INDEX accounts_uid ON accounts (uid);
