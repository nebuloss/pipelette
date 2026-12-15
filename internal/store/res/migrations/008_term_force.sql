-- A server may force its terminal type on every session, whatever the
-- client asks for (term_force); by default the client's is used, the
-- server's only when it sends none.
ALTER TABLE listeners ADD COLUMN term_force INTEGER NOT NULL DEFAULT 0;
