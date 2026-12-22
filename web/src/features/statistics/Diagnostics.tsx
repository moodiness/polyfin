import { useState } from 'react'
import { ArrowClockwiseIcon, PulseIcon } from '@phosphor-icons/react'
import { useQuery } from '@tanstack/react-query'
import {
  fetchPlaybackAttempts,
  queryClient,
  queryKeys,
  type PlaybackAttempt,
  type Status,
  type StatisticsScope,
} from '@/api'
import { ProblemReport } from '@/app/ProblemReport'
import { settingsPath } from '@/app/navigation'
import { dateTime, errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import {
  Badge,
  Block,
  Button,
  ButtonLink,
  EmptyState,
  FigureTile,
  InlineError,
  Notice,
  OpenRow,
  Panel,
  Segmented,
  Select,
  SkeletonRows,
  StatusPill,
} from '@/ui'
import { attemptState, playbackReport, timings } from './attempts'

const page = 20

export default function Diagnostics({ scope, user }: { scope: StatisticsScope; user: string }) {
  const { t } = useI18n()
  const text = t.statistics.diagnostics
  const [app, setApp] = useState('')
  const query = useQuery({
    queryKey: queryKeys.playbackAttempts(scope, user),
    queryFn: ({ signal }) => fetchPlaybackAttempts(scope, user, signal),
    gcTime: 0,
  })
  if (query.isPending) return <SkeletonRows rows={4} />
  if (query.isError)
    return (
      <InlineError onRetry={() => void query.refetch()} retrying={query.isFetching}>
        {errorMessage(t, query.error)}
      </InlineError>
    )
  const { historyEnabled, items, limit } = query.data
  if (!historyEnabled)
    return (
      <Notice
        tone="warn"
        action={
          scope === 'server' && (
            <ButtonLink size="sm" to={settingsPath('playback', 'playback-history')}>
              {t.statistics.openSettings}
            </ButtonLink>
          )
        }
      >
        {t.statistics.historyOff[scope]}
      </Notice>
    )
  const apps = [...new Set(items.map((a) => a.app).filter(Boolean))].sort()
  const selected = apps.includes(app) ? app : ''
  const rows = selected ? items.filter((a) => a.app === selected) : items
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <p className="min-w-0 flex-auto basis-52 text-small text-ink-2">{text.help(limit)}</p>
        {apps.length > 0 && (
          <Select
            className="sm:w-52"
            aria-label={t.statistics.apps}
            value={selected}
            onValue={setApp}
            options={[
              { value: '', label: text.allApps },
              ...apps.map((v) => ({ value: v, label: v })),
            ]}
          />
        )}
        <Button
          icon={ArrowClockwiseIcon}
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {text.refresh}
        </Button>
      </div>
      {rows.length ? (
        <AttemptList key={selected} rows={rows} />
      ) : (
        <EmptyState icon={PulseIcon} title={text.empty}>
          {text.emptyHint}
        </EmptyState>
      )}
    </>
  )
}

function AttemptList({ rows }: { rows: PlaybackAttempt[] }) {
  const { language, t } = useI18n()
  const text = t.statistics.diagnostics
  const [filter, setFilter] = useState<'all' | 'failed'>('all')
  const [count, setCount] = useState(page)
  const failed = rows.filter((a) => attemptState(a) === 'failed')
  const visible = filter === 'all' ? rows : failed
  const number = new Intl.NumberFormat(language)
  const stages = [
    [text.preparation, timings(rows.filter((a) => a.delivery).map((a) => a.preparationMs))],
    [text.firstByte, timings(rows.map((a) => a.firstByteMs))],
    [text.report, timings(rows.map((a) => a.reportedMs))],
  ] as const
  return (
    <>
      <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
        <FigureTile label={text.requests} value={number.format(rows.length)} />
        <FigureTile
          label={text.errors}
          value={number.format(failed.length)}
          tone={failed.length ? 'danger' : undefined}
        />
        <FigureTile label={text.confirmed} value={number.format(stages[2][1].count)} />
        <FigureTile
          label={text.switches}
          value={number.format(rows.filter((a) => a.switched).length)}
        />
      </div>
      <Block title={text.timings}>
        <div className="space-y-2 sm:hidden">
          {stages.map(([label, series]) => (
            <section key={label} className="rounded-row bg-s1 p-3">
              <h4 className="font-semibold text-ink wrap-anywhere">{label}</h4>
              <dl className="mt-2 grid grid-cols-2 gap-3 text-small figures">
                {[text.samples, text.median, 'P95', 'P99'].map((key, i) => {
                  const value = [series.count, series.median, series.p95, series.p99][i]
                  return (
                    <div key={key} className="min-w-0 wrap-anywhere">
                      <dt className="text-ink-2">{key}</dt>
                      <dd className="font-semibold text-ink">
                        {value == null ? '—' : number.format(value) + (i ? ' ms' : '')}
                      </dd>
                    </div>
                  )
                })}
              </dl>
            </section>
          ))}
        </div>
        <div className="hidden overflow-x-auto rounded-row bg-s1 sm:block">
          <table className="w-full text-right text-small figures">
            <thead className="text-ink-2">
              <tr>
                <th scope="col" className="px-4 py-3 text-left">
                  {text.stage}
                </th>
                {[text.samples, text.median, 'P95', 'P99'].map((label) => (
                  <th key={label} scope="col" className="px-3 py-3">
                    {label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {stages.map(([label, series]) => (
                <tr key={label} className="border-t border-ink/10">
                  <th scope="row" className="px-4 py-3 text-left font-medium">
                    {label}
                  </th>
                  <td className="px-3">{series.count}</td>
                  {[series.median, series.p95, series.p99].map((v, i) => (
                    <td key={i} className="whitespace-nowrap px-3">
                      {v === null ? '—' : number.format(v) + ' ms'}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="mt-2 text-small text-ink-2">{text.explanation}</p>
      </Block>
      <Block
        title={text.recent}
        count={visible.length}
        aside={
          <Segmented
            size="sm"
            label={t.statistics.shown}
            value={filter}
            onChange={(v) => {
              setFilter(v)
              setCount(page)
            }}
            options={[
              { value: 'all', label: text.all },
              { value: 'failed', label: text.errors },
            ]}
          />
        }
      >
        {visible.length ? (
          <Panel flush>
            {visible.slice(0, count).map((a) => (
              <AttemptRow key={a.started + '-' + a.id} a={a} />
            ))}
          </Panel>
        ) : (
          <p className="text-small text-ink-2">{text.noFailures}</p>
        )}
        {visible.length > count && (
          <Button className="mt-3" onClick={() => setCount(count + page)}>
            {t.statistics.showMore}
          </Button>
        )}
      </Block>
    </>
  )
}

function AttemptRow({ a }: { a: PlaybackAttempt }) {
  const { t, language } = useI18n()
  const text = t.statistics.diagnostics
  const state = attemptState(a)
  const version = queryClient.getQueryData<Status>(queryKeys.status)?.version
  const number = new Intl.NumberFormat(language)
  const values = [
    [text.lookup, a.lookupMs],
    [text.sources, a.sourcesMs],
    [text.selection, a.selectionMs],
    [text.analysis, a.analysisMs],
    [text.preparation, a.preparationMs],
    [text.mediaWait, a.mediaWaitMs],
    [text.firstByte, a.firstByteMs],
    [text.report, a.reportedMs],
    [text.stop, a.stoppedMs],
  ] as const
  const suggestion =
    a.failure && Object.hasOwn(text.helpFor, a.failure)
      ? text.helpFor[a.failure as keyof typeof text.helpFor]
      : ''
  return (
    <OpenRow
      label={a.name || text.unknown}
      help={[dateTime(a.started, language), a.user, a.app, a.device].filter(Boolean).join(' · ')}
      value={
        <StatusPill tone={state === 'failed' ? 'danger' : a.reportedMs !== null ? 'ok' : 'muted'}>
          {text.states[state]}
        </StatusPill>
      }
    >
      <div className="space-y-3 pb-3">
        {suggestion && <p className="text-small text-ink-2">{suggestion}</p>}
        <div className="flex flex-wrap items-center gap-2 text-small">
          <span>
            {text.tries} · {a.tries}
          </span>
          {a.source && (
            <Badge wrap>
              {t.dashboard.live.source} · {a.source}
            </Badge>
          )}
          {a.delivery && <Badge wrap>{t.versions.deliveries[a.delivery]}</Badge>}
          {a.switched && (
            <Badge wrap tone="warn">
              {text.switched}
            </Badge>
          )}
          {a.reasons.map((reason) => (
            <Badge wrap key={reason}>
              {t.dashboard.reasons[reason] ?? reason}
            </Badge>
          ))}
        </div>
        <dl className="grid gap-1.5 text-small">
          {values.map(([label, value]) =>
            value === null ? null : (
              <div key={label} className="flex flex-wrap justify-between gap-x-3 gap-y-0.5">
                <dt className="text-ink-2">{label}</dt>
                <dd className="whitespace-nowrap figures">{number.format(value)} ms</dd>
              </div>
            ),
          )}
        </dl>
        <ProblemReport words={t.appError} content={playbackReport(version, a)} />
        {a.titleId && (
          <ButtonLink
            size="sm"
            to={`/versions/${a.titleId}?${new URLSearchParams({ user: a.userId })}`}
          >
            {t.versions.title}
          </ButtonLink>
        )}
      </div>
    </OpenRow>
  )
}
