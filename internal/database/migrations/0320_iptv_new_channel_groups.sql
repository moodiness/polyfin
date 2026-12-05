-- The patterns of the provider groups whose new channels, and new
-- categories, arrive turned on while new channels do: words compared
-- without case or accents, * standing for any text (see package iptv,
-- groupPattern). Empty, the default, turns on every new channel, as
-- before.
ALTER TABLE iptv_sources ADD COLUMN new_channel_groups text[] NOT NULL DEFAULT '{}' CHECK (cardinality(new_channel_groups) <= 100);
