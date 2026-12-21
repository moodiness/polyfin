import { lazy, Suspense, useState } from 'react'
import { ChartBarIcon, DownloadSimpleIcon, MusicNotesIcon } from '@phosphor-icons/react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import {
  fetchHistory,
  fetchMusicStatistics,
  fetchStatistics,
  fetchStatus,
  fetchUsers,
  historyExportUrl,
  queryKeys,
  statisticsPeriods,
  type HistoryEntry,
  type MethodGroup,
  type PlaybacksQuery,
  type RankedTitle,
  type Statistics,
  type StatisticsPeriod,
  type StatisticsScope,
} from '@/api'
import { DownloadButton } from '@/app/download'
import { settingsPath } from '@/app/navigation'
import {
  dateTime,
  errorMessage,
  formatBytes,
  formatClock,
  formatEpisode,
  formatSpan,
} from '@/format'
import { useI18n } from '@/i18n'
import { webPlayerInPlace, webPlayerLink, webPlayerPath } from '@/jellyfinApps'
import {
  Badge,
  Block,
  Button,
  ButtonLink,
  cx,
  EmptyState,
  FigureTile,
  InlineError,
  Notice,
  Row,
  RowList,
  Segmented,
  Select,
  Skeleton,
  SkeletonRows,
} from '@/ui'
import { BarList, HourGrid, MethodShare, seriesColor, TimeChart, timeColumns } from './charts'
import { ListenHistory, MusicFigures } from './MusicStatistics'

const Diagnostics = lazy(() => import('./Diagnostics'))

const historyPage = 20

type Shown = 'video' | 'music' | 'attempts'

/**
 * The statistics of a period, its playbacks or listens, and its CSV: everyone's, or one user's, for
 * an administrator (`server`), the signed-in user's (`own`).
 */
export default function StatisticsView({ scope }: { scope: StatisticsScope }) {
  const { t } = useI18n()
  const text = t.statistics
  const [selected, setShown] = useState<Shown>('video')
  const shown = selected === 'attempts' && scope !== 'server' ? 'video' : selected
  const attempts = shown === 'attempts'
  const [period, setPeriod] = useState<StatisticsPeriod>('30d')
  const [user, setUser] = useState('')
  const query: PlaybacksQuery = { period, ...(user ? { user } : {}) }
  const statistics = useQuery({
    queryKey: queryKeys.statistics(scope, query),
    queryFn: ({ signal }) => fetchStatistics(scope, query, signal),
    enabled: !attempts,
    placeholderData: (previous) => previous,
  })
  // The music's figures are read when Music shows, or when the period has no playback: the CSV
  // then needs to know whether it holds listens.
  const music = useQuery({
    queryKey: queryKeys.musicStatistics(scope, query),
    queryFn: ({ signal }) => fetchMusicStatistics(scope, query, signal),
    placeholderData: (previous) => previous,
    enabled: !attempts && (shown === 'music' || statistics.data?.plays === 0),
  })
  const users = useQuery({
    queryKey: queryKeys.users,
    queryFn: ({ signal }) => fetchUsers(signal),
    enabled: scope === 'server',
  })
  const current = shown === 'video' ? statistics : music
  // A period without playbacks nor listens says so once: no export of nothing.
  const nothing = statistics.data?.plays === 0 && music.data?.listens === 0
  const empty = shown === 'video' ? statistics.data?.plays === 0 : music.data?.listens === 0

  return (
    <>
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
        <Segmented
          label={text.shown}
          value={shown}
          onChange={setShown}
          options={[
            { value: 'video', label: text.shownNames.video },
            { value: 'music', label: text.shownNames.music },
            ...(scope === 'server'
              ? [{ value: 'attempts' as const, label: text.diagnostics.title }]
              : []),
          ]}
        />
        {!attempts && (
          <Segmented
            label={text.period}
            value={period}
            onChange={setPeriod}
            options={statisticsPeriods.map((value) => ({ value, label: text.periods[value] }))}
          />
        )}
        {scope === 'server' && (
          <Select
            aria-label={text.user}
            value={user}
            onValue={setUser}
            options={[
              { value: '', label: text.allUsers },
              ...(users.data ?? []).map((u) => ({ value: u.id, label: u.name })),
            ]}
            className="sm:w-56"
          />
        )}
        {attempts ? null : nothing ? (
          <Button icon={DownloadSimpleIcon} disabled className="sm:ml-auto">
            {text.exportCsv}
          </Button>
        ) : (
          <DownloadButton url={historyExportUrl(scope, query)} className="sm:ml-auto">
            {text.exportCsv}
          </DownloadButton>
        )}
      </div>
      {attempts ? (
        <Suspense fallback={<SkeletonRows rows={4} />}>
          <Diagnostics key={user} user={user} />
        </Suspense>
      ) : (
        <>
          {current.data && !current.data.historyEnabled && (
            <Notice
              tone="warn"
              action={
                scope === 'server' ? (
                  <ButtonLink size="sm" to={settingsPath('playback', 'playback-history')}>
                    {text.openSettings}
                  </ButtonLink>
                ) : undefined
              }
            >
              {text.historyOff[scope]}
            </Notice>
          )}
          {current.isPending ? (
            <div
              role="status"
              aria-label={t.common.loading}
              className="grid gap-2.5 sm:grid-cols-3"
            >
              {[0, 1, 2].map((index) => (
                <Skeleton key={index} className="h-[5.75rem] rounded-row" />
              ))}
            </div>
          ) : current.isError ? (
            <InlineError onRetry={() => void current.refetch()} retrying={current.isFetching}>
              {errorMessage(t, current.error)}
            </InlineError>
          ) : empty ? (
            <EmptyState
              icon={shown === 'video' ? ChartBarIcon : MusicNotesIcon}
              title={text.empty[shown]}
            >
              {text.emptyHint[shown]}
            </EmptyState>
          ) : shown === 'video' && statistics.data ? (
            <Figures scope={scope} statistics={statistics.data} />
          ) : (
            music.data && <MusicFigures scope={scope} statistics={music.data} />
          )}
          {shown === 'video' ? (
            <History scope={scope} query={query} hideEmpty={empty} />
          ) : (
            <ListenHistory scope={scope} query={query} hideEmpty={empty} />
          )}
        </>
      )}
    </>
  )
}

/** Every figure of a period with playbacks. */
function Figures({ scope, statistics }: { scope: StatisticsScope; statistics: Statistics }) {
  const { language, t } = useI18n()
  const text = t.statistics
  const number = new Intl.NumberFormat(language)
  const colors = new Map(statistics.users.map((u, index) => [u.id, index]))
  // Everyone's statistics tell who played each title, the guests of share links together.
  const ranked = (titles: RankedTitle[]) =>
    titles.map((title) => ({
      key: title.id,
      label: title.name,
      detail: `${formatSpan(title.played, language)} · ${text.plays(title.plays)}`,
      value: title.played,
      lines: title.byUser?.map((user) => ({
        key: user.shared ? 'shared' : user.id,
        label: user.shared ? text.sharedLink : user.name,
        detail: text.plays(user.plays),
      })),
    }))
  const lists = [
    { title: text.movies, items: ranked(statistics.movies) },
    { title: text.series, items: ranked(statistics.series) },
    { title: text.channels, items: ranked(statistics.channels) },
    {
      title: text.apps,
      items: statistics.apps.map((app) => ({
        key: `${app.shared}|${app.name}`,
        label: app.shared ? text.sharedLink : app.name || text.unknownApp,
        detail: `${formatSpan(app.played, language)} · ${text.plays(app.plays)}`,
        value: app.played,
      })),
    },
    {
      title: text.devices,
      items: statistics.devices.map((device) => ({
        key: `${device.shared}|${device.app}|${device.name}`,
        label: device.shared
          ? text.appOn(text.sharedLink, text.webBrowser)
          : text.appOn(device.app, device.name) || text.unknownDevice,
        detail: `${formatSpan(device.played, language)} · ${text.plays(device.plays)}`,
        value: device.played,
      })),
    },
  ]
  const received = statistics.received
  const tiles = 3 + (scope === 'server' ? 1 : 0) + (received !== null ? 1 : 0)
  return (
    <>
      <div>
        <div
          className={cx(
            'grid grid-cols-2 gap-2.5',
            tiles === 5 ? 'xl:grid-cols-5' : tiles === 4 ? 'xl:grid-cols-4' : 'xl:grid-cols-3',
          )}
        >
          <FigureTile label={text.figures.played} value={formatSpan(statistics.played, language)} />
          <FigureTile label={text.figures.plays} value={number.format(statistics.plays)} />
          {scope === 'server' && (
            <FigureTile label={text.figures.users} value={number.format(statistics.users.length)} />
          )}
          <FigureTile label={text.figures.sent} value={formatBytes(statistics.sent, language)} />
          {received !== null && (
            <FigureTile label={text.figures.received} value={formatBytes(received, language)} />
          )}
        </div>
        {received !== null && (
          <p className="mt-2.5 max-w-measure text-small text-ink-2">{text.receivedHelp}</p>
        )}
      </div>
      <Block title={statistics.unit === 'month' ? text.perMonth : text.perDay}>
        <TimeChart
          label={statistics.unit === 'month' ? text.perMonth : text.perDay}
          columns={timeColumns(statistics, colors, language)}
        />
        {scope === 'server' && statistics.users.length > 1 && (
          <ul className="mt-4 flex flex-wrap gap-x-6 gap-y-2 text-small text-ink-2">
            {statistics.users.map((u, index) => (
              <li key={u.id} className="flex items-center gap-2">
                <span
                  aria-hidden="true"
                  className="size-3 rounded-full"
                  style={{ backgroundColor: seriesColor(index) }}
                />
                {u.name}
              </li>
            ))}
          </ul>
        )}
      </Block>
      {scope === 'server' && (
        <Block title={text.perUser}>
          <BarList
            label={text.perUser}
            items={statistics.users.map((u) => ({
              key: u.id,
              label: u.name,
              detail: `${formatSpan(u.played, language)} · ${text.plays(u.plays)}`,
              value: u.played,
            }))}
          />
        </Block>
      )}
      <div className="grid gap-x-12 gap-y-block md:grid-cols-2">
        {lists.map((list) => (
          <Block key={list.title} title={list.title}>
            {list.items.length === 0 ? (
              <p className="text-small text-ink-2">{text.none}</p>
            ) : (
              <BarList label={list.title} items={list.items} />
            )}
          </Block>
        ))}
      </div>
      <Block title={text.methods}>
        <MethodShare methods={statistics.methods} />
      </Block>
      <Block title={text.hours}>
        <p className="mb-4 max-w-measure text-small text-ink-2">{text.hoursHelp}</p>
        <HourGrid label={text.hours} hours={statistics.hours} />
      </Block>
    </>
  )
}

/**
 * The playbacks of the period, the latest first, a page at a time. `hideEmpty`, when the empty
 * state above already says the period has none, leaves an empty list out.
 */
function History({
  scope,
  query,
  hideEmpty,
}: {
  scope: StatisticsScope
  query: PlaybacksQuery
  hideEmpty: boolean
}) {
  const { language, t } = useI18n()
  const text = t.statistics
  const history = useInfiniteQuery({
    queryKey: queryKeys.history(scope, { ...query, start: 0 }),
    queryFn: ({ pageParam, signal }) =>
      fetchHistory(scope, { ...query, limit: historyPage, start: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const loaded = pages.reduce((count, page) => count + page.items.length, 0)
      return loaded < last.total ? loaded : undefined
    },
  })
  const status = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
  })
  // The web player's links name the server; the API tells which titles the reader reaches.
  const serverId = status.data?.serverId ?? null
  const entries = history.data?.pages.flatMap((page) => page.items) ?? []
  if (hideEmpty && !history.isError && entries.length === 0) return null
  return (
    <Block title={text.history} count={history.data?.pages.at(-1)?.total}>
      {history.isPending ? (
        <SkeletonRows rows={3} />
      ) : history.isError ? (
        <InlineError onRetry={() => void history.refetch()} retrying={history.isFetching}>
          {errorMessage(t, history.error)}
        </InlineError>
      ) : entries.length === 0 ? (
        <p className="text-small text-ink-2">{text.historyEmpty}</p>
      ) : (
        <>
          <RowList compact aria-label={text.history}>
            {entries.map((entry) => {
              const [name, part] = entryTitle(entry)
              return (
                <Row
                  key={entry.id}
                  title={
                    entry.linked && serverId !== null ? (
                      <a
                        {...webPlayerLink(webPlayerInPlace())}
                        href={`${webPlayerPath}#/details?${new URLSearchParams({ id: entry.item.id, serverId })}`}
                        className="focus-lit rounded-control text-link underline decoration-link/40 underline-offset-4 hover:decoration-link"
                      >
                        {name}
                      </a>
                    ) : (
                      name
                    )
                  }
                  titleAside={
                    entry.shared ? (
                      <span title={text.sharedHelp}>
                        <Badge tone="accent">{text.shared}</Badge>
                      </span>
                    ) : undefined
                  }
                  meta={
                    <span className="figures">
                      {[
                        part,
                        dateTime(entry.startedAt, language),
                        scope === 'server' ? entry.user.name : null,
                        entry.shared
                          ? text.sharedLink
                          : text.appOn(entry.app, entry.device) || text.unknownDevice,
                        text.methodNames[entryMethod(entry)],
                      ]
                        .filter((said) => said !== null)
                        .join(' · ')}
                    </span>
                  }
                  trailing={
                    <>
                      <span className="figures text-ink" title={formatClock(entry.position)}>
                        <span className="sr-only">
                          {text.columns.played}
                          {t.common.colon}{' '}
                        </span>
                        {formatSpan(entry.played, language)}
                      </span>
                      {entry.sent > 0 && (
                        <span className="figures text-micro text-ink-2">
                          <span className="sr-only">
                            {text.columns.sent}
                            {t.common.colon}{' '}
                          </span>
                          {formatBytes(entry.sent, language)}
                        </span>
                      )}
                    </>
                  }
                />
              )
            })}
          </RowList>
          {history.hasNextPage && (
            <Button
              variant="ghost"
              className="mt-3"
              disabled={history.isFetchingNextPage}
              onClick={() => void history.fetchNextPage()}
            >
              {history.isFetchingNextPage ? text.loadingMore : text.showMore}
            </Button>
          )}
        </>
      )}
    </Block>
  )
}

/**
 * A playback's title as it was called, and what part of what it was: an episode under its series
 * name, a programme with its channel.
 */
function entryTitle(entry: HistoryEntry): [string, string | null] {
  const { item } = entry
  if (item.kind === 'episode' && item.seriesName !== null) {
    return [item.seriesName, `${formatEpisode(item.season ?? 0, item.episode ?? 0)} · ${item.name}`]
  }
  if (item.kind !== 'channel' && item.channelName) return [item.name, item.channelName]
  return [item.name, null]
}

/** How a playback is named: by its method, a conversion by what it converted when it was told. */
function entryMethod(entry: HistoryEntry): MethodGroup {
  if (entry.method !== 'conversion' || entry.converted === null) return entry.method
  if (entry.converted.video) return 'video_conversion'
  return entry.converted.audio ? 'audio_conversion' : 'conversion'
}
