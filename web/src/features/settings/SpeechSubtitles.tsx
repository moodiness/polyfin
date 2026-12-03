import { ClosedCaptioningIcon } from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  ApiError,
  cancelSpeechJob,
  deleteSpeechJob,
  fetchSpeechJobs,
  queryClient,
  queryKeys,
  revealServerSecret,
  testSpeechEndpoint,
  type SpeechJob,
  type SpeechJobState,
} from '@/api'
import { errorMessage, formatSpan } from '@/format'
import { useI18n } from '@/i18n'
import {
  Button,
  ConfirmDialog,
  EmptyState,
  InlineError,
  Notice,
  ProgressBar,
  RelativeTime,
  Row,
  RowList,
  SettingRow,
  SkeletonRows,
  StatusPill,
  useToast,
  type StatusTone,
} from '@/ui'
import { PlainRow, SettingsGroup } from './parts'
import type { SectionFormApi } from './SectionForm'

/** How often the jobs are read again while one waits or runs. */
const refreshEvery = 5_000

/** The ISO 639-2/B codes that differ from their /T code, which Intl names. */
const terminologyCodes: Readonly<Record<string, string>> = {
  alb: 'sqi',
  arm: 'hye',
  baq: 'eus',
  bur: 'mya',
  chi: 'zho',
  cze: 'ces',
  dut: 'nld',
  fre: 'fra',
  geo: 'kat',
  ger: 'deu',
  gre: 'ell',
  ice: 'isl',
  mac: 'mkd',
  mao: 'mri',
  may: 'msa',
  per: 'fas',
  rum: 'ron',
  slo: 'slk',
  tib: 'bod',
  wel: 'cym',
}

/** A language's ISO 639-2/B code named in the reader's language, or the code Intl does not know. */
function languageName(code: string, language: string): string {
  const name =
    new Intl.DisplayNames([language], { type: 'language', fallback: 'code' }).of(
      terminologyCodes[code] ?? code,
    ) ?? code
  return name.charAt(0).toLocaleUpperCase(language) + name.slice(1)
}

const stateTones: Record<SpeechJobState, StatusTone> = {
  waiting: 'muted',
  running: 'live',
  done: 'ok',
  failed: 'danger',
  cancelled: 'muted',
}

/**
 * Settings › Playback › Subtitles by speech recognition: the endpoint the versions' audio is sent
 * to, its Test button, and the list of the subtitles asked for, to cancel or delete.
 */
export default function SpeechSubtitles({
  form,
  saved,
  update,
  error,
  number,
  range,
  limits,
  minMax,
}: Pick<
  SectionFormApi,
  'form' | 'saved' | 'update' | 'error' | 'number' | 'range' | 'limits' | 'minMax'
>) {
  const { t } = useI18n()
  const text = t.settings.speech
  return (
    <>
      <SettingsGroup title={text.group}>
        <PlainRow anchor="speech-subtitles">
          <p className="max-w-measure text-small text-ink-2">{text.groupHelp}</p>
        </PlainRow>
        <SettingRow
          kind="text"
          anchor="speech-url"
          label={text.url}
          help={text.urlHelp}
          error={error('speech-url')}
          inputMode="url"
          value={form.speechUrl}
          onChange={(speechUrl) => update({ speechUrl })}
          maxLength={limits('speechUrl').max}
          mono
          saved={saved.speechUrl}
        />
        <SettingRow
          kind="secret"
          anchor="speech-key"
          label={text.key}
          help={text.keyHelp}
          saved={form.speechKeySet}
          value={form.speechKey}
          onValue={(speechKey) => update({ speechKey })}
          reveal={() => revealServerSecret('speechKey')}
          error={error('speech-key')}
        />
        <SettingRow
          kind="text"
          anchor="speech-model"
          label={text.model}
          help={text.modelHelp}
          error={error('speech-model')}
          value={form.speechModel}
          onChange={(speechModel) => update({ speechModel })}
          maxLength={limits('speechModel').max}
          mono
          saved={saved.speechModel}
        />
        <SettingRow
          kind="number"
          anchor="speech-jobs"
          label={text.jobs}
          help={text.jobsHelp(range('speechJobs'))}
          error={error('speech-jobs')}
          {...minMax('speechJobs')}
          step={1}
          {...number('speech-jobs', form.speechJobs, (value) =>
            update({ speechJobs: Math.trunc(value) }),
          )}
          saved={saved.speechJobs}
        />
        <PlainRow anchor="speech-test">
          <EndpointTest
            speechUrl={form.speechUrl}
            speechKey={form.speechKey}
            speechModel={form.speechModel}
          />
        </PlainRow>
      </SettingsGroup>
      <SettingsGroup title={text.list}>
        <PlainRow anchor="speech-jobs-list">
          <p className="mb-4 max-w-measure text-small text-ink-2">{text.listHelp}</p>
          <Jobs />
        </PlainRow>
      </SettingsGroup>
    </>
  )
}

/** The Test button, and what the last test said, until the endpoint changes. */
function EndpointTest(endpoint: { speechUrl: string; speechKey?: string; speechModel: string }) {
  const { t } = useI18n()
  const text = t.settings.speech
  const test = useMutation({ mutationFn: () => testSpeechEndpoint(endpoint) })
  const [tested, setTested] = useState('')
  const current = JSON.stringify(endpoint)
  // A result belongs to the endpoint it tested: changing it clears the result.
  const shown = tested === current && !test.isPending
  let result = null
  if (shown && test.isSuccess) {
    result = (
      <Notice tone="ok" live>
        {text.testOk}
      </Notice>
    )
  } else if (shown && test.isError) {
    const detail = test.error instanceof ApiError ? test.error.detail : null
    result = (
      <Notice tone="danger" live>
        {errorMessage(t, test.error)}
        {detail !== null && <span className="mt-1 block font-mono break-words">{detail}</span>}
      </Notice>
    )
  }
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Button
          loading={test.isPending}
          disabled={endpoint.speechUrl.trim() === ''}
          onClick={() => {
            setTested(current)
            test.mutate()
          }}
        >
          {text.test}
        </Button>
        <p className="max-w-measure text-small text-ink-2">{text.testHelp}</p>
      </div>
      {result}
    </div>
  )
}

/** The jobs, read again every few seconds while one waits or runs. */
function Jobs() {
  const { t } = useI18n()
  const text = t.settings.speech
  const jobs = useQuery({
    queryKey: queryKeys.speechJobs,
    queryFn: ({ signal }) => fetchSpeechJobs(signal),
    refetchInterval: (query) =>
      query.state.data?.jobs.some((job) => job.state === 'waiting' || job.state === 'running')
        ? refreshEvery
        : false,
  })
  if (jobs.isError) {
    return (
      <InlineError onRetry={() => void jobs.refetch()} retrying={jobs.isFetching}>
        {errorMessage(t, jobs.error)}
      </InlineError>
    )
  }
  if (jobs.data === undefined) {
    return <SkeletonRows rows={2} label={t.common.loading} />
  }
  const waiting = jobs.data.jobs.some((job) => job.state === 'waiting')
  return (
    <div className="grid gap-3">
      {!jobs.data.on && waiting && <Notice tone="warn">{text.off}</Notice>}
      {jobs.data.jobs.length === 0 ? (
        <EmptyState icon={ClosedCaptioningIcon} title={text.empty} />
      ) : (
        <RowList aria-label={text.list}>
          {jobs.data.jobs.map((job) => (
            <JobRow key={job.id} job={job} />
          ))}
        </RowList>
      )}
    </div>
  )
}

function JobRow({ job }: { job: SpeechJob }) {
  const { t, language } = useI18n()
  const text = t.settings.speech
  const toast = useToast()
  const [deleting, setDeleting] = useState(false)
  const refresh = () => void queryClient.invalidateQueries({ queryKey: queryKeys.speechJobs })
  const cancel = useMutation({
    mutationFn: () => cancelSpeechJob(job.id),
    onSuccess: () => toast(text.cancelled(job.title)),
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: () => deleteSpeechJob(job.id),
    onSuccess: () => {
      setDeleting(false)
      toast(text.deleted(job.title))
    },
    onSettled: (_data, error) => {
      if (error === null || (error instanceof ApiError && error.status === 404)) refresh()
    },
  })
  const under = job.state === 'waiting' || job.state === 'running'
  const asker = job.requestedBy === null ? text.askedByGone : text.askedBy(job.requestedBy.name)
  return (
    <Row
      leading={ClosedCaptioningIcon}
      title={<span className="break-words">{job.title}</span>}
      titleAside={<StatusPill tone={stateTones[job.state]}>{text.states[job.state]}</StatusPill>}
      meta={
        <span>
          {languageName(job.language, language)} · {asker} ·{' '}
          <RelativeTime iso={job.finishedAt ?? job.createdAt} />
        </span>
      }
      trailing={
        <span className="flex flex-wrap justify-end gap-2">
          {under && (
            <Button variant="ghost" loading={cancel.isPending} onClick={() => cancel.mutate()}>
              {text.cancel}
            </Button>
          )}
          <Button
            variant="ghost"
            onClick={() => {
              remove.reset()
              setDeleting(true)
            }}
          >
            {text.delete}
          </Button>
        </span>
      }
    >
      {job.state === 'running' && job.lengthSeconds > 0 && (
        <ProgressBar
          className="mt-3 max-w-measure"
          size="sm"
          value={job.doneSeconds / job.lengthSeconds}
          label={text.progressOf(job.title)}
          valueText={text.progress(
            formatSpan(job.doneSeconds, language),
            formatSpan(job.lengthSeconds, language),
          )}
        />
      )}
      {job.state === 'failed' && job.failure !== undefined && (
        <p className="mt-2 max-w-measure text-small text-ink-2">
          {text.failures[job.failure]}
          {job.error !== undefined && (
            <span className="mt-1 block font-mono text-micro break-words text-ink-3">
              {job.error}
            </span>
          )}
        </p>
      )}
      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => remove.mutate()}
        title={text.deleteTitle(job.title)}
        confirmLabel={text.delete}
        tone="danger"
        busy={remove.isPending}
        error={remove.isError ? errorMessage(t, remove.error) : undefined}
      >
        {under ? text.deleteUnderWayBody : text.deleteBody}
      </ConfirmDialog>
    </Row>
  )
}
