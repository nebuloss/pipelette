-- An account's terminal type: the TERM its sessions get when the client
-- sends none, over the server's. Empty: the server's.
ALTER TABLE accounts ADD COLUMN term TEXT NOT NULL DEFAULT '';
