-- A connection that came through a proxy server's tunnel names that
-- proxy (proxy_id, via 'proxy'); a proxy server's own connection names
-- the server its tunnel reached (reached_id). Listener ids, 0 for none:
-- no foreign key, so a removed server leaves its number.
ALTER TABLE connections ADD COLUMN proxy_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE connections ADD COLUMN reached_id INTEGER NOT NULL DEFAULT 0;
