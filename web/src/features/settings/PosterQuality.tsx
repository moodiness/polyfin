import { useId } from 'react'
import { posterQualityBadges, type PosterQualityBadge } from '@/api'
import { useI18n } from '@/i18n'
import { Checkbox, FieldError } from '@/ui'
import { PlainRow } from './parts'

/**
 * Settings › Content › Posters: the quality badges drawn over movies' posters, a checkbox each,
 * kept in the order the server lists them.
 */
export default function PosterQuality({
  chosen,
  onChange,
  error,
}: {
  chosen: readonly PosterQualityBadge[]
  onChange: (quality: PosterQualityBadge[]) => void
  error?: string
}) {
  const { t } = useI18n()
  const s = t.settings
  const id = useId()
  return (
    <PlainRow anchor="poster-quality">
      <fieldset aria-describedby={`${id}-help`}>
        <legend className="text-h3 text-ink max-md:text-group">{s.posterQuality}</legend>
        <p id={`${id}-help`} className="mt-1 max-w-measure text-small text-ink-2">
          {s.posterQualityHelp}
        </p>
        <div className="mt-3.5 grid gap-3 sm:grid-cols-2">
          {posterQualityBadges.map((badge) => (
            <Checkbox
              key={badge}
              label={s.posterQualityChoices[badge]}
              checked={chosen.includes(badge)}
              onChange={(checked) =>
                onChange(
                  posterQualityBadges.filter((other) =>
                    other === badge ? checked : chosen.includes(other),
                  ),
                )
              }
            />
          ))}
        </div>
        {error && (
          <div className="mt-2">
            <FieldError>{error}</FieldError>
          </div>
        )}
      </fieldset>
    </PlainRow>
  )
}
