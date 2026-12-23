package preferences

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
)

// VersionSettings applies to all of a viewer's devices. SeriesGroups is
// an additional opt-in for viewers who remember their exact choices.
type VersionSettings struct {
	Enabled      bool `json:"enabled"`
	SeriesGroups bool `json:"seriesGroups"`
}

// VersionChoices is one snapshot of both preferences. A nil map means
// the corresponding setting is off.
type VersionChoices struct {
	ByItem   map[accounts.ID]accounts.ID
	BySeries map[accounts.ID]accounts.ID
}

func (c VersionChoices) Settings() VersionSettings {
	return VersionSettings{Enabled: c.ByItem != nil, SeriesGroups: c.BySeries != nil}
}

// SeriesGroup identifies a release group within a series. Both IDs are
// zero for a movie or a file without a recognizable group.
type SeriesGroup struct {
	Series, Group accounts.ID
}

// VersionChoices counts each episode's latest choice once. Only a clear
// leader chosen on at least two episodes can influence another episode.
func (s *Store) VersionChoices(ctx context.Context, user accounts.ID) (VersionChoices, error) {
	rows, err := s.db.Query(ctx, `SELECT u.series_groups, c.item_id, c.version_id, c.series_id, c.group_id
		FROM version_choice_users u LEFT JOIN version_choices c USING (user_id)
		WHERE u.user_id = $1`, user)
	if err != nil {
		return VersionChoices{}, err
	}
	defer rows.Close()
	var choices VersionChoices
	counts := make(map[SeriesGroup]int)
	for rows.Next() {
		var enabled bool
		var item, version, series, group *accounts.ID
		if err := rows.Scan(&enabled, &item, &version, &series, &group); err != nil {
			return VersionChoices{}, err
		}
		if choices.ByItem == nil {
			choices.ByItem = make(map[accounts.ID]accounts.ID)
			if enabled {
				choices.BySeries = make(map[accounts.ID]accounts.ID)
			}
		}
		if item != nil {
			choices.ByItem[*item] = *version
		}
		if enabled && group != nil {
			counts[SeriesGroup{*series, *group}]++
		}
	}
	if err := rows.Err(); err != nil {
		return VersionChoices{}, err
	}
	best := make(map[accounts.ID]int)
	for key, count := range counts {
		if count < 2 {
			continue
		}
		switch {
		case count > best[key.Series]:
			best[key.Series] = count
			choices.BySeries[key.Series] = key.Group
		case count == best[key.Series]:
			delete(choices.BySeries, key.Series)
		}
	}
	return choices, nil
}

const forgetVersions = "DELETE FROM version_choice_users WHERE user_id = $1"

// SetVersionSettings preserves the series setting for older clients that
// omit it. Disabling it erases the votes atomically with the setting.
func (s *Store) SetVersionSettings(ctx context.Context, user accounts.ID, enabled bool, groups *bool) (VersionSettings, error) {
	if !enabled {
		_, err := s.db.Exec(ctx, forgetVersions, user)
		return VersionSettings{}, err
	}
	settings := VersionSettings{Enabled: true}
	err := s.db.QueryRow(ctx, `WITH setting AS (
			INSERT INTO version_choice_users (user_id, series_groups) VALUES ($1, COALESCE($2::boolean, false))
			ON CONFLICT (user_id) DO UPDATE SET series_groups = COALESCE($2, version_choice_users.series_groups)
			RETURNING series_groups
		), cleared AS (
			UPDATE version_choices SET series_id = NULL, group_id = NULL
			WHERE user_id = $1 AND $2 IS FALSE AND group_id IS NOT NULL
		) SELECT series_groups FROM setting`, user, groups).Scan(&settings.SeriesGroups)
	return settings, err
}

// PutVersionChoice cannot turn either setting on, even if a report
// arrives after the viewer disabled it. Replacing a choice also replaces
// its vote, including when the new file has no group.
func (s *Store) PutVersionChoice(ctx context.Context, user, item, version accounts.ID, vote SeriesGroup) error {
	var series, group *accounts.ID
	if vote.Series != (accounts.ID{}) && vote.Group != (accounts.ID{}) {
		series, group = &vote.Series, &vote.Group
	}
	_, err := s.db.Exec(ctx, `INSERT INTO version_choices (user_id, item_id, version_id, series_id, group_id)
		SELECT user_id, $2, $3, CASE WHEN series_groups THEN $4::uuid END, CASE WHEN series_groups THEN $5::uuid END
		FROM version_choice_users WHERE user_id = $1
		ON CONFLICT (user_id, item_id) DO UPDATE SET version_id = excluded.version_id,
			series_id = excluded.series_id, group_id = excluded.group_id
		WHERE (version_choices.version_id, version_choices.series_id, version_choices.group_id)
			IS DISTINCT FROM (excluded.version_id, excluded.series_id, excluded.group_id)`, user, item, version, series, group)
	return err
}
