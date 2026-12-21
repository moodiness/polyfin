import {
  ArrowClockwiseIcon,
  FilmSlateIcon,
  PlusIcon,
  TelevisionSimpleIcon,
} from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  ApiError,
  cancelRequest,
  fetchRequests,
  fetchWaitingTitles,
  queryClient,
  queryKeys,
  requestContent,
  reviewRequest,
  type ContentRequest,
  type RequestDecision,
  type RequestState,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import {
  Button,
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
import { fromWaiting, emptyTitle } from './waiting'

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
              setClosed(false)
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

function CreateRequest({ close }: { close: (sent: boolean) => void }) {
  const { t } = useI18n()
  const text = t.account.requests
  const toast = useToast()
  const [draft, setDraft] = useState(emptyTitle)
  const [showWaiting, setWaiting] = useState(false)
  const waiting = useQuery({
    queryKey: queryKeys.waitingTitles,
    queryFn: ({ signal }) => fetchWaitingTitles(signal),
    enabled: showWaiting,
    gcTime: 0,
  })
  const send = useMutation({
    mutationFn: requestContent,
    onSuccess: (item) => {
      toast(item.status === 'approved' ? text.approved : text.sent, { tone: 'ok' })
      close(true)
      void reload()
    },
  })
  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault()
        if (!send.isPending && draft.title.trim())
          send.mutate({ ...draft, year: Number(draft.year) })
      }}
    >
      <Button size="sm" aria-expanded={showWaiting} onClick={() => setWaiting(!showWaiting)}>
        {text.fromWaiting}
      </Button>
      {showWaiting &&
        (waiting.isPending ? (
          <SkeletonRows rows={2} label={t.common.loading} />
        ) : waiting.isError ? (
          <InlineError error={waiting.error} onRetry={() => void waiting.refetch()} />
        ) : waiting.data.items.length === 0 ? (
          <p className="text-small text-ink-2">{text.noWaiting}</p>
        ) : (
          <RowList compact>
            {waiting.data.items.map((item) => (
              <Row
                key={item.id}
                leading={<TitlePoster title={item} />}
                title={titleName(item)}
                onClick={() => {
                  setDraft(fromWaiting(item))
                  setWaiting(false)
                  send.reset()
                }}
              />
            ))}
          </RowList>
        ))}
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
      {send.isError && <InlineError error={send.error} />}
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          type="submit"
          disabled={!draft.title.trim()}
          loading={send.isPending}
        >
          {text.send}
        </Button>
        <Button disabled={send.isPending} onClick={() => close(false)}>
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
            <RequestRow key={item.id + item.status} item={item} admin={admin} closed={closed} />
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
  item,
  admin,
  closed,
}: {
  item: ContentRequest
  admin: boolean
  closed: boolean
}) {
  const { t } = useI18n()
  const text = t.account.requests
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
      {(item.details || item.reply || editing) && (
        <div className="grid gap-2 py-2 text-small text-ink-2">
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
                  <Button
                    size="sm"
                    disabled={change.isPending}
                    onClick={() => change.mutate('fulfilled')}
                  >
                    {text.fulfil}
                  </Button>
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
