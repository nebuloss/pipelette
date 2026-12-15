-- Account attributes: what a protocol keeps for each of its accounts
-- beyond pipelette's own (plugin.AccountSpec), as a JSON object, secrets
-- as password hashes. Empty: none.
ALTER TABLE accounts ADD COLUMN attrs TEXT NOT NULL DEFAULT '';

-- HP NS/VT accounts follow MPE's accounting structure: each is an MPE
-- user of an MPE account, named USER.ACCOUNT (one to eight letters and
-- digits each, a letter first, upper case), with a home group. Until
-- now every account of an NS/VT server was a user of one MPE account,
-- the mpe emulation's "account" option (PIPELINE when not set), with
-- its "group" option (PUB) as home group. Each account becomes
-- NAME.ACCOUNT with that home group (none stored for PUB, the default):
-- test becomes TEST.PIPELINE. A name already USER.ACCOUNT stays, in
-- upper case. A name that is no MPE user name, or one that another
-- account of the server already takes once in upper case, becomes Un
-- (n its row number).
CREATE TEMP TABLE mpe_old AS
SELECT a.id, a.listener_id,
    CASE WHEN instr(a.name, '.') > 0 THEN upper(substr(a.name, 1, instr(a.name, '.') - 1)) ELSE upper(a.name) END AS user,
    CASE
        WHEN instr(a.name, '.') > 0 THEN upper(substr(a.name, instr(a.name, '.') + 1))
        WHEN l.backend = 'mpe' AND json_valid(l.backend_options) AND json_type(l.backend_options, '$.account') = 'text'
            THEN upper(json_extract(l.backend_options, '$.account'))
        WHEN l.backend = '' AND a.backend = 'mpe' AND json_valid(a.backend_options) AND json_type(a.backend_options, '$.account') = 'text'
            THEN upper(json_extract(a.backend_options, '$.account'))
        ELSE 'PIPELINE'
    END AS acct,
    CASE
        WHEN l.backend = 'mpe' AND json_valid(l.backend_options) AND json_type(l.backend_options, '$.group') = 'text'
            THEN upper(json_extract(l.backend_options, '$.group'))
        WHEN l.backend = '' AND a.backend = 'mpe' AND json_valid(a.backend_options) AND json_type(a.backend_options, '$.group') = 'text'
            THEN upper(json_extract(a.backend_options, '$.group'))
        ELSE 'PUB'
    END AS home
FROM accounts a JOIN listeners l ON l.id = a.listener_id
WHERE l.proto = 'hpvt';

UPDATE mpe_old SET user = 'U' || id
    WHERE NOT (length(user) BETWEEN 1 AND 8 AND user GLOB '[A-Z]*' AND user NOT GLOB '*[^A-Z0-9]*');
UPDATE mpe_old SET acct = 'PIPELINE'
    WHERE NOT (length(acct) BETWEEN 1 AND 8 AND acct GLOB '[A-Z]*' AND acct NOT GLOB '*[^A-Z0-9]*');
UPDATE mpe_old SET home = 'PUB'
    WHERE NOT (length(home) BETWEEN 1 AND 8 AND home GLOB '[A-Z]*' AND home NOT GLOB '*[^A-Z0-9]*');

CREATE TEMP TABLE mpe_new AS
SELECT id,
    CASE WHEN row_number() OVER (PARTITION BY listener_id, user, acct ORDER BY id) = 1 THEN user ELSE 'U' || id END
        || '.' || acct AS name,
    CASE WHEN home = 'PUB' THEN '' ELSE json_object('home_group', home) END AS attrs
FROM mpe_old;

-- Two steps, so no name is taken twice on the way.
UPDATE accounts SET name = '#' || id WHERE id IN (SELECT id FROM mpe_new);
UPDATE accounts SET
    name = (SELECT n.name FROM mpe_new n WHERE n.id = accounts.id),
    attrs = (SELECT n.attrs FROM mpe_new n WHERE n.id = accounts.id)
WHERE id IN (SELECT id FROM mpe_new);

-- An NS/VT server's "user" (who connections run as with login off) is
-- USER.ACCOUNT too.
CREATE TEMP TABLE vt_user AS
SELECT id,
    CASE WHEN instr(u, '.') > 0 THEN upper(substr(u, 1, instr(u, '.') - 1)) ELSE upper(u) END AS user,
    CASE
        WHEN instr(u, '.') > 0 THEN upper(substr(u, instr(u, '.') + 1))
        WHEN backend = 'mpe' AND json_valid(backend_options) AND json_type(backend_options, '$.account') = 'text'
            THEN upper(json_extract(backend_options, '$.account'))
        ELSE 'PIPELINE'
    END AS acct
FROM (SELECT id, backend, backend_options, json_extract(options, '$.user') AS u FROM listeners
      WHERE proto = 'hpvt' AND json_valid(options) AND json_type(options, '$.user') = 'text');

UPDATE vt_user SET acct = 'PIPELINE'
    WHERE NOT (length(acct) BETWEEN 1 AND 8 AND acct GLOB '[A-Z]*' AND acct NOT GLOB '*[^A-Z0-9]*');
UPDATE listeners SET options = (
    SELECT CASE WHEN length(v.user) BETWEEN 1 AND 8 AND v.user GLOB '[A-Z]*' AND v.user NOT GLOB '*[^A-Z0-9]*'
        THEN json_set(listeners.options, '$.user', v.user || '.' || v.acct)
        ELSE json_remove(listeners.options, '$.user') END
    FROM vt_user v WHERE v.id = listeners.id)
WHERE id IN (SELECT id FROM vt_user);

-- The mpe emulation no longer has "account" and "group" options: the
-- accounting structure is the host's (the NS/VT server's accounts).
UPDATE listeners SET backend_options = json_remove(backend_options, '$.account', '$.group')
    WHERE backend = 'mpe' AND json_valid(backend_options);
UPDATE listeners SET backend_options = '' WHERE backend_options = '{}';
UPDATE accounts SET backend_options = json_remove(backend_options, '$.account', '$.group')
    WHERE backend = 'mpe' AND json_valid(backend_options);
UPDATE accounts SET backend_options = '' WHERE backend_options = '{}';

DROP TABLE mpe_old;
DROP TABLE mpe_new;
DROP TABLE vt_user;
