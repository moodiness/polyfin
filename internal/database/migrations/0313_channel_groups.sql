-- Channel groups: categories administrators make across the server's IPTV
-- sources, which apps list before the sources' own categories. A group
-- holds the channels its rules match (see package iptv,
-- channelgroups.go): rules is a JSON array of rules, each matching a
-- field of a channel (name, group, guide, number or source) by contains,
-- startsWith, equals or regex, ignoring case or not, and excluding the
-- channels it matches when exclude is set; match_all requires every rule
-- that is not an exclusion to match, rather than one. Groups are listed
-- by position; channel_order orders a group's channels, and first_number,
-- when set, numbers them from it. Which channels a group holds is worked
-- out from the line-ups and the rules, never stored.
CREATE TABLE live_channel_groups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    position integer NOT NULL CHECK (position > 0),
    first_number integer CHECK (first_number BETWEEN 1 AND 99999),
    channel_order text NOT NULL DEFAULT 'lineup' CHECK (channel_order IN ('lineup', 'name', 'number')),
    match_all boolean NOT NULL DEFAULT false,
    rules jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(rules) = 'array' AND jsonb_array_length(rules) <= 30)
);
CREATE UNIQUE INDEX live_channel_groups_name ON live_channel_groups (lower(name));

-- show_in_apps off leaves a line-up channel out of apps, playlists,
-- guides and searches, while it still plays for the recordings set on it.
ALTER TABLE iptv_lineup ADD COLUMN show_in_apps boolean NOT NULL DEFAULT true;

-- live_tv_ungrouped off leaves the channels of the server's sources that
-- no channel group holds out of apps, as show_in_apps does.
ALTER TABLE settings ADD COLUMN live_tv_ungrouped boolean NOT NULL DEFAULT true;
