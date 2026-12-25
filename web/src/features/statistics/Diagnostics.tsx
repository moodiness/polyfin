import { useId, useMemo, useState } from 'react'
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
import { useI18n, type Messages } from '@/i18n'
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
import {
  commonFailure,
  playbackChanges,
  preparationCheck,
  type PlaybackChange,
} from './playbackChanges'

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
        <AttemptList key={JSON.stringify([scope, user, selected])} rows={rows} />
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
  const changes = useMemo(() => playbackChanges(rows), [rows])
  const failed = rows.filter((a) => attemptState(a) === 'failed')
  const visible = filter === 'all' ? rows : failed
  const number = new Intl.NumberFormat(language)
  const reports = timings(rows.map((a) => a.reportedMs))
  const prepared = rows.filter((a) => a.delivery)
  const stages = [
    [text.preparation, timings(prepared.map((a) => a.preparationMs))],
    [text.lookup, timings(prepared.map((a) => a.lookupMs))],
    [text.sources, timings(prepared.map((a) => a.sourcesMs))],
    [text.selection, timings(prepared.map((a) => a.selectionMs))],
    [text.analysis, timings(prepared.map((a) => a.analysisMs))],
    [text.mediaWait, timings(rows.map((a) => a.mediaWaitMs))],
    [text.firstByte, timings(rows.map((a) => a.firstByteMs))],
    [text.report, reports],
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
        <FigureTile label={text.confirmed} value={number.format(reports.count)} />
        <FigureTile
          label={text.switches}
          value={number.format(rows.filter((a) => a.switched).length)}
        />
      </div>
      {changes.length > 0 && (
        <Block title={text.changes.title}>
          <div className="space-y-3">
            {changes.map((change) => (
              <ChangeNotice
                key={change.metric + change.recent[0].started + '-' + change.recent[0].id}
                change={change}
              />
            ))}
          </div>
        </Block>
      )}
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

function failureHelp(text: Messages['statistics']['diagnostics'], code?: string) {
  return code && Object.hasOwn(text.helpFor, code)
    ? text.helpFor[code as keyof typeof text.helpFor]
    : ''
}

function ChangeNotice({ change }: { change: PlaybackChange }) {
  const { t, language } = useI18n()
  const text = t.statistics.diagnostics
  const words = text.changes
  const [open, setOpen] = useState(false)
  const id = useId()
  const { metric, recent, previous, now, before } = change
  const first = recent[0]
  const number = new Intl.NumberFormat(language)
  const label = {
    failures: text.errors,
    preparationMs: text.preparation,
    mediaWaitMs: text.mediaWait,
  }[metric]
  const delivery = metric === 'failures' ? '' : t.versions.deliveries[first.delivery]
  const suggestion =
    metric === 'failures'
      ? failureHelp(text, commonFailure(recent)) || words.mixed
      : metric === 'mediaWaitMs'
        ? words.mediaWaitMs
        : words[preparationCheck(change)]
  return (
    <div>
      <Notice
        tone="warn"
        action={
          <Button
            size="sm"
            aria-expanded={open}
            aria-describedby={id + '-title'}
            aria-controls={open ? id : undefined}
            onClick={() => setOpen(!open)}
          >
            {open ? words.hide : words.compare}
          </Button>
        }
      >
        <h3 id={id + '-title'} className="font-semibold wrap-anywhere">
          {[label, first.user, first.app, delivery].filter(Boolean).join(' · ')}
        </h3>
        <p className="figures">
          {metric === 'failures'
            ? words.failures(now, before, recent.length)
            : words.timing(number.format(now), number.format(before), recent.length)}
        </p>
        <p className="mt-1 text-small text-ink-2">{suggestion}</p>
      </Notice>
      {open && (
        <div id={id} className="mt-3 space-y-3">
          {(
            [
              [words.latest, recent],
              [words.previous, previous],
            ] as const
          ).map(([title, sample]) => (
            <section key={title}>
              <h4 className="mb-1.5 text-small font-semibold text-ink-2">{title}</h4>
              <Panel flush>
                {sample.map((a) => (
                  <AttemptRow key={a.started + '-' + a.id} a={a} metric={metric} />
                ))}
              </Panel>
            </section>
          ))}
        </div>
      )}
    </div>
  )
}

function AttemptRow({ a, metric }: { a: PlaybackAttempt; metric?: PlaybackChange['metric'] }) {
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
  const suggestion = failureHelp(text, a.failure)
  const ms = metric && metric !== 'failures' ? a[metric] : null
  return (
    <OpenRow
      label={a.name || text.unknown}
      help={[
        ms !== null && number.format(ms) + ' ms',
        dateTime(a.started, language),
        a.user,
        a.app,
        a.device,
      ]
        .filter(Boolean)
        .join(' · ')}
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
