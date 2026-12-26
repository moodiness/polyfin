import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  fetchGuideCoverage,
  queryClient,
  queryKeys,
  type CatalogTarget,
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
  const { t, language } = useI18n()
  const [content] = useState(() =>
    sourceReport(queryClient.getQueryData<Status>(queryKeys.status)?.version, input),
  )
  const words = t.sourceReports
  return (
    <ReportPreview words={t.appError} content={content}>
      {input.area === 'guide' ? (
        <dl className="mb-4 grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4">
          {(['onGuide', 'onOtherGuide', 'gapBeforeNext', 'noNext'] as const).map((field) => (
            <div key={field}>
              <dt className="hyphenate text-small text-ink-2">{words[field]}</dt>
              <dd className="text-group figures text-ink">
                {input.data[field].toLocaleString(language)}
              </dd>
            </div>
          ))}
        </dl>
      ) : (
        <p className="mb-2 max-w-measure text-control text-ink">{words[input.area]}</p>
      )}
      <p className="mb-2 max-w-measure text-small text-ink-2">{words.snapshot}</p>
    </ReportPreview>
  )
}
