-- Keep a manual choice when a TV addon retires a channel ID. Only
-- mappings for the current lineup contribute to the guide and its totals.
ALTER TABLE live_guide_maps ADD COLUMN listed boolean NOT NULL DEFAULT true;
