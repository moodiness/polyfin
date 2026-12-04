import { EyeIcon, EyeSlashIcon, PlusIcon, StackIcon, TrashIcon } from '@phosphor-icons/react'
import { keepPreviousData, useMutation, useQuery, type UseQueryResult } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import {
  ApiError,
  createChannelGroup,
  deleteChannelGroup,
  fetchChannelGroup,
  fetchChannelGroups,
  orderChannelGroups,
  previewChannelGroup,
  queryClient,
  queryKeys,
  saveChannelGroup,
  setAutomaticLinks,
  setUngroupedChannels,
  showChannelGroupInApps,
  type ChannelGroup,
  type AutomaticLinks,
  type ChannelGroupDraft,
  type ChannelGroups as Groups,
  type GroupChannelOrder,
  type GroupRule,
  type GroupRuleField,
  type GroupPreview,
  type GroupRuleMatch,
} from '@/api'
import { PageLayout } from '@/app/PageLayout'
import { useDebounced, useNumber } from '@/features/iptv/shared'
import { errorMessage } from '@/format'
import { useI18n, type UpFrontMessages } from '@/i18n'
import {
  Badge,
  Block,
  Button,
  ButtonLink,
  Checkbox,
  ConfirmDialog,
  EmptyState,
  Field,
  FieldError,
  InlineError,
  MoveButtons,
  Row,
  RowList,
  SaveBar,
  Select,
  SettingRow,
  SkeletonRows,
  TextInput,
  useToast,
} from '@/ui'

/** The page of a channel group, `new` for one being made. */
function channelGroupPath(id: string): string {
  return `/live-tv/channel-groups/${id}`
}

const fields: GroupRuleField[] = ['name', 'group', 'guide', 'number', 'source']
const matches: GroupRuleMatch[] = ['contains', 'startsWith', 'equals', 'regex']
const orders: GroupChannelOrder[] = ['lineup', 'name', 'number']
/** The most rules a group has, as the server allows. */
const maxRules = 30

/** Settings rows, 6 px apart. */
const rows = 'grid grid-cols-[minmax(0,1fr)] gap-1.5'
/** The help under a block's title. */
const blockHelp = 'mb-3 max-w-measure text-small text-ink-2'

/**
 * The server's channel groups, on the Live TV page, in the order apps list them, each opening its
 * page, with whether apps list the channels no group holds.
 */
export function ChannelGroups() {
  const { t, language } = useI18n()
  const toast = useToast()
  const text = t.channelGroups
  const [announcement, setAnnouncement] = useState('')
  const groups = useQuery({
    queryKey: queryKeys.channelGroups,
    queryFn: ({ signal }) => fetchChannelGroups(signal),
  })
  const move = useMutation({
    mutationFn: async ({ from, to }: { from: number; to: number }) => {
      const items = [...(groups.data?.items ?? [])]
      const [moved] = items.splice(from, 1)
      items.splice(to, 0, moved)
      queryClient.setQueryData<Groups>(queryKeys.channelGroups, (current) =>
        current ? { ...current, items } : current,
      )
      await orderChannelGroups(items.map((g) => g.id))
      return { name: moved.name, to, count: items.length }
    },
    onSuccess: ({ name, to, count }) => setAnnouncement(t.common.moved(name, to + 1, count)),
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: queryKeys.channelGroups }),
  })
  const ungrouped = useMutation({
    mutationFn: (listed: boolean) => setUngroupedChannels(listed),
    onSuccess: (_, listed) => {
      queryClient.setQueryData<Groups>(queryKeys.channelGroups, (current) =>
        current ? { ...current, ungroupedListed: listed } : current,
      )
      toast(listed ? text.ungroupedListed : text.ungroupedLeftOut)
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  const automatic = useMutation({
    mutationFn: (mode: AutomaticLinks) => setAutomaticLinks(mode),
    onSuccess: (_, mode) => {
      queryClient.setQueryData<Groups>(queryKeys.channelGroups, (current) =>
        current ? { ...current, automaticLinks: mode } : current,
      )
      void queryClient.invalidateQueries({ queryKey: ['lineup'] })
      toast(text.linksSaved)
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  const add = (
    <ButtonLink to={channelGroupPath('new')} icon={PlusIcon} size="sm">
      {text.add}
    </ButtonLink>
  )
  let body
  if (groups.isPending) body = <SkeletonRows rows={2} label={text.loading} />
  else if (groups.isError)
    body = (
      <InlineError onRetry={() => void groups.refetch()} retrying={groups.isFetching}>
        {errorMessage(t, groups.error)}
      </InlineError>
    )
  else {
    const items = groups.data.items
    body = (
      <div className="flex flex-col gap-3">
        {items.length === 0 ? (
          <EmptyState icon={StackIcon} title={text.emptyTitle} action={add}>
            {text.empty}
          </EmptyState>
        ) : (
          <RowList aria-label={text.label}>
            {items.map((group, index) => {
              const parts = [
                text.channels(group.channels, group.channels.toLocaleString(language)),
                text.orders[group.order],
              ]
              if (group.firstNumber !== null) {
                parts.push(text.numberedFrom(group.firstNumber.toLocaleString(language)))
              }
              return (
                <Row
                  key={group.id}
                  leading={StackIcon}
                  to={channelGroupPath(group.id)}
                  title={group.name}
                  meta={parts.join(' · ')}
                  actions={
                    <MoveButtons
                      name={group.name}
                      index={index}
                      count={items.length}
                      disabled={move.isPending}
                      onMove={(to) => move.mutate({ from: index, to })}
                    />
                  }
                />
              )
            })}
          </RowList>
        )}
        <p aria-live="polite" className="sr-only">
          {announcement}
        </p>
        <SettingRow
          kind="switch"
          label={text.ungrouped}
          help={text.ungroupedHelp}
          checked={groups.data.ungroupedListed}
          disabled={ungrouped.isPending}
          onChange={(listed) => ungrouped.mutate(listed)}
        />
        <SettingRow
          kind="choice"
          label={text.links}
          help={text.linksHelp}
          value={groups.data.automaticLinks}
          options={(['off', 'group', 'all'] as const).map((mode) => ({
            value: mode,
            label: text.linkModes[mode],
          }))}
          disabled={automatic.isPending}
          onChange={(mode) => automatic.mutate(mode)}
        />
      </div>
    )
  }
  return (
    <Block
      title={text.title}
      count={groups.data?.items.length}
      aside={groups.data && groups.data.items.length > 0 ? add : undefined}
    >
      <p className={blockHelp}>{text.help}</p>
      {body}
    </Block>
  )
}

const emptyDraft: ChannelGroupDraft = {
  name: '',
  firstNumber: null,
  order: 'lineup',
  matchAll: false,
  rules: [],
}

const newRule: GroupRule = {
  field: 'name',
  match: 'contains',
  value: '',
  ignoreCase: true,
  exclude: false,
}

/** `/live-tv/channel-groups/:id`: makes or changes a channel group. */
export default function ChannelGroupRoute() {
  const { t } = useI18n()
  const { id = 'new' } = useParams()
  const isNew = id === 'new'
  const back = { to: '/live-tv', label: t.channelGroups.back }
  const group = useQuery({
    queryKey: queryKeys.channelGroup(id),
    queryFn: ({ signal }) => fetchChannelGroup(id, signal),
    enabled: !isNew,
  })
  if (!isNew && group.isError) {
    const missing = group.error instanceof ApiError && group.error.status === 404
    return (
      <PageLayout title={t.channelGroups.title} back={back}>
        {missing ? (
          <EmptyState
            icon={StackIcon}
            title={t.channelGroups.notFound}
            action={<ButtonLink to={back.to}>{back.label}</ButtonLink>}
          />
        ) : (
          <InlineError onRetry={() => void group.refetch()} retrying={group.isFetching}>
            {errorMessage(t, group.error)}
          </InlineError>
        )}
      </PageLayout>
    )
  }
  if (!isNew && group.isPending) {
    return (
      <PageLayout title={t.channelGroups.title} back={back}>
        <SkeletonRows rows={4} label={t.channelGroups.loading} />
      </PageLayout>
    )
  }
  return <Editor key={id} saved={isNew ? null : (group.data ?? null)} back={back} />
}

/** The fields of a saved group that its form changes. */
function draftOf(saved: ChannelGroup | null): ChannelGroupDraft {
  if (saved === null) return emptyDraft
  return {
    name: saved.name,
    firstNumber: saved.firstNumber,
    order: saved.order,
    matchAll: saved.matchAll,
    rules: saved.rules,
  }
}

/** How many of a group's settings differ from the saved ones. */
function countChanges(draft: ChannelGroupDraft, saved: ChannelGroupDraft): number {
  return [
    draft.name !== saved.name,
    draft.firstNumber !== saved.firstNumber,
    draft.order !== saved.order,
    draft.matchAll !== saved.matchAll,
    JSON.stringify(draft.rules) !== JSON.stringify(saved.rules),
  ].filter(Boolean).length
}

function Editor({
  saved,
  back,
}: {
  saved: ChannelGroup | null
  back: { to: string; label: string }
}) {
  const { t } = useI18n()
  const text = t.channelGroups
  const toast = useToast()
  const navigate = useNavigate()
  const [draft, setDraft] = useState<ChannelGroupDraft>(() => draftOf(saved))
  const [deleting, setDeleting] = useState(false)
  const change = (patch: Partial<ChannelGroupDraft>) => setDraft((d) => ({ ...d, ...patch }))
  const setRule = (index: number, patch: Partial<GroupRule>) =>
    change({ rules: draft.rules.map((r, i) => (i === index ? { ...r, ...patch } : r)) })
  const was = saved ? draftOf(saved) : null
  const changes = countChanges(draft, was ?? emptyDraft)

  const save = useMutation({
    mutationFn: () => (saved ? saveChannelGroup(saved.id, draft) : createChannelGroup(draft)),
    onSuccess: (group) => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.channelGroups })
      queryClient.setQueryData(queryKeys.channelGroup(group.id), group)
      toast(saved ? text.saved : text.created)
      if (!saved) void navigate(channelGroupPath(group.id), { replace: true })
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteChannelGroup(saved?.id ?? ''),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.channelGroups })
      toast(text.deleted)
      void navigate(back.to)
    },
  })
  const code = save.error instanceof ApiError ? save.error.code : null
  const nameError =
    code === 'invalid_group_name' || code === 'group_name_taken'
      ? errorMessage(t, save.error)
      : undefined
  const numberError = code === 'invalid_group_number' ? errorMessage(t, save.error) : undefined
  const generalError =
    save.isError && !nameError && !numberError ? errorMessage(t, save.error) : undefined

  // The preview follows the rules as they are typed, once each one has a value;
  // the name and the first number change nothing it matches.
  const matching = useMemo(
    () => ({ order: draft.order, matchAll: draft.matchAll, rules: draft.rules }),
    [draft.order, draft.matchAll, draft.rules],
  )
  const settled = useDebounced(matching, 400)
  const complete = settled.rules.length > 0 && settled.rules.every((r) => r.value.trim() !== '')
  const preview = useQuery({
    queryKey: queryKeys.groupPreview(settled),
    queryFn: ({ signal }) => previewChannelGroup(settled, signal),
    enabled: complete,
    placeholderData: keepPreviousData,
  })
  const ruleError = complete ? (preview.data?.ruleError ?? null) : null

  return (
    <PageLayout
      title={saved ? saved.name : text.newTitle}
      lede={text.lede}
      back={back}
      actions={
        saved && (
          <Button variant="danger" icon={TrashIcon} onClick={() => setDeleting(true)}>
            {text.delete}
          </Button>
        )
      }
    >
      <form
        onSubmit={(event) => {
          event.preventDefault()
          save.mutate()
        }}
        className="flex flex-col gap-block"
      >
        <div className={rows}>
          <SettingRow
            kind="text"
            label={text.name}
            value={draft.name}
            maxLength={64}
            onChange={(name) => change({ name })}
            saved={was?.name}
            error={nameError}
          />
          <SettingRow
            kind="number"
            label={text.firstNumber}
            help={text.firstNumberHelp}
            value={draft.firstNumber}
            min={1}
            max={99999}
            step={1}
            onChange={(firstNumber) => change({ firstNumber })}
            saved={was ? was.firstNumber : undefined}
            error={numberError}
          />
          <SettingRow
            kind="choice"
            label={text.order}
            value={draft.order}
            options={orders.map((order) => ({ value: order, label: text.orders[order] }))}
            onChange={(order) => change({ order })}
            saved={was?.order}
          />
        </div>

        <Block title={text.rules} count={draft.rules.length}>
          <p className={blockHelp}>{text.rulesHelp}</p>
          <div className={rows}>
            <SettingRow
              kind="choice"
              label={text.matchLabel}
              value={draft.matchAll ? 'all' : 'any'}
              options={[
                { value: 'any', label: text.matchAny },
                { value: 'all', label: text.matchAll },
              ]}
              onChange={(value) => change({ matchAll: value === 'all' })}
              saved={was ? (was.matchAll ? 'all' : 'any') : undefined}
            />
          </div>
          <div className="mt-5 flex flex-col gap-5">
            {draft.rules.map((rule, i) => (
              <fieldset key={i} className="min-w-0 rounded-row bg-s1 p-4 max-md:p-3.5">
                <legend className="sr-only">{text.rule(i + 1)}</legend>
                <div className="mb-2.5 flex items-center justify-between gap-3">
                  <p aria-hidden="true" className="text-group text-ink">
                    {text.rule(i + 1)}
                  </p>
                  {rule.exclude && <Badge tone="warn">{text.excluded}</Badge>}
                </div>
                <div className="grid grid-cols-[10rem_14rem_minmax(0,1fr)] items-start gap-2.5 max-lg:grid-cols-2 max-sm:grid-cols-1">
                  <Field label={text.field} className="min-w-0">
                    <Select
                      size="sm"
                      value={rule.field}
                      options={fields.map((field) => ({ value: field, label: text.fields[field] }))}
                      onValue={(field) => setRule(i, { field })}
                    />
                  </Field>
                  <Field label={text.match} className="min-w-0">
                    <Select
                      size="sm"
                      value={rule.match}
                      options={matches.map((match) => ({
                        value: match,
                        label: text.matches[match],
                      }))}
                      onValue={(match) => setRule(i, { match })}
                    />
                  </Field>
                  <Field
                    label={text.value}
                    className="min-w-0 max-lg:col-span-2 max-sm:col-span-1"
                    error={ruleError?.rule === i ? ruleErrorText(text, ruleError) : undefined}
                  >
                    <TextInput
                      size="sm"
                      value={rule.value}
                      maxLength={200}
                      autoComplete="off"
                      spellCheck={false}
                      mono={rule.match === 'regex'}
                      onValue={(value) => setRule(i, { value })}
                    />
                  </Field>
                </div>
                <div className="mt-2.5 flex flex-wrap items-center gap-x-5 gap-y-1">
                  <Checkbox
                    className="w-auto"
                    checked={rule.ignoreCase}
                    label={text.ignoreCase}
                    onChange={(ignoreCase) => setRule(i, { ignoreCase })}
                  />
                  <Checkbox
                    className="w-auto"
                    checked={rule.exclude}
                    label={text.exclude}
                    onChange={(exclude) => setRule(i, { exclude })}
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={TrashIcon}
                    className="ml-auto max-sm:ml-0"
                    onClick={() => change({ rules: draft.rules.filter((_, j) => j !== i) })}
                  >
                    {text.removeRule(i + 1)}
                  </Button>
                </div>
              </fieldset>
            ))}
            <div className="flex flex-wrap items-center gap-3">
              <Button
                icon={PlusIcon}
                disabled={draft.rules.length >= maxRules}
                onClick={() => change({ rules: [...draft.rules, newRule] })}
              >
                {text.addRule}
              </Button>
              {draft.rules.length >= maxRules && (
                <span className="text-small text-ink-3">{text.rulesMax}</span>
              )}
            </div>
          </div>
        </Block>

        <Preview
          complete={complete}
          empty={settled.rules.length === 0}
          preview={preview}
          ruleError={ruleError !== null}
        />

        {saved && <ShowInApps group={saved} disabled={changes > 0 || save.isPending} />}

        {/* A new group shows the dock from the start: Create is how it comes to be. */}
        <SaveBar
          dirty={!saved || changes > 0}
          saving={save.isPending}
          changes={!saved && changes === 0 ? undefined : changes}
          onDiscard={
            changes > 0
              ? () => {
                  setDraft(was ?? emptyDraft)
                  save.reset()
                }
              : undefined
          }
          error={generalError}
          saveLabel={saved ? undefined : text.create}
          note={saved ? undefined : text.notCreated}
        />
      </form>
      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => remove.mutate()}
        title={text.deleteTitle(saved?.name ?? '')}
        confirmLabel={text.delete}
        tone="danger"
        busy={remove.isPending}
        error={remove.isError ? errorMessage(t, remove.error) : undefined}
      >
        {text.deleteBody}
      </ConfirmDialog>
    </PageLayout>
  )
}

type Texts = UpFrontMessages['channelGroups']

/** Why a rule cannot be used, with the regular expression's own message. */
function ruleErrorText(text: Texts, error: { reason: string; message: string }): string {
  switch (error.reason) {
    case 'invalid_regex':
      return text.ruleErrors.regex(error.message)
    case 'invalid_rule_value':
      return text.ruleErrors.value
    default:
      return text.ruleErrors.other
  }
}

/** The channels a draft's rules match now: how many, and the first ones in the group's order. */
function Preview({
  complete,
  empty,
  preview,
  ruleError,
}: {
  complete: boolean
  empty: boolean
  preview: UseQueryResult<GroupPreview>
  ruleError: boolean
}) {
  const { t } = useI18n()
  const text = t.channelGroups
  const number = useNumber()
  let body
  if (!complete) {
    body = <p className="text-small text-ink-3">{empty ? text.previewNoRule : text.previewFill}</p>
  } else if (preview.isPending) {
    body = <SkeletonRows rows={3} label={text.previewLoading} />
  } else if (preview.isError) {
    body = (
      <InlineError onRetry={() => void preview.refetch()} retrying={preview.isFetching}>
        {errorMessage(t, preview.error)}
      </InlineError>
    )
  } else if (ruleError) {
    body = <p className="text-small text-ink-3">{text.previewRuleError}</p>
  } else {
    const data = preview.data
    body = (
      <div aria-busy={preview.isFetching} className="flex flex-col gap-3">
        <p className="figures text-lead text-ink">
          {data.count === 0 ? text.previewNone : text.previewCount(data.count, number(data.count))}
        </p>
        {data.partial && <p className="text-small text-ink-3">{text.previewPartial}</p>}
        {data.channels.length > 0 && (
          <RowList compact aria-label={text.preview}>
            {data.channels.map((channel, i) => (
              <Row
                key={`${channel.sourceId}-${i}`}
                leading={
                  <span className="figures w-12 shrink-0 text-right text-small text-ink-3">
                    {channel.number || '·'}
                  </span>
                }
                title={channel.name}
                titleAside={channel.hidden && <Badge>{text.hiddenFromApps}</Badge>}
                meta={[channel.sourceName, channel.category].filter(Boolean).join(' · ')}
              />
            ))}
          </RowList>
        )}
      </div>
    )
  }
  return (
    <Block title={text.preview}>
      <p className={blockHelp}>{text.previewHelp}</p>
      <div aria-live="polite">{body}</div>
    </Block>
  )
}

/** Turns Show in apps on or off for every channel a saved group holds, after counting them. */
function ShowInApps({ group, disabled }: { group: ChannelGroup; disabled: boolean }) {
  const { t } = useI18n()
  const text = t.channelGroups
  const toast = useToast()
  const number = useNumber()
  const [asked, setAsked] = useState<{ show: boolean; matched: number } | null>(null)
  const count = useMutation({
    mutationFn: (show: boolean) => showChannelGroupInApps(group.id, show, true),
    onSuccess: (result, show) => setAsked({ show, matched: result.matched }),
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  const apply = useMutation({
    mutationFn: (show: boolean) => showChannelGroupInApps(group.id, show, false),
    onSuccess: (result) => {
      setAsked(null)
      toast(text.showDone(result.changed, number(result.changed)))
      // The channels of every server source may have changed.
      void queryClient.invalidateQueries({ queryKey: ['lineup', 'shared'] })
      void queryClient.invalidateQueries({ queryKey: queryKeys.scope('shared') })
      void queryClient.invalidateQueries({ queryKey: queryKeys.sources })
    },
  })
  return (
    <Block title={text.showInApps}>
      <div className="flex flex-wrap items-center justify-between gap-x-5 gap-y-2.5 rounded-row bg-s1 py-3 pr-3 pl-4 max-md:pl-3.5">
        <div className="max-w-measure min-w-0 flex-[1_1_20rem] text-small text-ink-2">
          <p>{text.showInAppsHelp}</p>
          {disabled && <p className="mt-1 text-ink-3">{text.saveFirst}</p>}
        </div>
        <div className="flex flex-wrap gap-2 max-md:w-full">
          <Button
            icon={EyeIcon}
            loading={count.isPending && count.variables === true}
            disabled={disabled || count.isPending}
            onClick={() => count.mutate(true)}
          >
            {text.showAll}
          </Button>
          <Button
            icon={EyeSlashIcon}
            loading={count.isPending && count.variables === false}
            disabled={disabled || count.isPending}
            onClick={() => count.mutate(false)}
          >
            {text.hideAll}
          </Button>
        </div>
      </div>
      <ConfirmDialog
        open={asked !== null}
        onClose={() => {
          setAsked(null)
          apply.reset()
        }}
        onConfirm={() => asked && apply.mutate(asked.show)}
        title={
          asked?.show
            ? text.showTitle(asked.matched, number(asked.matched))
            : text.hideTitle(asked?.matched ?? 0, number(asked?.matched ?? 0))
        }
        confirmLabel={asked?.show ? text.showAll : text.hideAll}
        tone="primary"
        busy={apply.isPending}
        error={apply.isError ? errorMessage(t, apply.error) : undefined}
      >
        {asked?.show ? text.showBody : text.hideBody}
      </ConfirmDialog>
      {count.isError && <FieldError>{errorMessage(t, count.error)}</FieldError>}
    </Block>
  )
}
