-- An account is a name and an optional password (and SSH keys where the
-- protocol takes them); without a password it logs on without one. The
-- guest flag goes.

-- An account that could not log in (no password, no keys, not a guest)
-- would now be open: it keeps not logging in. Its password is marked
-- here and replaced, right after this file, by the hash of a random
-- password nobody knows (store/after.go).
UPDATE accounts SET password = '!migration-012'
    WHERE guest = 0 AND password = ''
        AND NOT EXISTS (SELECT 1 FROM account_keys k WHERE k.account_id = accounts.id);

-- A guest is an account without a password. Its keys, if it had any,
-- go: a guest let anyone in, and keys without a password would now
-- make it key-only.
UPDATE accounts SET password = '' WHERE guest = 1;
DELETE FROM account_keys WHERE account_id IN (SELECT id FROM accounts WHERE guest = 1);

ALTER TABLE accounts DROP COLUMN guest;

-- telnet, raw and NS/VT with login off ran every connection as the
-- "user" option's name (default guest; GUEST on NS/VT), no account
-- needed. They now run as one of the server's accounts, the "account"
-- option: the account of that name (on NS/VT, the MPE user, upper
-- case), else a new one without a password. A name no account could
-- have becomes the default.
CREATE TEMP TABLE off_user AS
SELECT id, proto, CASE
        WHEN proto = 'hpvt' THEN CASE
            WHEN length(u) BETWEEN 1 AND 8 AND upper(u) GLOB '[A-Z]*' AND upper(u) NOT GLOB '*[^A-Z0-9]*' THEN upper(u)
            ELSE 'GUEST' END
        ELSE CASE
            WHEN length(u) BETWEEN 1 AND 64 AND u NOT GLOB '*[' || char(9, 10, 11, 12, 13, 32, 127) || ']*' THEN u
            ELSE 'guest' END
    END AS name
FROM (SELECT id, proto,
          CASE WHEN json_type(options, '$.user') = 'text' THEN trim(json_extract(options, '$.user')) ELSE '' END AS u
      FROM listeners
      WHERE proto IN ('telnet', 'raw', 'hpvt') AND json_valid(options) AND json_type(options, '$.login') = 'false');

INSERT INTO accounts (uid, listener_id, name)
    SELECT lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-'
            || substr('89ab', 1 + abs(random()) % 4, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))),
        o.id, o.name
    FROM off_user o
    WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.listener_id = o.id AND a.name = o.name);

UPDATE listeners SET options = json_set(json_remove(options, '$.user'), '$.account',
        (SELECT o.name FROM off_user o WHERE o.id = listeners.id))
    WHERE id IN (SELECT id FROM off_user);
DROP TABLE off_user;

-- With login on, "user" was refused: none should be left, but none may.
UPDATE listeners SET options = json_remove(options, '$.user')
    WHERE proto IN ('telnet', 'raw', 'hpvt') AND json_valid(options) AND json_type(options, '$.user') IS NOT NULL;
