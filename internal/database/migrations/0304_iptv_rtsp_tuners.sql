-- Whether an M3U source's connection limit, max_connections, is the tuner
-- count of the box on the local network that serves all its channels over
-- RTSP, as the box told it: its streams then take tuners, as a tuner's do
-- (see package iptv, Service.Connections).
ALTER TABLE iptv_sources ADD COLUMN rtsp_tuners boolean NOT NULL DEFAULT false;
