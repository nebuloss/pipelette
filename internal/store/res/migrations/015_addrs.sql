-- A server listens on several addresses at once (model.Listener.Addrs):
-- a JSON array of "host:port", the one address it had first.
ALTER TABLE listeners ADD COLUMN addrs TEXT NOT NULL DEFAULT '[]';
UPDATE listeners SET addrs = json_array(addr);
ALTER TABLE listeners DROP COLUMN addr;
