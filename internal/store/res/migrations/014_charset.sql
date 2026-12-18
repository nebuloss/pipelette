-- The character set a server sends and reads on the wire (package
-- charset), and an account's own; '' for an account: the server's.
ALTER TABLE listeners ADD COLUMN charset TEXT NOT NULL DEFAULT 'utf-8';
ALTER TABLE accounts ADD COLUMN charset TEXT NOT NULL DEFAULT '';

-- The progress emulation had its own "charset" option (utf-8,
-- iso-8859-1, iso-8859-15): it is now the server's or the account's
-- character set, which every emulation shares.
UPDATE listeners SET charset = json_extract(backend_options, '$.charset'),
        backend_options = json_remove(backend_options, '$.charset')
    WHERE backend = 'progress' AND json_valid(backend_options)
        AND json_extract(backend_options, '$.charset') IN ('utf-8', 'iso-8859-1', 'iso-8859-15');
UPDATE accounts SET charset = json_extract(backend_options, '$.charset'),
        backend_options = json_remove(backend_options, '$.charset')
    WHERE backend = 'progress' AND json_valid(backend_options)
        AND json_extract(backend_options, '$.charset') IN ('utf-8', 'iso-8859-1', 'iso-8859-15');
-- An account whose set is its server's keeps none of its own.
UPDATE accounts SET charset = ''
    WHERE charset <> '' AND charset = (SELECT l.charset FROM listeners l WHERE l.id = accounts.listener_id);
