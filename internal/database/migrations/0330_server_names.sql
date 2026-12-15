-- The other host names the server answers to, besides IP addresses,
-- localhost, the local network's names and the hosts of the other settings,
-- in lower case; one that starts with "*." stands for every name under the
-- rest.
ALTER TABLE settings
    ADD COLUMN server_names text[] NOT NULL DEFAULT '{}' CHECK (cardinality(server_names) <= 64);
