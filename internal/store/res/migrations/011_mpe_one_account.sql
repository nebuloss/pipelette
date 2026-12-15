-- An HP NS/VT account is an ordinary account again: a name and a
-- password. Its name is the MPE user, of the one account PIPELINE, group
-- PUB. Migration 010 named NS/VT accounts USER.ACCOUNT, with attributes
-- (home group, account password): each becomes USER; one whose user name
-- another account of the server took before (by row number), or that is
-- no MPE user name, becomes Un (n its row number). The attributes go,
-- with their column.
CREATE TEMP TABLE vt_acc AS
SELECT id, listener_id, user,
    row_number() OVER (PARTITION BY listener_id, user ORDER BY id) = 1
        AND length(user) BETWEEN 1 AND 8 AND user GLOB '[A-Z]*' AND user NOT GLOB '*[^A-Z0-9]*' AS keep
FROM (SELECT a.id, a.listener_id,
          upper(CASE WHEN instr(a.name, '.') > 0 THEN substr(a.name, 1, instr(a.name, '.') - 1) ELSE a.name END) AS user
      FROM accounts a JOIN listeners l ON l.id = a.listener_id
      WHERE l.proto = 'hpvt');

-- A user named like an Un given to another account becomes Un too.
UPDATE vt_acc SET keep = 0
    WHERE keep AND EXISTS (SELECT 1 FROM vt_acc o
        WHERE o.listener_id = vt_acc.listener_id AND NOT o.keep AND 'U' || o.id = vt_acc.user);

CREATE TEMP TABLE vt_new AS
SELECT id, CASE WHEN keep THEN user ELSE 'U' || id END AS name FROM vt_acc;
DROP TABLE vt_acc;

-- Two steps, so no name is taken twice on the way.
UPDATE accounts SET name = '#' || id WHERE id IN (SELECT id FROM vt_new);
UPDATE accounts SET name = (SELECT n.name FROM vt_new n WHERE n.id = accounts.id)
    WHERE id IN (SELECT id FROM vt_new);
DROP TABLE vt_new;

ALTER TABLE accounts DROP COLUMN attrs;

-- An NS/VT server's "user" (who connections run as with login off) is
-- the user alone.
UPDATE listeners SET options = json_set(options, '$.user',
        upper(substr(json_extract(options, '$.user'), 1, instr(json_extract(options, '$.user'), '.') - 1)))
    WHERE proto = 'hpvt' AND json_valid(options) AND json_type(options, '$.user') = 'text'
        AND instr(json_extract(options, '$.user'), '.') > 1;
