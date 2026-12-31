-- EpisodeCounts looks up a page of series and seasons separately. Only
-- the series lookup had an index, so even one season read all the user's
-- history. Movies and songs need no entry here.
CREATE INDEX user_data_season ON user_data (user_id, season_id) WHERE season_id IS NOT NULL;
