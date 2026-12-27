import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import {
  fetchAccountCatalog,
  fetchStatus,
  queryKeys,
  type CatalogPage,
  type CatalogTitle,
} from '@/api'
import { formatEpisode } from '@/format'
import { useI18n } from '@/i18n'
import { webPlayerInPlace, webPlayerLink, webPlayerPath } from '@/jellyfinApps'
import {
  Button,
  Checkbox,
  Field,
  InlineError,
  Select,
  SkeletonRows,
  StatusPill,
  TextInput,
} from '@/ui'
import { TitlePoster } from './WatchingLists'
import {
  catalogGroups,
  catalogNotice,
  catalogParams,
  catalogRetryDelay,
  readCatalog,
  type CatalogSelection,
} from './catalogPage'

function useCatalog(userId: string, selection?: CatalogSelection | null) {
  const params = catalogParams(selection ?? null)
  const [preview, setPreview] = useState<{
    page: CatalogPage
    userId: string
    params: string
    signal: AbortSignal
  }>()
  const query = useQuery({
    queryKey: [...queryKeys.accountCatalog, userId, params],
    enabled: selection !== null,
    queryFn: async ({ signal }) => {
      try {
        return await readCatalog(await fetchAccountCatalog(params, signal), (page) => {
          if (!signal.aborted) setPreview({ page, userId, params, signal })
        })
      } finally {
        setPreview((old) => (old?.signal === signal ? undefined : old))
      }
    },
    staleTime: (query) => (query.state.data?.sourcesIncomplete ? 0 : 60_000),
    refetchInterval: ({ state }) =>
      selection && state.status === 'success'
        ? catalogRetryDelay(state.data, state.dataUpdateCount)
        : false,
    gcTime: 120_000,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const partial =
    query.isFetching &&
    preview?.userId === userId &&
    preview.params === params &&
    !preview.signal.aborted
  return { ...query, data: partial ? preview.page : query.data }
}

export default function Catalog({ userId }: { userId: string }) {
  const { t } = useI18n()
  const { catalog: text, requests } = t.account
  const picker = useCatalog(userId)
  const [library, setLibrary] = useState('')
  const [term, setTerm] = useState('')
  const [browse, setBrowse] = useState<CatalogSelection | null>(null)
  const [series, setSeries] = useState<CatalogSelection | null>(null)
  const [only, setOnly] = useState(false)
  const selected = series ?? browse
  const heading = useRef<HTMLHeadingElement>(null)
  // The page and episode controls can be far below the new results.
  useEffect(() => {
    if (selected) heading.current?.focus()
  }, [selected])
  // Keep the parent page subscribed while an episode list is open.
  // An early Back then reuses even a still-arriving page.
  const titles = useCatalog(userId, browse)
  const episodes = useCatalog(userId, series)
  const results = series ? episodes : titles
  const libraries = picker.data?.libraries ?? []
  const value = library || term.trim()
  const page = results.data
  const groups = catalogGroups(page?.items ?? [], only)
  const notice = page && !results.isFetching ? catalogNotice(page, groups.length) : undefined
  const status = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
    enabled: !!selected,
  })
  const serverId = status.data?.serverId ?? null
  function move(page: number) {
    if (series) setSeries({ ...series, page })
    else if (browse) setBrowse({ ...browse, page })
  }

  return (
    <div className="space-y-4">
      {!series && (
        <form
          className="flex flex-wrap items-end gap-3 max-sm:flex-col max-sm:items-stretch"
          onSubmit={(event) => {
            event.preventDefault()
            if (!value) return
            const next: CatalogSelection = {
              source: library ? 'library' : 'search',
              value,
              label: libraries.find((l) => l.id === library)?.name ?? term.trim(),
              page: 0,
            }
            if (catalogParams(next) === catalogParams(browse))
              void results.refetch({ cancelRefetch: false })
            else setBrowse(next)
          }}
        >
          {libraries.length > 0 && (
            <div className="min-w-0 flex-auto sm:max-w-xs">
              <Field label={text.source}>
                <Select<string>
                  value={library}
                  onValue={setLibrary}
                  options={[
                    { value: '', label: requests.search },
                    ...libraries.map((l) => ({ value: l.id, label: l.name })),
                  ]}
                />
              </Field>
            </div>
          )}
          {!library && (
            <div className="min-w-0 sm:flex-1 sm:basis-48">
              <Field label={requests.name}>
                <TextInput value={term} maxLength={200} onValue={setTerm} />
              </Field>
            </div>
          )}
          <Button variant="primary" type="submit" disabled={!value}>
            {library ? text.browse : requests.search}
          </Button>
        </form>
      )}
      {picker.isError && <InlineError error={picker.error} onRetry={() => void picker.refetch()} />}
      {selected && (
        <>
          <div className="flex flex-wrap items-center gap-3">
            {series && <Button onClick={() => setSeries(null)}>{text.back}</Button>}
            <h3
              ref={heading}
              tabIndex={-1}
              className="min-w-0 flex-1 basis-36 scroll-mt-24 rounded-control font-semibold text-ink wrap-anywhere"
            >
              {selected.label}
            </h3>
            {series && page?.seasons?.length ? (
              <Select<number>
                aria-label={requests.season}
                value={page.season}
                options={page.seasons.map((value) => ({
                  value,
                  label: value === 0 ? text.specials : requests.season + ' ' + value,
                }))}
                onValue={(season) => setSeries({ ...series, season, page: 0 })}
              />
            ) : null}
            <Button
              onClick={() => void results.refetch({ cancelRefetch: false })}
              loading={results.isFetching}
            >
              {requests.refresh}
            </Button>
          </div>
          <Checkbox checked={only} onChange={setOnly} label={text.only} />
          {page?.limited && !results.isFetching && !results.isError && (
            <p role="status" className="text-small text-ink-2">
              {text.limited}
            </p>
          )}
          {results.isPending && !page ? (
            <SkeletonRows rows={3} label={t.common.loading} />
          ) : results.isError ? (
            <InlineError
              error={results.error}
              onRetry={() => void results.refetch({ cancelRefetch: false })}
            />
          ) : (
            <>
              {notice && (
                <p role="status" className="text-small text-ink-2">
                  {text[notice]}
                </p>
              )}
              {groups.length === 0 && results.isFetching && (
                <p role="status" className="text-small text-ink-2">
                  {t.common.loading}
                </p>
              )}
              {groups.length > 0 && (
                <ul className={series ? 'grid gap-3 sm:grid-cols-2 xl:grid-cols-3' : 'space-y-2'}>
                  {groups.map((group) => (
                    <li key={group[0].id} className="min-w-0 space-y-3 rounded-row bg-s1 p-3">
                      {group.map((item, index) => (
                        <div key={item.id}>
                          {index > 0 && (
                            <p className="mb-1 text-small font-semibold text-ink-2">
                              {text.alternative}
                            </p>
                          )}
                          <CatalogEntry
                            item={item}
                            serverId={serverId}
                            openSeries={() =>
                              setSeries({
                                source: 'series',
                                value: item.id,
                                label: item.name,
                                page: 0,
                              })
                            }
                          />
                        </div>
                      ))}
                    </li>
                  ))}
                </ul>
              )}
              {(selected.page > 0 || page?.more) && (
                <div className="flex flex-wrap items-center gap-3 max-sm:grid max-sm:grid-cols-2 max-sm:gap-2">
                  <Button disabled={!selected.page} onClick={() => move(selected.page - 1)}>
                    {requests.previous}
                  </Button>
                  <span
                    className="text-small text-ink-2 max-sm:order-first max-sm:col-span-2"
                    role="status"
                  >
                    {text.page} {selected.page + 1}
                  </span>
                  <Button disabled={!page?.more} onClick={() => move(selected.page + 1)}>
                    {requests.next}
                  </Button>
                </div>
              )}
              {groups.length > 0 && (
                <p className="max-w-measure text-small text-ink-2">{text.evidence}</p>
              )}
            </>
          )}
        </>
      )}
    </div>
  )
}

const tones = {
  available: 'ok',
  unknown: 'warn',
  missing: 'muted',
  upcoming: 'muted',
  checking: 'muted',
} as const

function CatalogEntry({
  item,
  serverId,
  openSeries,
}: {
  item: CatalogTitle
  serverId: string | null
  openSeries: () => void
}) {
  const { t, language } = useI18n()
  const { catalog: text, requests } = t.account
  const entry = item.kind === 'episode'
  const name = item.name + (item.year && !entry ? ' (' + item.year + ')' : '')
  const count = item.versions?.reduce((sum, v) => sum + v.count, 0) ?? 0
  return (
    <div className="flex items-start gap-3">
      {!entry && <TitlePoster title={{ kind: item.kind, posterId: item.id }} />}
      <div className="min-w-0 flex-1 space-y-1 wrap-anywhere">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          {serverId ? (
            <a
              {...webPlayerLink(webPlayerInPlace())}
              href={webPlayerPath + '#/details?' + new URLSearchParams({ id: item.id, serverId })}
              className="focus-lit rounded-control font-semibold text-link underline decoration-link/40 underline-offset-4 wrap-anywhere hover:decoration-link"
            >
              {name}
            </a>
          ) : (
            <span className="font-semibold text-ink wrap-anywhere">{name}</span>
          )}
          <StatusPill tone={tones[item.state]}>
            {item.state === 'checking' ? t.common.loading : text[item.state]}
          </StatusPill>
        </div>
        <p className="text-small text-ink-2">
          {item.kind === 'episode'
            ? formatEpisode(item.season, item.episode ?? 0)
            : requests[item.kind]}
          {item.kind === 'series' &&
            item.episode !== undefined &&
            ' · ' + formatEpisode(item.season, item.episode)}
        </p>
        {item.incomplete && <p className="text-small text-ink-2">{text.incomplete}</p>}
        {item.numbering && <p className="text-small text-ink">{text.numbering}</p>}
        {count > 0 && (
          <details className="text-small">
            <summary className="focus-lit w-fit max-w-full cursor-pointer rounded-control font-medium text-link max-sm:py-2">
              {text.versions} ({count})
            </summary>
            <ul className="mt-1 space-y-1 text-ink-2">
              {item.versions?.map((v) => (
                <li key={[v.height, v.hdr, v.local, v.evidence].join('-')}>
                  {v.count > 1 && v.count + ' × '}
                  {[
                    v.local ? text.local : text.remote,
                    v.height ? v.height + 'p' : null,
                    v.hdr ? 'HDR' : null,
                    text[v.evidence],
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </li>
              ))}
            </ul>
          </details>
        )}
        {item.checkedAt && (
          <p className="text-small text-ink-2">
            {text.checked}{' '}
            <time dateTime={item.checkedAt}>
              {new Date(item.checkedAt).toLocaleString(language, {
                dateStyle: 'medium',
                timeStyle: 'short',
              })}
            </time>
          </p>
        )}
        {item.kind === 'series' && (
          <Button className="mt-2" onClick={openSeries}>
            {text.episodes}
          </Button>
        )}
      </div>
    </div>
  )
}
