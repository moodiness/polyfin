import {
  ArrowClockwiseIcon,
  FilmSlateIcon,
  PlusIcon,
  TelevisionSimpleIcon,
} from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useCallback, useState } from 'react'
import {
  ApiError,
  cancelRequest,
  fetchRequestLanguages,
  fetchRequests,
  fetchWaitingTitles,
  queryClient,
  queryKeys,
  requestContent,
  reviewRequest,
  searchRequestTitles,
  type AccountTitle,
  type RequestMatch,
  type RequestLanguages,
  type ContentRequest,
  type RequestDecision,
  type RequestState,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import {
  Button,
  Checkbox,
  Field,
  InlineError,
  RelativeTime,
  Row,
  RowList,
  Segmented,
  Select,
  SkeletonRows,
  StatusPill,
  Textarea,
  TextInput,
  useToast,
  type StatusTone,
} from '@/ui'
import { titleName, TitlePoster } from '../account/WatchingLists'
import {
  catalogMatch,
  criteriaLabel,
  episodeRange,
  fromWaiting,
  emptyTitle,
  requestLanguages,
} from './waiting'

const reload = () => queryClient.invalidateQueries({ queryKey: queryKeys.requests })

export function MyRequests() {
  const { t } = useI18n()
  const text = t.account.requests
  const [form, setForm] = useState(false)
  const [page, setPage] = useState(0)
  const [closed, setClosed] = useState(false)
  return (
    <div className="space-y-4">
      {form ? (
        <CreateRequest
          close={(sent) => {
            setForm(false)
            if (sent) {
              setClosed(sent === 'closed')
              setPage(0)
            }
          }}
        />
      ) : (
        <Button icon={PlusIcon} onClick={() => setForm(true)}>
          {text.newRequest}
        </Button>
      )}
      <List admin={false} page={page} closed={closed} setPage={setPage} setClosed={setClosed} />
    </div>
  )
}

export function Queue() {
  const [page, setPage] = useState(0)
  const [closed, setClosed] = useState(false)
  return <List admin page={page} closed={closed} setPage={setPage} setClosed={setClosed} />
}

type Choice =
  | { mode: 'search' }
  | { mode: 'manual' }
  | { mode: 'catalog'; item: AccountTitle; match: RequestMatch }

function PickRequestTitle({
  initial,
  choose,
  manual,
  cancel,
}: {
  initial: string
  choose: (item: AccountTitle) => void
  manual: (term: string) => void
  cancel: () => void
}) {
  const { t } = useI18n()
  const text = t.account.requests
  const [term, setTerm] = useState(initial)
  const [source, setSource] = useState<'waiting' | 'catalog' | null>(null)
  const query = term.trim()
  const titles = useQuery({
    queryKey: source === 'waiting' ? queryKeys.waitingTitles : [...queryKeys.requestTitles, query],
    queryFn: async ({ signal }) =>
      source === 'waiting'
        ? (await fetchWaitingTitles(signal)).items
        : searchRequestTitles(query, signal),
    enabled: source !== null,
    gcTime: 0,
    retry: false,
  })
  return (
    <form
      className="space-y-3"
      onSubmit={(event) => {
        event.preventDefault()
        if (!query) return
        if (source === 'catalog') void titles.refetch()
        else setSource('catalog')
      }}
    >
      <Field label={text.name} help={text.searchHelp}>
        <TextInput
          value={term}
          maxLength={200}
          onValue={(next) => {
            setTerm(next)
            setSource(null)
          }}
        />
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          variant="primary"
          disabled={!query}
          loading={source === 'catalog' && titles.isFetching}
        >
          {text.search}
        </Button>
        <Button
          aria-expanded={source === 'waiting'}
          onClick={() => setSource(source === 'waiting' ? null : 'waiting')}
        >
          {text.fromWaiting}
        </Button>
      </div>
      {source &&
        (titles.isPending ? (
          <SkeletonRows rows={2} label={t.common.loading} />
        ) : titles.isError ? (
          <InlineError error={titles.error} onRetry={() => void titles.refetch()} />
        ) : !titles.data.length ? (
          <p className="text-small text-ink-2" role="status">
            {source === 'waiting' ? text.noWaiting : text.noMatches}
          </p>
        ) : (
          <RowList compact>
            {titles.data.map((item) => (
              <Row
                key={item.id}
                leading={<TitlePoster title={item} />}
                title={titleName(item)}
                meta={[item.kind === 'movie' ? text.movie : text.series, item.year || null]
                  .filter(Boolean)
                  .join(' · ')}
                onClick={() => choose(item)}
              />
            ))}
          </RowList>
        ))}
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => manual(query)}>{text.manual}</Button>
        <Button variant="ghost" onClick={cancel}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}

function useRequestLanguages(enabled: boolean) {
  const { t, language } = useI18n()
  const text = t.account.requests
  return useQuery({
    queryKey: queryKeys.requestLanguages,
    queryFn: ({ signal }) => fetchRequestLanguages(signal),
    enabled,
    staleTime: Infinity,
    select: useCallback(
      (data: RequestLanguages) => requestLanguages(data, language, text),
      [language, text],
    ),
  })
}

function MatchFields({
  match,
  update,
}: {
  match: RequestMatch
  update: (value: RequestMatch) => void
}) {
  const { t } = useI18n()
  const text = t.account.requests
  const choices = useRequestLanguages(true)
  const options = choices.data
  const first = match.first ?? 1
  return (
    <>
      {match.season !== undefined && (
        <div className="space-y-2">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={text.season}>
              <TextInput
                required
                type="number"
                min={0}
                max={9999}
                value={Number.isNaN(match.season) ? '' : match.season}
                onValue={(value) =>
                  update({ ...match, season: value === '' ? NaN : Number(value) })
                }
              />
            </Field>
            <Field label={text.firstEpisode}>
              <TextInput
                required
                type="number"
                min={1}
                max={99999}
                value={match.first || ''}
                onValue={(value) => update(episodeRange(match, Number(value)))}
              />
            </Field>
            <Field label={text.lastEpisode}>
              <TextInput
                required
                type="number"
                min={Math.max(1, first)}
                max={Math.min(99999, first + 31)}
                value={match.last || ''}
                onValue={(value) => update({ ...match, last: Number(value) })}
              />
            </Field>
          </div>
          <p className="text-small text-ink-2">{text.rangeHelp}</p>
        </div>
      )}
      {options ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={text.audioLanguage}>
            <Select
              value={match.audioLanguage ?? ''}
              onValue={(audioLanguage) => update({ ...match, audioLanguage })}
              options={options.audio}
            />
          </Field>
          <Field label={text.subtitleLanguage}>
            <Select
              value={match.subtitleLanguage ?? ''}
              onValue={(subtitleLanguage) => update({ ...match, subtitleLanguage })}
              options={options.subtitles}
            />
          </Field>
        </div>
      ) : choices.isError ? (
        <InlineError error={choices.error} onRetry={() => void choices.refetch()} />
      ) : (
        <SkeletonRows rows={1} label={t.common.loading} />
      )}
      <div className="grid items-end gap-3 sm:grid-cols-2">
        <Field label={text.quality}>
          <Select<0 | 1080 | 2160>
            value={match.minHeight ?? 0}
            onValue={(minHeight) => update({ ...match, minHeight })}
            options={[
              { value: 0, label: text.any },
              { value: 1080, label: '1080p' },
              { value: 2160, label: '4K' },
            ]}
          />
        </Field>
        <Checkbox
          label={text.hdr}
          checked={!!match.hdr}
          onChange={(hdr) => update({ ...match, hdr })}
        />
      </div>
      <p className="text-small text-ink-2">{text.checkHelp}</p>
    </>
  )
}

function CreateRequest({ close }: { close: (result?: 'open' | 'closed') => void }) {
  const { t } = useI18n()
  const text = t.account.requests
  const toast = useToast()
  const [draft, setDraft] = useState(emptyTitle)
  const [choice, setChoice] = useState<Choice>({ mode: 'search' })
  const send = useMutation({
    mutationFn: requestContent,
    onSuccess: (item) => {
      const ready = item.status === 'fulfilled'
      toast(
        ready ? text.alreadyAvailable : item.status === 'approved' ? text.approved : text.sent,
        { tone: 'ok' },
      )
      close(ready ? 'closed' : 'open')
      void reload()
    },
  })
  if (choice.mode === 'search')
    return (
      <PickRequestTitle
        initial={draft.title}
        choose={(item) => {
          setDraft(fromWaiting(item))
          setChoice({ mode: 'catalog', item, match: catalogMatch(item) })
        }}
        manual={(title) => {
          setDraft({ ...emptyTitle, title })
          setChoice({ mode: 'manual' })
        }}
        cancel={() => close()}
      />
    )
  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault()
        if (send.isPending) return
        if (choice.mode === 'catalog') send.mutate({ match: choice.match })
        else if (draft.title.trim()) send.mutate({ ...draft, year: Number(draft.year) })
      }}
    >
      {choice.mode === 'catalog' ? (
        <>
          <div className="flex items-center gap-3">
            <TitlePoster title={choice.item} />
            <p className="min-w-0 break-words font-medium">
              {[draft.title, draft.year].filter(Boolean).join(' · ')}
            </p>
          </div>
          <MatchFields match={choice.match} update={(match) => setChoice({ ...choice, match })} />
        </>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-[10rem_minmax(0,1fr)_8rem]">
            <Field label={text.kind}>
              <Select
                value={draft.kind}
                onValue={(kind) => setDraft({ ...draft, kind })}
                options={[
                  { value: 'movie', label: text.movie },
                  { value: 'series', label: text.series },
                ]}
              />
            </Field>
            <Field label={text.name}>
              <TextInput
                required
                maxLength={200}
                value={draft.title}
                onValue={(title) => setDraft({ ...draft, title })}
              />
            </Field>
            <Field label={text.year}>
              <TextInput
                type="number"
                min={1870}
                max={2200}
                value={draft.year}
                onValue={(year) => setDraft({ ...draft, year })}
              />
            </Field>
          </div>
          <Field label={text.details} help={text.detailsHelp}>
            <Textarea
              rows={2}
              maxLength={500}
              value={draft.details}
              onValue={(details) => setDraft({ ...draft, details })}
            />
          </Field>
        </>
      )}
      {send.isError && <InlineError error={send.error} />}
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          type="submit"
          disabled={!draft.title.trim()}
          loading={send.isPending}
        >
          {choice.mode === 'catalog' ? text.checkSubmit : text.send}
        </Button>
        <Button
          disabled={send.isPending}
          onClick={() => {
            send.reset()
            setChoice({ mode: 'search' })
          }}
        >
          {text.changeTitle}
        </Button>
        {choice.mode === 'catalog' && (
          <Button
            disabled={send.isPending}
            onClick={() => {
              send.reset()
              setChoice({ mode: 'manual' })
            }}
          >
            {text.manual}
          </Button>
        )}
        <Button variant="ghost" disabled={send.isPending} onClick={() => close()}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}

function List({
  admin,
  page,
  closed,
  setPage,
  setClosed,
}: {
  admin: boolean
  page: number
  closed: boolean
  setPage: (page: number) => void
  setClosed: (closed: boolean) => void
}) {
  const { t } = useI18n()
  const text = t.account.requests
  const requests = useQuery({
    queryKey: [...queryKeys.requests, admin, closed, page],
    queryFn: ({ signal }) => fetchRequests(admin, closed, page, signal),
  })
  const languages = useRequestLanguages(
    requests.data?.items.some(({ match }) => match?.audioLanguage || match?.subtitleLanguage) ??
      false,
  )
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented
          label={text.filter}
          value={closed ? 'closed' : 'open'}
          options={[
            { value: 'open', label: text.open },
            { value: 'closed', label: text.closed },
          ]}
          onChange={(value) => {
            setClosed(value === 'closed')
            setPage(0)
          }}
        />
        <Button
          size="sm"
          variant="ghost"
          icon={ArrowClockwiseIcon}
          loading={requests.isFetching && !requests.isPending}
          onClick={() => void requests.refetch()}
        >
          {text.refresh}
        </Button>
      </div>
      {requests.isPending ? (
        <SkeletonRows rows={2} label={t.common.loading} />
      ) : requests.isError ? (
        <InlineError error={requests.error} onRetry={() => void requests.refetch()} />
      ) : requests.data.items.length === 0 ? (
        <p className="text-body text-ink-2">{closed ? text.noClosed : text.noOpen}</p>
      ) : (
        <RowList>
          {requests.data.items.map((item) => (
            <RequestRow
              key={item.id + item.status}
              item={item}
              admin={admin}
              closed={closed}
              names={languages.data?.names}
            />
          ))}
        </RowList>
      )}
      {(page > 0 || requests.data?.more) && (
        <div className="flex gap-2">
          <Button size="sm" disabled={page === 0} onClick={() => setPage(page - 1)}>
            {text.previous}
          </Button>
          <Button size="sm" disabled={!requests.data?.more} onClick={() => setPage(page + 1)}>
            {text.next}
          </Button>
        </div>
      )}
    </div>
  )
}

const tones: Record<RequestState, StatusTone> = {
  pending: 'warn',
  approved: 'ok',
  fulfilled: 'ok',
  declined: 'danger',
  cancelled: 'muted',
}

function RequestRow({
  names,
  item,
  admin,
  closed,
}: {
  names: ReadonlyMap<string, string> | undefined
  item: ContentRequest
  admin: boolean
  closed: boolean
}) {
  const { t } = useI18n()
  const text = t.account.requests
  const criteria = item.match && criteriaLabel(item.match, text, names)
  const toast = useToast()
  const [editing, setEditing] = useState(false)
  const [reply, setReply] = useState(item.reply)
  const change = useMutation({
    mutationFn: (decision: RequestDecision['status'] | 'cancelled') =>
      decision === 'cancelled'
        ? cancelRequest(item.id)
        : reviewRequest({ id: item.id, from: item.status, status: decision, reply }),
    onSuccess: (_, status) => {
      toast(text[status], { tone: 'ok' })
      setEditing(false)
      void reload()
    },
    onError: (error) => {
      toast(errorMessage(t, error), { tone: 'danger' })
      if (error instanceof ApiError && error.status === 409) void reload()
    },
  })
  return (
    <Row
      leading={item.kind === 'series' ? TelevisionSimpleIcon : FilmSlateIcon}
      title={item.title}
      meta={
        <>
          {[item.requester, text[item.kind], item.year || null].filter(Boolean).join(' · ')} ·{' '}
          <RelativeTime iso={item.updatedAt} />
        </>
      }
      titleAside={<StatusPill tone={tones[item.status]}>{text[item.status]}</StatusPill>}
      actions={
        !closed && (
          <Button
            size="sm"
            disabled={change.isPending}
            aria-expanded={editing}
            onClick={() => setEditing(!editing)}
          >
            {editing ? t.common.cancel : admin ? text.review : text.withdraw}
          </Button>
        )
      }
    >
      {(item.match || item.details || item.reply || editing) && (
        <div className="grid gap-2 py-2 text-small text-ink-2">
          {item.match && item.check && (
            <div className="space-y-1">
              {criteria && <p className="font-medium text-ink">{criteria}</p>}
              <p>
                {text[item.check.state]}
                {item.checkedAt && (
                  <>
                    {' '}
                    · <RelativeTime iso={item.checkedAt} />
                  </>
                )}
              </p>
              {!!item.check.waiting?.length && (
                <p>
                  {text.waitingEpisodes} · {item.check.waiting.join(', ')}
                </p>
              )}
            </div>
          )}
          {item.details && <p className="whitespace-pre-wrap break-words">{item.details}</p>}
          {item.reply && !editing && (
            <p className="whitespace-pre-wrap break-words">
              <strong>{text.reply}</strong> · {item.reply}
            </p>
          )}
          {editing &&
            (admin ? (
              <>
                <Field label={text.reply}>
                  <Textarea maxLength={500} rows={2} value={reply} onValue={setReply} />
                </Field>
                <div className="flex flex-wrap gap-2">
                  {item.status === 'pending' && (
                    <Button
                      size="sm"
                      variant="primary"
                      disabled={change.isPending}
                      onClick={() => change.mutate('approved')}
                    >
                      {text.approve}
                    </Button>
                  )}
                  {!item.match && (
                    <Button
                      size="sm"
                      disabled={change.isPending}
                      onClick={() => change.mutate('fulfilled')}
                    >
                      {text.fulfil}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={change.isPending}
                    onClick={() => change.mutate('declined')}
                  >
                    {text.decline}
                  </Button>
                </div>
              </>
            ) : (
              <div>
                <Button
                  size="sm"
                  variant="danger"
                  loading={change.isPending}
                  onClick={() => change.mutate('cancelled')}
                >
                  {text.confirmWithdraw}
                </Button>
              </div>
            ))}
        </div>
      )}
    </Row>
  )
}
