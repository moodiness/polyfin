-- Linked channels: one channel of the server's IPTV sources served by the
-- channels of other sources too, tried in order when it is tuned and as
-- it plays (see package iptv, links.go). A link is the rows of its
-- link_id, by position; the first channel present is the one apps list.
-- A channel is in one link at most; a link of one channel keeps it out
-- of the automatic links. A line-up channel gone takes its row with it.
CREATE TABLE live_channel_links (
    addon_id uuid NOT NULL,
    channel_id text NOT NULL,
    link_id uuid NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 10),
    PRIMARY KEY (addon_id, channel_id),
    UNIQUE (link_id, position),
    FOREIGN KEY (addon_id, channel_id) REFERENCES iptv_lineup (addon_id, id) ON DELETE CASCADE
);

-- live_tv_links links the channels of the same guide identifier on their
-- own: never (off), those a channel group holds (group), or across the
-- server's sources (all).
ALTER TABLE settings ADD COLUMN live_tv_links text NOT NULL DEFAULT 'off' CHECK (live_tv_links IN ('off', 'group', 'all'));
