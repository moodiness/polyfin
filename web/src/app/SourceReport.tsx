import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  fetchGuideCoverage,
  queryClient,
  queryKeys,
  type CatalogTarget,
  type GuideCoverage,
  type Scope,
  type Status,
} from '@/api'
import { useI18n } from '@/i18n'
import { Field, InlineError, Select, TextInput } from '@/ui'
import { ProblemReport, ReportPreview } from './ProblemReport'
import { sourceReport, tvApps, tvCount, type ReportData, type TVObservation } from './sourceReports'

type Catalog = { scope: Scope; target: CatalogTarget }
type Subject = Exclude<ReportData, { area: 'guide' }> | ({ area: 'guide' } & Catalog)

/** Opening a report is the only action that asks for guide coverage. */
export function SourceReport(subject: Subject) {
  const { t } = useI18n()
  return (
    <ProblemReport
      words={t.appError}
      content={
        subject.area === 'guide' ? (
          <GuideReport scope={subject.scope} target={subject.target} />
        ) : (
          <Snapshot input={subject} />
        )
      }
    />
  )
}

function GuideReport({ scope, target }: Catalog) {
  const { t } = useI18n()
  const coverage = useQuery({
    queryKey: ['guide-coverage', scope, target.addonId, target.catalogType, target.catalogId],
    queryFn: ({ signal }) => fetchGuideCoverage(scope, target, signal),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    networkMode: 'always',
  })
  if (coverage.isFetching || coverage.isPending) return <p role="status">{t.common.loading}</p>
  if (coverage.isError) {
    return (
      <InlineError onRetry={() => void coverage.refetch()}>
        {t.sourceReports.unavailable}
      </InlineError>
    )
  }
  return <Snapshot input={{ area: 'guide', data: coverage.data }} />
}

/** Polls can finish while the user is reading. Copy exactly what they reviewed. */
function Snapshot({ input }: { input: ReportData }) {
  const { t } = useI18n()
  const [report] = useState(() =>
    sourceReport(queryClient.getQueryData<Status>(queryKeys.status)?.version, input),
  )
  const [tv, setTV] = useState<TVObservation>()
  const content = useMemo(() => report.text(tv), [report, tv])
  const words = t.sourceReports
  return (
    <>
      {input.area === 'guide' ? (
        <GuideCounts data={input.data} />
      ) : (
        <p className="mb-2 max-w-measure text-control text-ink">{words[input.area]}</p>
      )}
      <p className="mb-2 max-w-measure text-small text-ink-2">{words.snapshot}</p>
      {input.area === 'versions' && <TVResults report={report} tv={tv} onChange={setTV} />}
      <ReportPreview key={content} words={t.appError} content={content} />
    </>
  )
}

function TVResults({
  report,
  tv,
  onChange,
}: {
  report: ReturnType<typeof sourceReport>
  tv?: TVObservation
  onChange: (value?: TVObservation) => void
}) {
  const { t } = useI18n()
  const text = t.versions
  const words = text.tvReport
  const last = report.menus.find((menu) => menu.app === tv?.app)
  const unknown = { value: '', label: words.unknown }
  return (
    <div className="my-4 grid max-w-measure grid-cols-1 gap-3 sm:grid-cols-2">
      <Field label={words.app} className="sm:col-span-2">
        <Select
          wrap
          value={tv?.app ?? ''}
          options={[
            { value: '', label: words.omit },
            ...tvApps.map((app) => ({ value: app, label: app })),
          ]}
          onValue={(app) => onChange(app ? { app } : undefined)}
        />
      </Field>
      {tv && (
        <>
          <p role="status" className="text-small text-ink-2 sm:col-span-2">
            {last?.versions != null
              ? [
                  words.sent(last.versions),
                  last.playback &&
                    `${text.menuPlayback} · ${text.menuCounts(last.playback.versions, last.playback.withTracks)}`,
                  last.remembered && text.menuRemembered[last.remembered],
                  last.pending ? text.menuPending : last.incomplete && text.menuIncomplete,
                ]
                  .filter(Boolean)
                  .join(' · ')
              : words.noResponse}
          </p>
          {(['counter', 'visible'] as const).map((field) => (
            <Field key={field} label={words[field]}>
              <TextInput
                inputMode="numeric"
                autoComplete="off"
                placeholder={words.unknown}
                value={tv[field] ?? ''}
                onValue={(value) => {
                  if (value === '' || tvCount(value) !== null) onChange({ ...tv, [field]: value })
                }}
              />
            </Field>
          ))}
          <Field label={words.remembered}>
            <Select
              wrap
              value={tv.remembered ?? ''}
              options={[
                unknown,
                ...Object.entries(text.menuRemembered).map(([value, label]) => ({ value, label })),
              ]}
              onValue={(remembered) => onChange({ ...tv, remembered })}
            />
          </Field>
          <Field label={words.play}>
            <Select
              wrap
              value={tv.play ?? ''}
              options={[
                unknown,
                ...Object.entries(words.played).map(([value, label]) => ({ value, label })),
              ]}
              onValue={(play) => onChange({ ...tv, play })}
            />
          </Field>
        </>
      )}
    </div>
  )
}

function GuideCounts({ data }: { data: GuideCoverage }) {
  const { t, language } = useI18n()
  const words = t.sourceReports
  const { mapping } = t.lineup
  const { profile } = data
  function count(label: string, value: number) {
    return (
      <div key={label}>
        <dt className="hyphenate text-small text-ink-2">{label}</dt>
        <dd className="text-group figures text-ink">{value.toLocaleString(language)}</dd>
      </div>
    )
  }
  return (
    <>
      {(profile || data.channelListIncomplete) && (
        <h3 className="mb-2 text-control text-ink">{words.wholeSource}</h3>
      )}
      <dl className="mb-4 grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4">
        {(['onGuide', 'onOtherGuide', 'gapBeforeNext', 'noNext'] as const).map((field) =>
          count(words[field], data[field]),
        )}
      </dl>
      {data.manualMissingIds > 0 && (
        <p className="mb-4 max-w-measure text-control text-ink">
          {words.manualMissingIds(`${mapping.title} › ${mapping.states.missing}`)}
        </p>
      )}
      {data.channelListIncomplete && (
        <p className="mb-4 max-w-measure text-control text-ink">{words.channelListIncomplete}</p>
      )}
      {profile && (
        <>
          <h3 className="mb-2 text-control text-ink">{words.yourProfile}</h3>
          <dl className="mb-4 grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3">
            {count(words.visibleChannels, profile.channels)}
            {count(words.mappedChannels, profile.mapped)}
            {count(words.airingChannels, profile.onNow)}
          </dl>
        </>
      )}
    </>
  )
}
