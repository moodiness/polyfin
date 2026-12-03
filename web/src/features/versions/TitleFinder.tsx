import { ArrowLeftIcon, MagnifyingGlassIcon } from '@phosphor-icons/react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { fetchVersionEpisodes, queryKeys, searchVersionTitles, type AccountTitle } from '@/api'
import { TitlePoster } from '@/features/account/WatchingLists'
import { errorMessage, formatEpisode } from '@/format'
import { useI18n } from '@/i18n'
import { Button, Field, InlineError, Row, RowList, SkeletonRows, TextInput } from '@/ui'

/**
 * Searches the movies and series a user sees, the administrator signed in when `user` is empty; a
 * series lists its episodes, one of which is picked. Content › Versions and the test of Settings ›
 * Pre-rolls pick their title with it.
 */
export default function TitleFinder({
  user,
  onPick,
}: {
  user: string
  onPick: (title: AccountTitle) => void
}) {
  const { t } = useI18n()
  const text = t.versions
  const kinds = t.account.watching.kinds
  const [term, setTerm] = useState('')
  const [asked, setAsked] = useState<string | null>(null)
  const [series, setSeries] = useState<AccountTitle | null>(null)
  const search = useQuery({
    queryKey: queryKeys.versionTitles(user, asked ?? ''),
    queryFn: ({ signal }) => searchVersionTitles(user, asked ?? '', signal),
    enabled: asked !== null,
  })
  const episodes = useQuery({
    queryKey: queryKeys.versionEpisodes(user, series?.id ?? ''),
    queryFn: ({ signal }) => fetchVersionEpisodes(user, series?.id ?? '', signal),
    enabled: series !== null,
  })

  // No form of its own: Settings › Pre-rolls holds the finder inside the section's form.
  function submit() {
    const next = term.trim()
    if (next === '') return
    if (next === asked) void search.refetch()
    else setAsked(next)
  }

  if (series !== null) {
    return (
      <section
        aria-label={text.episodesOf(series.name)}
        className="flex max-w-[48rem] flex-col gap-2"
      >
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <h3 className="min-w-0 text-h3 break-words text-ink">{text.episodesOf(series.name)}</h3>
          <Button size="sm" variant="ghost" icon={ArrowLeftIcon} onClick={() => setSeries(null)}>
            {text.back}
          </Button>
        </div>
        {episodes.isPending ? (
          <SkeletonRows rows={3} />
        ) : episodes.isError ? (
          <InlineError onRetry={() => void episodes.refetch()} retrying={episodes.isFetching}>
            {errorMessage(t, episodes.error)}
          </InlineError>
        ) : episodes.data.length === 0 ? (
          <p className="text-small text-ink-3">{text.noEpisodes}</p>
        ) : (
          // Long seasons scroll inside.
          <div className="max-h-[30rem] overflow-y-auto">
            <RowList compact aria-label={text.episodesOf(series.name)}>
              {episodes.data.map((episode) => (
                <Row
                  key={episode.id}
                  onClick={() => onPick(episode)}
                  leading={
                    <span className="figures w-[4.5rem] shrink-0 text-micro whitespace-nowrap text-ink-3">
                      {formatEpisode(episode.season, episode.episode)}
                    </span>
                  }
                  title={episode.name}
                />
              ))}
            </RowList>
          </div>
        )}
      </section>
    )
  }

  return (
    <div className="flex max-w-[48rem] flex-col gap-3.5">
      <Field label={text.search} help={text.searchHelp}>
        <TextInput
          value={term}
          onValue={setTerm}
          icon={MagnifyingGlassIcon}
          placeholder={text.searchPlaceholder}
          autoComplete="off"
          spellCheck={false}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return
            event.preventDefault()
            submit()
          }}
          end={
            <Button
              size="sm"
              className="mr-2.5"
              onClick={submit}
              loading={search.isFetching}
              disabled={term.trim() === ''}
            >
              {text.searchButton}
            </Button>
          }
        />
      </Field>
      <div aria-live="polite" className="empty:hidden">
        {asked === null ? null : search.isPending ? (
          <SkeletonRows rows={2} label={text.searching} />
        ) : search.isError ? (
          <InlineError onRetry={() => void search.refetch()} retrying={search.isRefetching}>
            {errorMessage(t, search.error)}
          </InlineError>
        ) : search.data.length === 0 ? (
          <p className="text-small text-ink-3">{text.noTitles}</p>
        ) : (
          <RowList aria-label={text.titlesFound(asked)}>
            {search.data.map((found) => (
              <Row
                key={found.id}
                onClick={() => (found.kind === 'series' ? setSeries(found) : onPick(found))}
                leading={
                  // The poster at 32 px, which the row's 60 px hold.
                  <span className="flex shrink-0 [&>*]:w-8">
                    <TitlePoster title={found} />
                  </span>
                }
                title={found.name}
                meta={[kinds[found.kind] ?? found.kind, found.year > 0 ? found.year : '']
                  .filter(Boolean)
                  .join(' · ')}
              />
            ))}
          </RowList>
        )}
      </div>
    </div>
  )
}
