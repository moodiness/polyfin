-- Existing choices keep their exact version. Only a new choice after
-- opting in can count toward a series. Each episode has at most one vote.
ALTER TABLE version_choice_users ADD COLUMN series_groups boolean NOT NULL DEFAULT false;

ALTER TABLE version_choices
    ADD COLUMN series_id uuid,
    ADD COLUMN group_id uuid,
    ADD CHECK ((series_id IS NULL) = (group_id IS NULL));
