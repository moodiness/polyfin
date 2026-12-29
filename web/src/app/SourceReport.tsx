import { useState } from 'react'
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
import { InlineError } from '@/ui'
import { ProblemReport, ReportPreview } from './ProblemReport'
import { sourceReport, type ReportData } from './sourceReports'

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
  const [content] = useState(() =>
    sourceReport(queryClient.getQueryData<Status>(queryKeys.status)?.version, input),
  )
  const words = t.sourceReports
  return (
    <ReportPreview words={t.appError} content={content}>
      {input.area === 'guide' ? (
        <GuideCounts data={input.data} />
      ) : (
        <p className="mb-2 max-w-measure text-control text-ink">{words[input.area]}</p>
      )}
      <p className="mb-2 max-w-measure text-small text-ink-2">{words.snapshot}</p>
    </ReportPreview>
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
