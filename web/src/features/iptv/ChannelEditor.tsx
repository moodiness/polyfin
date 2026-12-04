import { ArrowCounterClockwiseIcon, LinkIcon, PlusIcon, TrashIcon } from '@phosphor-icons/react'
import { useDeferredValue, useId, useState, type FormEvent } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  addChannelStream,
  deleteChannelStream,
  fetchChannelLinks,
  fetchLineupCategories,
  fetchLineupChannel,
  queryClient,
  queryKeys,
  resetChannelLinks,
  retryChannelStreams,
  saveChannelLinks,
  saveChannelStreams,
  searchChannelLinks,
  testChannelLink,
  updateLineupChannel,
  type ChannelLinkMember,
  type ChannelLinks,
  type ChannelPatch,
  type LineupChannel,
  type Scope,
} from '@/api'
import { invalidateLineup, iptvCatalog } from '@/features/iptv/lineup'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import {
  Badge,
  Button,
  Checkbox,
  cx,
  Field,
  FieldError,
  IconButton,
  InlineError,
  Select,
  Skeleton,
  SkeletonText,
  StatusPill,
  Switch,
  Textarea,
  TextInput,
  useToast,
  MoveButtons,
  RelativeTime,
} from '@/ui'
import { MappingControls, mappingWords, MappingText } from './MappingControls'
import { ChannelLogo } from './shared'

/** The padding of the editor's parts, lined up with the dialog's title. */
const pad = 'px-5'

/** Edits one channel: its name, logo, description, category, number, streams and guide. */
export default function ChannelEditor({
  scope,
  id,
  channelId,
}: {
  scope: Scope
  id: string
  channelId: string
}) {
  const { t } = useI18n()
  const key = [...queryKeys.lineup(scope, id), 'channel', channelId]
  const channel = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => fetchLineupChannel(scope, id, channelId, signal),
  })
  const show = (updated: LineupChannel) => {
    queryClient.setQueryData(key, updated)
    invalidateLineup(scope, id)
  }
  if (channel.isPending) {
    return (
      <div role="status" aria-label={t.common.loading} className={cx(pad, 'space-y-5 pb-5')}>
        <div className="flex items-center gap-3">
          <Skeleton className="size-11 rounded-art" />
          <SkeletonText className="flex-1" />
        </div>
        {Array.from({ length: 4 }, (_, index) => (
          <span key={index} className="block space-y-1.5">
            <Skeleton className="h-3.5 w-28" />
            <Skeleton className="h-9.5 w-full rounded-field" />
          </span>
        ))}
      </div>
    )
  }
  if (channel.isError) {
    return (
      <div className={cx(pad, 'pb-5')}>
        <InlineError onRetry={() => void channel.refetch()} retrying={channel.isFetching}>
          {errorMessage(t, channel.error)}
        </InlineError>
      </div>
    )
  }
  return (
    <div className="space-y-8 pb-5 max-sm:space-y-7">
      <Details scope={scope} id={id} channel={channel.data} onSaved={show} />
      <Streams scope={scope} id={id} channel={channel.data} onSaved={show} />
      {scope === 'shared' && <Links id={id} channel={channel.data} />}
      <Guide scope={scope} id={id} channel={channel.data} />
    </div>
  )
}

function Details({
  scope,
  id,
  channel,
  onSaved,
}: {
  scope: Scope
  id: string
  channel: LineupChannel
  onSaved: (channel: LineupChannel) => void
}) {
  const { t } = useI18n()
  const toast = useToast()
  const text = t.lineup.editor
  const [name, setName] = useState(channel.name)
  const [logo, setLogo] = useState(channel.logo ?? '')
  const [description, setDescription] = useState(channel.description)
  const [category, setCategory] = useState(channel.category.id)
  const [number, setNumber] = useState(
    channel.fixedNumber === null ? '' : String(channel.fixedNumber),
  )
  const [showInApps, setShowInApps] = useState(channel.showInApps)
  const showId = useId()
  // Apps list it: on, shown by its line-up, Show in apps on, and in a group when they must be.
  const inApps = channel.shown && channel.showInApps && !channel.inNoGroup
  const categories = useQuery({
    queryKey: [...queryKeys.lineup(scope, id), 'categories'],
    queryFn: ({ signal }) => fetchLineupCategories(scope, id, signal),
  })
  const save = useMutation({
    mutationFn: (patch: ChannelPatch) => updateLineupChannel(scope, id, channel.id, patch),
    onSuccess: (updated) => {
      setName(updated.name)
      setLogo(updated.logo ?? '')
      setDescription(updated.description)
      setCategory(updated.category.id)
      setNumber(updated.fixedNumber === null ? '' : String(updated.fixedNumber))
      setShowInApps(updated.showInApps)
      onSaved(updated)
      toast(text.saved)
    },
  })
  const numberValue = number.trim() === '' ? null : Number(number)
  const numberInvalid =
    numberValue !== null &&
    (!Number.isInteger(numberValue) || numberValue < 1 || numberValue > 99999)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (numberInvalid) return
    const patch: ChannelPatch = {}
    if (name.trim() !== channel.name) patch.name = name.trim()
    if (logo.trim() !== (channel.logo ?? '')) patch.logo = logo.trim() === '' ? null : logo.trim()
    if (description !== channel.description) patch.description = description
    if (category !== channel.category.id) {
      patch.category = category === channel.providerCategoryId ? null : category
    }
    if (numberValue !== channel.fixedNumber) patch.number = numberValue
    if (showInApps !== channel.showInApps) patch.showInApps = showInApps
    save.mutate(patch)
  }

  return (
    <form onSubmit={submit} noValidate className={cx(pad, 'space-y-4')}>
      <div className="flex items-center gap-4">
        <ChannelLogo id={channel.id} logo={channel.logo} name={channel.name} large />
        <div className="min-w-0">
          <p className="text-h3 break-words text-ink">{channel.name}</p>
          <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-small text-ink-2">
            <StatusPill tone={inApps ? 'ok' : 'muted'}>
              {inApps ? text.shownInApps : text.notShownInApps}
            </StatusPill>
            {channel.number !== null && (
              <span className="figures">{text.numberNow(channel.number)}</span>
            )}
          </p>
          {!channel.shown && channel.needsDrm && (
            <p className="mt-1 text-small text-ink-2">{text.needsDrm}</p>
          )}
          {channel.groups.length > 0 && (
            <p className="mt-1 text-small break-words text-ink-2">
              {text.groups(channel.groups.join(', '))}
            </p>
          )}
          {channel.inNoGroup && <p className="mt-1 text-small text-ink-2">{text.inNoGroup}</p>}
        </div>
      </div>
      <Field
        label={text.name}
        help={text.providerValue(channel.providerName)}
        aside={
          channel.renamed && (
            <Button
              size="sm"
              variant="ghost"
              icon={ArrowCounterClockwiseIcon}
              onClick={() => save.mutate({ name: null })}
            >
              {text.resetName}
            </Button>
          )
        }
      >
        <TextInput value={name} maxLength={100} autoComplete="off" onValue={setName} />
      </Field>
      <Field
        label={text.logo}
        help={channel.providerLogo ? text.providerValue(channel.providerLogo) : text.logoHint}
        aside={
          channel.logo !== channel.providerLogo && (
            <Button
              size="sm"
              variant="ghost"
              icon={ArrowCounterClockwiseIcon}
              onClick={() => save.mutate({ logo: null })}
            >
              {text.resetLogo}
            </Button>
          )
        }
      >
        <TextInput
          type="url"
          inputMode="url"
          value={logo}
          autoComplete="off"
          spellCheck={false}
          placeholder="https://…/logo.png"
          onValue={setLogo}
        />
      </Field>
      <Field label={text.description}>
        <Textarea value={description} maxLength={2000} rows={3} onValue={setDescription} />
      </Field>
      <Field label={text.category} help={channel.moved ? text.movedHint : undefined}>
        <Select
          value={category}
          options={(categories.data?.items ?? [channel.category]).map((c) => ({
            value: c.id,
            label: `${c.name || t.lineup.exclusions.noGroup}${
              c.id === channel.providerCategoryId ? ` ${text.providerCategory}` : ''
            }`,
          }))}
          onValue={setCategory}
        />
      </Field>
      <Field
        label={text.number}
        help={
          channel.providerNumber !== null
            ? `${text.numberHint} ${text.providerValue(channel.providerNumber)}`
            : text.numberHint
        }
        error={numberInvalid ? text.numberInvalid : undefined}
      >
        <TextInput
          type="number"
          inputMode="numeric"
          mono
          min={1}
          max={99999}
          step={1}
          value={number}
          onValue={setNumber}
          className="max-w-48"
        />
      </Field>
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0">
          <p id={showId} className="text-body text-ink">
            {text.showInApps}
          </p>
          <p id={`${showId}-help`} className="mt-0.5 max-w-measure text-small text-ink-2">
            {text.showInAppsHelp}
          </p>
        </div>
        <Switch
          labelledBy={showId}
          describedById={`${showId}-help`}
          checked={showInApps}
          onChange={setShowInApps}
        />
      </div>
      {save.isError && <FieldError>{errorMessage(t, save.error)}</FieldError>}
      <Button type="submit" variant="primary" loading={save.isPending}>
        {save.isPending ? t.common.saving : t.common.save}
      </Button>
    </form>
  )
}

function Streams({
  scope,
  id,
  channel,
  onSaved,
}: {
  scope: Scope
  id: string
  channel: LineupChannel
  onSaved: (channel: LineupChannel) => void
}) {
  const { t } = useI18n()
  const toast = useToast()
  const text = t.lineup.streams
  const titleId = useId()
  const [streams, setStreams] = useState(channel.streams)
  const [url, setUrl] = useState('')
  const [label, setLabel] = useState('')
  const dirty =
    streams.map((s) => `${s.id}:${s.enabled}`).join() !==
    channel.streams.map((s) => `${s.id}:${s.enabled}`).join()
  const save = useMutation({
    mutationFn: () =>
      saveChannelStreams(
        scope,
        id,
        channel.id,
        streams.map((s) => ({ id: s.id, enabled: s.enabled })),
      ),
    onSuccess: (updated) => {
      setStreams(updated.streams)
      onSaved(updated)
      toast(t.lineup.editor.saved)
    },
  })
  const add = useMutation({
    mutationFn: () =>
      addChannelStream(scope, id, channel.id, {
        url: url.trim(),
        label: label.trim() || text.defaultLabel,
      }),
    onSuccess: (updated) => {
      setUrl('')
      setLabel('')
      setStreams(updated.streams)
      onSaved(updated)
    },
  })
  const remove = useMutation({
    mutationFn: (streamId: string) => deleteChannelStream(scope, id, channel.id, streamId),
    onSuccess: (updated) => {
      setStreams(updated.streams)
      onSaved(updated)
    },
  })
  const retry = useMutation({
    mutationFn: () => retryChannelStreams(scope, id, channel.id),
    onSuccess: (updated) => {
      setStreams(updated.streams)
      onSaved(updated)
      toast(text.retried)
    },
  })
  const failing = streams.some((s) => s.health.failure !== '')

  function move(from: number, to: number) {
    setStreams((current) => {
      const next = [...current]
      const [moved] = next.splice(from, 1)
      next.splice(to, 0, moved)
      return next
    })
  }

  return (
    <section aria-labelledby={titleId} className={cx(pad, 'space-y-3')}>
      <div>
        <h3 id={titleId} className="text-group text-ink">
          {text.title}
        </h3>
        <p className="mt-1 text-small text-ink-2">{text.help}</p>
      </div>
      <ol className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
        {streams.map((stream, index) => (
          <li
            key={stream.id}
            className="flex min-h-12 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 rounded-control bg-s1 py-1.5 pr-1.5 pl-3.5"
          >
            <span className="figures w-5 text-right text-small text-ink-3">{index + 1}</span>
            <div className="min-w-0 flex-1 basis-40">
              <Checkbox
                label={stream.label || text.unnamed}
                help={
                  stream.custom ? (
                    <span className="figures break-all">{stream.address ?? ''}</span>
                  ) : (
                    text.provider
                  )
                }
                checked={stream.enabled}
                onChange={(enabled) =>
                  setStreams((current) =>
                    current.map((s) => (s.id === stream.id ? { ...s, enabled } : s)),
                  )
                }
              />
            </div>
            {stream.custom && <Badge tone="accent">{text.custom}</Badge>}
            {stream.drm !== '' && (
              <span className="basis-full pb-1.5 pl-8 text-micro text-ink-3">
                <StatusPill tone="danger">{text.drm(stream.drm)}</StatusPill>
              </span>
            )}
            {stream.health.failure !== '' && stream.health.failedAt && (
              <span className="basis-full pb-1.5 pl-8 text-micro text-ink-3">
                <StatusPill tone={stream.health.hiddenUntil ? 'danger' : 'warn'}>
                  {text.failures[stream.health.failure]}
                </StatusPill>{' '}
                <RelativeTime iso={stream.health.failedAt} />
                {stream.health.hiddenUntil && (
                  <>
                    {' · '}
                    {text.leftOutUntil} <RelativeTime iso={stream.health.hiddenUntil} />
                  </>
                )}
              </span>
            )}
            <span className="flex items-center">
              <MoveButtons
                name={stream.label}
                index={index}
                count={streams.length}
                onMove={(to) => move(index, to)}
              />
              {stream.custom && (
                <IconButton
                  size="sm"
                  danger
                  icon={TrashIcon}
                  disabled={remove.isPending || dirty}
                  title={dirty ? text.saveFirst : undefined}
                  label={text.removeLabel(stream.label)}
                  onClick={() => remove.mutate(stream.id)}
                />
              )}
            </span>
          </li>
        ))}
      </ol>
      {dirty && <p className="text-small text-warn">{text.saveFirst}</p>}
      {(save.isError || remove.isError || retry.isError) && (
        <FieldError>{errorMessage(t, save.error ?? remove.error ?? retry.error)}</FieldError>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          loading={save.isPending}
          disabled={!dirty}
          onClick={() => save.mutate()}
        >
          {save.isPending ? t.common.saving : text.save}
        </Button>
        <Button variant="ghost" disabled={!dirty} onClick={() => setStreams(channel.streams)}>
          {t.lineup.reset}
        </Button>
        {failing && (
          <Button variant="ghost" loading={retry.isPending} onClick={() => retry.mutate()}>
            {text.retry}
          </Button>
        )}
      </div>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (url.trim() !== '') add.mutate()
        }}
        noValidate
        className="space-y-3.5 pt-3"
      >
        <h4 className="text-h3 text-ink">{text.addTitle}</h4>
        <Field
          label={text.url}
          help={text.urlHint}
          error={add.isError ? errorMessage(t, add.error) : undefined}
        >
          <TextInput
            type="url"
            inputMode="url"
            value={url}
            autoComplete="off"
            spellCheck={false}
            placeholder="https://…/stream.m3u8"
            onValue={(value) => {
              add.reset()
              setUrl(value)
            }}
          />
        </Field>
        <Field label={text.label} help={text.labelHint}>
          <TextInput
            value={label}
            maxLength={32}
            autoComplete="off"
            placeholder={text.defaultLabel}
            onValue={setLabel}
          />
        </Field>
        <Button
          type="submit"
          icon={PlusIcon}
          loading={add.isPending}
          disabled={url.trim() === '' || dirty}
          title={dirty ? text.saveFirst : undefined}
        >
          {add.isPending ? text.adding : text.add}
        </Button>
      </form>
    </section>
  )
}

/** The channels of other sources that serve this one too, in order: how each stands, and a test. */
function Links({ id, channel }: { id: string; channel: LineupChannel }) {
  const { t } = useI18n()
  const toast = useToast()
  const text = t.lineup.links
  const titleId = useId()
  const key = [...queryKeys.lineup('shared', id), 'channel', channel.id, 'links']
  const links = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => fetchChannelLinks(id, channel.id, signal),
  })
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim())
  const [searching, setSearching] = useState(false)
  const candidates = useQuery({
    queryKey: [...key, 'candidates', query],
    queryFn: ({ signal }) => searchChannelLinks(id, channel.id, query, signal),
    enabled: searching,
  })
  const [tested, setTested] = useState<Record<string, string>>({})
  const show = (updated: ChannelLinks) => {
    queryClient.setQueryData(key, updated)
    invalidateLineup('shared', id)
  }
  const save = useMutation({
    mutationFn: (channels: string[]) => saveChannelLinks(id, channel.id, channels),
    onSuccess: (updated) => {
      show(updated)
      toast(text.saved)
    },
  })
  const reset = useMutation({
    mutationFn: () => resetChannelLinks(id, channel.id),
    onSuccess: (updated) => {
      show(updated)
      toast(text.resetDone)
    },
  })
  const test = useMutation({
    mutationFn: (member: ChannelLinkMember) => testChannelLink(id, channel.id, member.channelId),
    onSuccess: ({ failure }, member) => {
      setTested((current) => ({ ...current, [member.channelId]: failure }))
      void links.refetch()
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  if (links.isPending) return <SkeletonText className={pad} />
  if (links.isError) {
    return (
      <div className={pad}>
        <InlineError onRetry={() => void links.refetch()} retrying={links.isFetching}>
          {errorMessage(t, links.error)}
        </InlineError>
      </div>
    )
  }
  const members = links.data.members
  const ids = members.map((m) => m.channelId)
  const busy = save.isPending || reset.isPending
  const linked = members.length > 1
  const offered = candidates.data?.items.filter((c) => !ids.includes(c.channelId))

  function state(member: ChannelLinkMember) {
    if (!member.present) return <StatusPill tone="muted">{text.off}</StatusPill>
    if (member.heldUntil) {
      return (
        <>
          <StatusPill tone="danger">{text.heldBack}</StatusPill>{' '}
          <span className="text-micro text-ink-3">
            {text.until} <RelativeTime iso={member.heldUntil} />
          </span>
        </>
      )
    }
    if (member.noTuner) return <StatusPill tone="warn">{text.noTuner}</StatusPill>
    return <StatusPill tone="ok">{text.working}</StatusPill>
  }

  function result(member: ChannelLinkMember) {
    const failure = tested[member.channelId]
    if (failure === undefined) return null
    if (failure === '') {
      return <span className="basis-full pb-1.5 pl-8 text-micro text-ok">{text.testPlayed}</span>
    }
    const failures: Record<string, string> = { ...t.lineup.streams.failures, busy: text.noTuner }
    return (
      <span className="basis-full pb-1.5 pl-8 text-micro text-warn">
        {failures[failure] ?? failure}
      </span>
    )
  }

  return (
    <section aria-labelledby={titleId} className={cx(pad, 'space-y-3')}>
      <div>
        <h3 id={titleId} className="flex items-center gap-2 text-group text-ink">
          {text.title}
          {links.data.automatic && <Badge tone="accent">{text.automatic}</Badge>}
          {links.data.manual && <Badge>{text.manual}</Badge>}
        </h3>
        <p className="mt-1 text-small text-ink-2">{text.help}</p>
      </div>
      {linked ? (
        <ol className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
          {members.map((member, index) => (
            <li
              key={member.channelId}
              className="flex min-h-12 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 rounded-control bg-s1 py-1.5 pr-1.5 pl-3.5"
            >
              <span className="figures w-5 text-right text-small text-ink-3">{index + 1}</span>
              <div className="min-w-0 flex-1 basis-40">
                <p className="truncate text-body text-ink">
                  {member.name}
                  {member.channelId === channel.id && (
                    <span className="text-ink-3"> · {text.thisChannel}</span>
                  )}
                </p>
                <p className="truncate text-micro text-ink-3">
                  {member.sourceName}
                  {member.number !== '' && (
                    <>
                      {' · '}
                      <span className="figures">{member.number}</span>
                    </>
                  )}
                </p>
              </div>
              {state(member)}
              <span className="flex items-center">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={!member.present}
                  loading={test.isPending && test.variables?.channelId === member.channelId}
                  onClick={() => test.mutate(member)}
                >
                  {text.test}
                </Button>
                <MoveButtons
                  name={member.name}
                  index={index}
                  count={members.length}
                  disabled={busy}
                  onMove={(to) => {
                    const next = [...ids]
                    const [moved] = next.splice(index, 1)
                    next.splice(to, 0, moved)
                    save.mutate(next)
                  }}
                />
                {member.channelId !== channel.id && (
                  <IconButton
                    size="sm"
                    danger
                    icon={TrashIcon}
                    disabled={busy}
                    label={text.removeLabel(member.name)}
                    onClick={() => save.mutate(ids.filter((m) => m !== member.channelId))}
                  />
                )}
              </span>
              {result(member)}
            </li>
          ))}
        </ol>
      ) : (
        <p className="text-small text-ink-3">{text.none}</p>
      )}
      {(save.isError || reset.isError) && (
        <FieldError>{errorMessage(t, save.error ?? reset.error)}</FieldError>
      )}
      <div className="flex flex-wrap gap-2">
        {!searching && (
          <Button
            icon={LinkIcon}
            disabled={busy || members.length >= 10}
            title={members.length >= 10 ? text.full : undefined}
            onClick={() => setSearching(true)}
          >
            {text.add}
          </Button>
        )}
        {links.data.manual && (
          <Button
            variant="ghost"
            icon={ArrowCounterClockwiseIcon}
            loading={reset.isPending}
            disabled={busy}
            onClick={() => reset.mutate()}
          >
            {text.reset}
          </Button>
        )}
      </div>
      {searching && (
        <div className="space-y-2 pt-1">
          <Field label={text.search} help={text.searchHint}>
            <TextInput
              type="search"
              value={search}
              autoComplete="off"
              spellCheck={false}
              onValue={setSearch}
            />
          </Field>
          {candidates.isError && <FieldError>{errorMessage(t, candidates.error)}</FieldError>}
          {offered?.length === 0 && <p className="text-small text-ink-3">{text.noMatch}</p>}
          <ul className="grid grid-cols-[minmax(0,1fr)] gap-1">
            {offered?.map((candidate) => (
              <li
                key={candidate.channelId}
                className="flex min-w-0 items-center gap-2.5 rounded-control bg-s1 py-1 pr-1.5 pl-3.5"
              >
                <div className="min-w-0 flex-1">
                  <p className="truncate text-body text-ink">{candidate.name}</p>
                  <p className="truncate text-micro text-ink-3">
                    {[candidate.sourceName, candidate.number, candidate.guideId]
                      .filter((part) => part !== '')
                      .join(' · ')}
                  </p>
                </div>
                <IconButton
                  size="sm"
                  icon={PlusIcon}
                  disabled={busy || members.length >= 10}
                  label={text.addLabel(candidate.name, candidate.sourceName)}
                  onClick={() => save.mutate([...ids, candidate.channelId])}
                />
              </li>
            ))}
          </ul>
          <Button variant="ghost" size="sm" onClick={() => setSearching(false)}>
            {t.common.cancel}
          </Button>
        </div>
      )}
    </section>
  )
}

function Guide({ scope, id, channel }: { scope: Scope; id: string; channel: LineupChannel }) {
  const { t } = useI18n()
  const text = t.lineup.editor
  const titleId = useId()
  const [changed, setChanged] = useState<string | null>(null)
  const key = [...queryKeys.lineup(scope, id), 'channel', channel.id]
  return (
    <section aria-labelledby={titleId} className={cx(pad, 'space-y-3')}>
      <h3 id={titleId} className="text-group text-ink">
        {text.guideTitle}
      </h3>
      <dl className="grid gap-x-5 gap-y-1.5 text-body sm:grid-cols-[auto_minmax(0,1fr)]">
        <dt className="text-ink-2">{text.providerGuideId}</dt>
        <dd className="figures text-small break-all text-ink sm:self-center">
          {channel.guideId || '–'}
        </dd>
        <dt className="text-ink-2">{text.mappedTo}</dt>
        <dd>
          <MappingText mapping={channel.mapping} />
        </dd>
      </dl>
      <div className="flex flex-wrap items-center gap-2">
        <MappingControls
          scope={scope}
          target={iptvCatalog(id)}
          channelId={channel.id}
          channelName={channel.name}
          mapping={channel.mapping}
          onChanged={(item) => {
            setChanged(t.lineup.mapping.changed(channel.name, mappingWords(t, item)))
            queryClient.setQueryData<LineupChannel>(key, (old) =>
              old ? { ...old, mapping: item.mapping } : old,
            )
            invalidateLineup(scope, id)
          }}
        />
      </div>
      <p aria-live="polite" className="text-small text-ok empty:hidden">
        {changed}
      </p>
    </section>
  )
}
