import {
  ArrowLeftIcon,
  FilmReelIcon,
  ListNumbersIcon,
  PlusIcon,
  UploadSimpleIcon,
  WarningIcon,
} from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useId, useMemo, useRef, useState, type FormEvent } from 'react'
import {
  ApiError,
  createPrerollRule,
  deletePrerollClip,
  deletePrerollRule,
  fetchGroups,
  fetchPrerolls,
  fetchUsers,
  orderPrerollRules,
  queryClient,
  queryKeys,
  renamePrerollClip,
  testPrerolls,
  updatePrerollRule,
  uploadPrerollClip,
  type AccountTitle,
  type GroupSummary,
  type PrerollBefore,
  type PrerollClip,
  type PrerollRule,
  type PrerollRuleDraft,
  type Prerolls,
  type User,
} from '@/api'
import { useSessionUser } from '@/app/session'
import TitleFinder from '@/features/versions/TitleFinder'
import { dateTime, errorMessage, formatBytes, formatClock, formatEpisode } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import {
  Badge,
  Button,
  Checkbox,
  ConfirmDialog,
  EmptyState,
  Field,
  InlineError,
  Modal,
  MoveButtons,
  Notice,
  NumberInput,
  ProgressBar,
  Row,
  RowList,
  Segmented,
  Select,
  SkeletonRows,
  Switch,
  TextInput,
  useToast,
} from '@/ui'
import { audienceNames } from './audience'
import { keptAudience } from './prerollAudience'
import WordList from './WordList'

/** The longest name of a clip or a rule, in characters, as the server checks it. */
const maxName = 100

/** The most clips a rule plays before one title, and the longest it waits for a user, in hours. */
const maxPerPlay = 3
const maxEveryHours = 8760

/** What the server answered, in the words of the pre-rolls when it is theirs. */
function prerollError(t: Messages, error: unknown): string {
  const errors = t.settings.prerolls.errors
  if (error instanceof ApiError && Object.hasOwn(errors, error.code)) {
    return errors[error.code as keyof typeof errors]
  }
  return errorMessage(t, error)
}

/** The rules and clips, which every part of the section reads. */
function usePrerolls() {
  return useQuery({ queryKey: queryKeys.prerolls, queryFn: ({ signal }) => fetchPrerolls(signal) })
}

/** A day of every year, `MM-DD`, as the reader's language writes it: "20 Dec". */
function dayText(day: string, language: string): string {
  const [month, date] = day.split('-').map(Number)
  return new Intl.DateTimeFormat(language, { day: 'numeric', month: 'short' }).format(
    new Date(2024, month - 1, date),
  )
}

/** The page's heading of a part, with its help. */
function PartHead({ title, help }: { title: string; help: string }) {
  return (
    <div>
      <h3 className="text-h3 text-ink max-md:text-group">{title}</h3>
      <p className="mt-1 max-w-measure text-small text-ink-2">{help}</p>
    </div>
  )
}

/**
 * Settings › Pre-rolls › Clips: the videos uploaded, each with its length, size, how many rules
 * play it and whether its file is missing, with Rename and Delete; and the upload of another, with
 * its progress.
 */
export function PrerollClips() {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const prerolls = usePrerolls()
  const head = (
    <PartHead
      title={text.clipsTitle}
      help={text.clipsHelp(
        formatBytes(prerolls.data?.maxClipBytes ?? 500 * 1024 * 1024, language),
        (prerolls.data?.extensions ?? []).join(' '),
      )}
    />
  )
  if (prerolls.isPending) {
    return (
      <div className="flex flex-col gap-4">
        {head}
        <SkeletonRows rows={2} label={t.common.loading} />
      </div>
    )
  }
  if (prerolls.isError) {
    return (
      <div className="flex flex-col gap-4">
        {head}
        <InlineError onRetry={() => void prerolls.refetch()} retrying={prerolls.isFetching}>
          {errorMessage(t, prerolls.error)}
        </InlineError>
      </div>
    )
  }
  const clips = prerolls.data.clips
  return (
    <div className="flex flex-col gap-4" data-testid="preroll-clips">
      {head}
      {clips.length === 0 ? (
        <EmptyState icon={FilmReelIcon} title={text.clipsEmpty}>
          {text.clipsEmptyHint}
        </EmptyState>
      ) : (
        <RowList variant="plain" aria-label={text.clipsTitle}>
          {clips.map((clip) => (
            <ClipEntry key={clip.id} clip={clip} />
          ))}
        </RowList>
      )}
      <ClipUpload prerolls={prerolls.data} />
    </div>
  )
}

/** A clip of the list: its name, length, size and rules, Rename and Delete. */
function ClipEntry({ clip }: { clip: PrerollClip }) {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const [renaming, setRenaming] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const remove = useMutation({
    mutationFn: () => deletePrerollClip(clip.id),
    onSuccess: () => {
      setConfirming(false)
      toast(text.clipDeleted(clip.name))
      void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls })
    },
  })
  return (
    <Row
      leading={
        <span
          aria-hidden="true"
          className="grid size-10 shrink-0 place-items-center rounded-full bg-s2 text-ink-2"
        >
          <FilmReelIcon size={22} />
        </span>
      }
      title={clip.name}
      titleAside={
        clip.missing ? (
          <Badge tone="danger">
            <WarningIcon size={14} aria-hidden="true" className="mr-1 inline" />
            {text.missing}
          </Badge>
        ) : undefined
      }
      meta={
        <span className="min-w-0 break-words">
          {[
            formatClock(clip.runtime),
            formatBytes(clip.size, language),
            text.usedBy(clip.rules),
            ...(clip.missing ? [text.missingHelp] : []),
          ].join(' · ')}
        </span>
      }
      trailing={
        <div className="flex flex-wrap items-center justify-end gap-2 max-md:gap-1">
          <Button variant="ghost" size="sm" onClick={() => setRenaming(true)}>
            {text.rename}
          </Button>
          <Button variant="ghost" size="sm" onClick={() => setConfirming(true)}>
            {text.delete}
          </Button>
          <ConfirmDialog
            open={confirming}
            onClose={() => {
              setConfirming(false)
              remove.reset()
            }}
            onConfirm={() => remove.mutate()}
            title={text.clipDeleteTitle(clip.name)}
            confirmLabel={text.delete}
            tone="danger"
            busy={remove.isPending}
            error={remove.isError ? prerollError(t, remove.error) : undefined}
          >
            {text.clipDeleteBody(clip.rules)}
          </ConfirmDialog>
          {renaming && <RenameModal clip={clip} onClose={() => setRenaming(false)} />}
        </div>
      }
    />
  )
}

function RenameModal({ clip, onClose }: { clip: PrerollClip; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const formId = useId()
  const [name, setName] = useState(clip.name)
  const rename = useMutation({
    mutationFn: () => renamePrerollClip(clip.id, name.trim()),
    onSuccess: (saved) => {
      toast(text.renamed(saved.name))
      void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls })
      onClose()
    },
  })
  function submit(event: FormEvent) {
    event.preventDefault()
    event.stopPropagation()
    if (name.trim() !== '') rename.mutate()
  }
  return (
    <Modal
      open
      onClose={onClose}
      title={text.renameTitle(clip.name)}
      width={480}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button
            variant="primary"
            type="submit"
            form={formId}
            loading={rename.isPending}
            disabled={name.trim() === ''}
          >
            {t.common.save}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} noValidate className="space-y-4 p-5">
        <Field label={text.name}>
          <TextInput
            value={name}
            onValue={(value) => {
              rename.reset()
              setName(value)
            }}
            maxLength={maxName}
            autoComplete="off"
            autoFocus
          />
        </Field>
        {rename.isError && <Notice tone="danger">{prerollError(t, rename.error)}</Notice>}
      </form>
    </Modal>
  )
}

/**
 * Upload a clip: a file picked is checked for its size and type, then sent with its progress,
 * which Cancel stops. A refusal says why, under the button.
 */
function ClipUpload({ prerolls }: { prerolls: Prerolls }) {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const input = useRef<HTMLInputElement>(null)
  const [sending, setSending] = useState<{ name: string; sent: number } | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const abort = useRef<AbortController | null>(null)

  async function send(file: File) {
    setProblem(null)
    const extension = file.name.includes('.')
      ? file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
      : ''
    if (!prerolls.extensions.includes(extension)) {
      setProblem(text.wrongType(file.name, prerolls.extensions.join(' ')))
      return
    }
    if (file.size > prerolls.maxClipBytes) {
      setProblem(text.tooLarge(file.name, formatBytes(prerolls.maxClipBytes, language)))
      return
    }
    const controller = new AbortController()
    abort.current = controller
    setSending({ name: file.name, sent: 0 })
    try {
      const clip = await uploadPrerollClip(
        file,
        (sent) => setSending({ name: file.name, sent }),
        controller.signal,
      )
      toast(text.uploaded(clip.name), { tone: 'ok' })
      void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls })
    } catch (error) {
      if (!controller.signal.aborted) setProblem(`${file.name}: ${prerollError(t, error)}`)
    } finally {
      abort.current = null
      setSending(null)
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <input
        ref={input}
        type="file"
        hidden
        accept={['video/*', ...prerolls.extensions].join(',')}
        onChange={(event) => {
          const file = event.target.files?.[0]
          event.target.value = ''
          if (file !== undefined) void send(file)
        }}
      />
      {sending === null ? (
        <div>
          <Button icon={UploadSimpleIcon} onClick={() => input.current?.click()}>
            {text.upload}
          </Button>
        </div>
      ) : (
        <div className="flex max-w-[33.25rem] flex-col gap-2" aria-live="polite">
          <ProgressBar
            value={sending.sent}
            label={text.uploading(sending.name)}
            valueText={text.uploadedShare(Math.round(sending.sent * 100))}
          />
          <div className="flex items-center justify-between gap-3">
            <p className="min-w-0 truncate text-small text-ink-2">
              {sending.sent < 1 ? text.uploading(sending.name) : text.checking(sending.name)}
            </p>
            <Button variant="ghost" size="sm" onClick={() => abort.current?.abort()}>
              {t.common.cancel}
            </Button>
          </div>
        </div>
      )}
      {problem !== null && <Notice tone="danger">{problem}</Notice>}
    </div>
  )
}

/** What a rule does, in a line: its titles, conditions, clips and how often it plays. */
function ruleSummary(
  t: Messages,
  language: string,
  rule: PrerollRule,
  userNames: ReturnType<typeof audienceNames>,
  groupNames: ReturnType<typeof audienceNames>,
): string {
  const text = t.settings.prerolls
  return [
    text.befores[rule.before],
    ...(rule.genres.length > 0 ? [text.genresSummary(rule.genres.join(', '))] : []),
    ...(rule.ratings.length > 0 ? [text.ratingsSummary(rule.ratings.join(', '))] : []),
    rule.from !== null && rule.to !== null
      ? text.daysSummary(dayText(rule.from, language), dayText(rule.to, language))
      : text.allYear,
    rule.users.length + rule.groups.length > 0
      ? text.audienceSummary(
          [...groupNames(rule.groups, text.someone), ...userNames(rule.users, text.someone)].join(
            ', ',
          ),
        )
      : text.everyone,
    text.clipsSummary(Math.min(rule.perPlay, rule.clips.length), rule.clips.length, rule.shuffle),
    rule.everyHours > 0 ? text.everySummary(rule.everyHours) : text.everyPlay,
  ].join(' · ')
}

/**
 * Settings › Pre-rolls › Rules: the rules in their order, the first that plays for a play giving
 * its clips, each with Move, Edit and Delete; and Add a rule, once there is a clip.
 */
export function PrerollRules() {
  const { t } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const prerolls = usePrerolls()
  const users = useQuery({ queryKey: queryKeys.users, queryFn: ({ signal }) => fetchUsers(signal) })
  const groups = useQuery({
    queryKey: queryKeys.groups,
    queryFn: ({ signal }) => fetchGroups(signal),
  })
  const userNames = useMemo(() => audienceNames(users.data), [users.data])
  const groupNames = useMemo(() => audienceNames(groups.data), [groups.data])
  const [editing, setEditing] = useState<PrerollRule | 'new' | null>(null)
  const order = useMutation({
    mutationFn: orderPrerollRules,
    onSettled: () => void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls }),
    onError: (error) => toast(prerollError(t, error), { tone: 'danger' }),
  })
  const head = <PartHead title={text.rulesTitle} help={text.rulesHelp} />
  if (prerolls.isPending) {
    return (
      <div className="flex flex-col gap-4">
        {head}
        <SkeletonRows rows={2} label={t.common.loading} />
      </div>
    )
  }
  if (prerolls.isError) {
    return (
      <div className="flex flex-col gap-4">
        {head}
        <InlineError onRetry={() => void prerolls.refetch()} retrying={prerolls.isFetching}>
          {errorMessage(t, prerolls.error)}
        </InlineError>
      </div>
    )
  }
  const { rules, clips } = prerolls.data
  const move = (from: number, to: number) => {
    const reordered = [...rules]
    const [moved] = reordered.splice(from, 1)
    reordered.splice(to, 0, moved)
    // The list moves at once; the server's order comes back after.
    queryClient.setQueryData<Prerolls>(queryKeys.prerolls, {
      ...prerolls.data,
      rules: reordered,
    })
    order.mutate(reordered.map((rule) => rule.id))
  }
  return (
    <div className="flex flex-col gap-4" data-testid="preroll-rules">
      {head}
      {rules.length === 0 ? (
        <EmptyState icon={ListNumbersIcon} title={text.rulesEmpty}>
          {clips.length === 0 ? text.rulesEmptyNoClip : text.rulesEmptyHint}
        </EmptyState>
      ) : (
        <RowList variant="plain" aria-label={text.rulesTitle}>
          {rules.map((rule, index) => (
            <RuleEntry
              key={rule.id}
              rule={rule}
              index={index}
              count={rules.length}
              moving={order.isPending}
              onMove={(to) => move(index, to)}
              userNames={userNames}
              groupNames={groupNames}
              onEdit={() => setEditing(rule)}
            />
          ))}
        </RowList>
      )}
      <div>
        <Button icon={PlusIcon} onClick={() => setEditing('new')} disabled={clips.length === 0}>
          {text.addRule}
        </Button>
      </div>
      {editing !== null && (
        <RuleModal
          rule={editing === 'new' ? null : editing}
          clips={clips}
          users={users.data}
          groups={groups.data}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  )
}

function RuleEntry({
  rule,
  index,
  count,
  moving,
  onMove,
  userNames,
  groupNames,
  onEdit,
}: {
  rule: PrerollRule
  index: number
  count: number
  moving: boolean
  onMove: (to: number) => void
  userNames: ReturnType<typeof audienceNames>
  groupNames: ReturnType<typeof audienceNames>
  onEdit: () => void
}) {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const remove = useMutation({
    mutationFn: () => deletePrerollRule(rule.id),
    onSuccess: () => {
      setConfirming(false)
      toast(text.ruleDeleted(rule.name))
      void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls })
    },
  })
  return (
    <Row
      leading={
        <span
          aria-hidden="true"
          className="figures grid size-10 shrink-0 place-items-center rounded-full bg-s2 text-control font-medium text-ink-2"
        >
          {index + 1}
        </span>
      }
      title={rule.name}
      titleAside={!rule.enabled ? <Badge>{text.ruleOff}</Badge> : undefined}
      meta={
        <span className="min-w-0 break-words">
          {ruleSummary(t, language, rule, userNames, groupNames)}
        </span>
      }
      trailing={
        <div className="flex flex-wrap items-center justify-end gap-2 max-md:gap-1">
          <Button variant="ghost" size="sm" onClick={onEdit}>
            {text.edit}
          </Button>
          <Button variant="ghost" size="sm" onClick={() => setConfirming(true)}>
            {text.delete}
          </Button>
          <MoveButtons
            name={rule.name}
            index={index}
            count={count}
            disabled={moving}
            onMove={onMove}
          />
          <ConfirmDialog
            open={confirming}
            onClose={() => {
              setConfirming(false)
              remove.reset()
            }}
            onConfirm={() => remove.mutate()}
            title={text.ruleDeleteTitle(rule.name)}
            confirmLabel={text.delete}
            tone="danger"
            busy={remove.isPending}
            error={remove.isError ? prerollError(t, remove.error) : undefined}
          >
            {text.ruleDeleteBody}
          </ConfirmDialog>
        </div>
      }
    />
  )
}

/** A day of every year as two fields: its month and its date. */
function DayField({
  label,
  value,
  onValue,
}: {
  label: string
  value: { month: number; date: number }
  onValue: (value: { month: number; date: number }) => void
}) {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const months = Array.from({ length: 12 }, (_, month) => ({
    value: month + 1,
    label: new Intl.DateTimeFormat(language, { month: 'long' }).format(new Date(2024, month, 1)),
  }))
  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1.5 text-control font-medium text-ink">{label}</legend>
      <div className="flex gap-2">
        <NumberInput
          aria-label={text.date(label)}
          value={value.date}
          min={1}
          max={31}
          step={1}
          size="sm"
          className="w-20"
          onValue={(date) => onValue({ ...value, date: Math.trunc(date ?? 1) })}
        />
        <Select
          aria-label={text.month(label)}
          value={value.month}
          options={months}
          size="sm"
          className="w-40"
          onValue={(month) => onValue({ ...value, month })}
        />
      </div>
    </fieldset>
  )
}

const pad = (n: number) => String(n).padStart(2, '0')
const dayOf = (text: string | null, fallback: { month: number; date: number }) => {
  if (text === null) return fallback
  const [month, date] = text.split('-').map(Number)
  return { month, date }
}
const validDay = ({ month, date }: { month: number; date: number }) =>
  date >= 1 && date <= new Date(2024, month, 0).getDate()

/** The editor of a rule, new or saved, with every condition. */
function RuleModal({
  rule,
  clips,
  users,
  groups,
  onClose,
}: {
  rule: PrerollRule | null
  clips: PrerollClip[]
  users: User[] | undefined
  groups: GroupSummary[] | undefined
  onClose: () => void
}) {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const toast = useToast()
  const formId = useId()
  const [name, setName] = useState(rule?.name ?? '')
  const [enabled, setEnabled] = useState(rule?.enabled ?? true)
  const [before, setBefore] = useState<PrerollBefore>(rule?.before ?? 'both')
  const [genres, setGenres] = useState(rule?.genres ?? [])
  const [ratings, setRatings] = useState(rule?.ratings ?? [])
  const [someDays, setSomeDays] = useState(rule?.from != null)
  const [from, setFrom] = useState(dayOf(rule?.from ?? null, { month: 12, date: 1 }))
  const [to, setTo] = useState(dayOf(rule?.to ?? null, { month: 12, date: 31 }))
  const [someone, setSomeone] = useState((rule?.users.length ?? 0) + (rule?.groups.length ?? 0) > 0)
  const [chosenUsers, setChosenUsers] = useState(rule?.users ?? [])
  const [chosenGroups, setChosenGroups] = useState(rule?.groups ?? [])
  const [chosenClips, setChosenClips] = useState(rule?.clips ?? [])
  const [perPlay, setPerPlay] = useState(rule?.perPlay ?? 1)
  const [shuffle, setShuffle] = useState(rule?.shuffle ?? true)
  const [waits, setWaits] = useState((rule?.everyHours ?? 0) > 0)
  const [everyHours, setEveryHours] = useState<number | null>(
    rule !== null && rule.everyHours > 0 ? rule.everyHours : 24,
  )
  const [tried, setTried] = useState(false)
  const save = useMutation({
    mutationFn: (draft: PrerollRuleDraft) =>
      rule === null ? createPrerollRule(draft) : updatePrerollRule(rule.id, draft),
    onSuccess: (saved) => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.prerolls })
      toast(text.ruleSaved(saved.name))
      onClose()
    },
  })

  const noName = name.trim() === ''
  const badDays = someDays && (!validDay(from) || !validDay(to))
  const keptUsers = useMemo(() => keptAudience(chosenUsers, users), [chosenUsers, users])
  const keptGroups = useMemo(() => keptAudience(chosenGroups, groups), [chosenGroups, groups])
  const selectedUsers = new Set(keptUsers)
  const selectedGroups = new Set(keptGroups)
  const selectedClips = new Set(chosenClips)
  const noAudience = someone && keptUsers.length + keptGroups.length === 0
  const noClip = chosenClips.length === 0
  const badHours = waits && (everyHours === null || everyHours < 1 || everyHours > maxEveryHours)
  const invalid = noName || badDays || noAudience || noClip || badHours

  function submit(event: FormEvent) {
    event.preventDefault()
    // Modal renders into the body, but its submit still reaches the
    // section's form through the component tree.
    event.stopPropagation()
    setTried(true)
    if (invalid) return
    save.mutate({
      name: name.trim(),
      enabled,
      before,
      genres,
      ratings,
      from: someDays ? `${pad(from.month)}-${pad(from.date)}` : null,
      to: someDays ? `${pad(to.month)}-${pad(to.date)}` : null,
      users: someone ? keptUsers : [],
      groups: someone ? keptGroups : [],
      // In the order of the list, which plays them in turn.
      clips: clips.filter((clip) => selectedClips.has(clip.id)).map((clip) => clip.id),
      perPlay,
      shuffle,
      everyHours: waits ? (everyHours ?? 0) : 0,
    })
  }
  const toggle = (list: string[], id: string, on: boolean) =>
    on ? [...list, id] : list.filter((one) => one !== id)

  return (
    <Modal
      open
      onClose={onClose}
      title={rule === null ? text.addRuleTitle : text.editRuleTitle(rule.name)}
      width={640}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button variant="primary" type="submit" form={formId} loading={save.isPending}>
            {rule === null ? text.create : t.common.save}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        onSubmit={submit}
        noValidate
        className="space-y-5 p-5"
        data-testid="preroll-rule-form"
        onChange={() => save.reset()}
      >
        <div className="flex flex-wrap items-end gap-4">
          <Field
            label={text.name}
            error={tried && noName ? text.noName : undefined}
            className="min-w-0 flex-1"
          >
            <TextInput
              value={name}
              onValue={setName}
              maxLength={maxName}
              placeholder={text.namePlaceholder}
              autoComplete="off"
            />
          </Field>
          <Switch checked={enabled} onChange={setEnabled} label={text.enabled} className="mb-2" />
        </div>
        <Field label={text.before}>
          <Segmented
            label={text.before}
            value={before}
            options={(['movies', 'episodes', 'both'] as const).map((value) => ({
              value,
              label: text.befores[value],
            }))}
            onChange={setBefore}
          />
        </Field>
        <div className="grid grid-cols-2 gap-4 max-sm:grid-cols-1">
          <Field label={text.genres} help={text.genresHelp}>
            <WordList value={genres} onValue={setGenres} />
          </Field>
          <Field label={text.ratings} help={text.ratingsHelp}>
            <WordList value={ratings} onValue={setRatings} />
          </Field>
        </div>
        <fieldset className="space-y-3">
          <legend className="text-control font-medium text-ink">{text.days}</legend>
          <Segmented
            label={text.days}
            value={someDays ? 'some' : 'all'}
            options={[
              { value: 'all', label: text.allYear },
              { value: 'some', label: text.someDays },
            ]}
            onChange={(value) => setSomeDays(value === 'some')}
          />
          {someDays && (
            <>
              <div className="flex flex-wrap gap-6">
                <DayField label={text.from} value={from} onValue={setFrom} />
                <DayField label={text.to} value={to} onValue={setTo} />
              </div>
              <p className="max-w-measure text-small text-ink-3">
                {badDays
                  ? text.badDays
                  : text.daysHelp(
                      dayText(`${pad(from.month)}-${pad(from.date)}`, language),
                      dayText(`${pad(to.month)}-${pad(to.date)}`, language),
                    )}
              </p>
            </>
          )}
        </fieldset>
        <fieldset className="space-y-3">
          <legend className="text-control font-medium text-ink">{text.audience}</legend>
          <Segmented
            label={text.audience}
            value={someone ? 'some' : 'all'}
            options={[
              { value: 'all', label: text.everyone },
              { value: 'some', label: text.someone },
            ]}
            onChange={(value) => setSomeone(value === 'some')}
          />
          {someone && (
            <>
              {(groups ?? []).length > 0 && (
                <div>
                  <p className="mb-1 text-small font-semibold text-ink-2">{text.groups}</p>
                  <div className="grid grid-cols-2 gap-x-4 max-sm:grid-cols-1">
                    {(groups ?? []).map((group) => (
                      <Checkbox
                        key={group.id}
                        label={group.name}
                        checked={selectedGroups.has(group.id)}
                        onChange={(on) => setChosenGroups(toggle(chosenGroups, group.id, on))}
                      />
                    ))}
                  </div>
                </div>
              )}
              <div>
                <p className="mb-1 text-small font-semibold text-ink-2">{text.users}</p>
                <div className="grid max-h-56 grid-cols-2 gap-x-4 overflow-y-auto max-sm:grid-cols-1">
                  {(users ?? []).map((user) => (
                    <Checkbox
                      key={user.id}
                      label={user.name}
                      checked={selectedUsers.has(user.id)}
                      onChange={(on) => setChosenUsers(toggle(chosenUsers, user.id, on))}
                    />
                  ))}
                </div>
              </div>
              {tried && noAudience && <p className="text-small text-danger">{text.noAudience}</p>}
            </>
          )}
        </fieldset>
        <fieldset className="space-y-3">
          <legend className="text-control font-medium text-ink">{text.clips}</legend>
          <p className="max-w-measure text-small text-ink-3">{text.clipsPickHelp}</p>
          <div className="grid max-h-56 grid-cols-2 gap-x-4 overflow-y-auto max-sm:grid-cols-1">
            {clips.map((clip) => (
              <Checkbox
                key={clip.id}
                label={clip.name}
                help={clip.missing ? text.missing : formatClock(clip.runtime)}
                checked={selectedClips.has(clip.id)}
                onChange={(on) => setChosenClips(toggle(chosenClips, clip.id, on))}
              />
            ))}
          </div>
          {tried && noClip && <p className="text-small text-danger">{text.noClip}</p>}
          <div className="flex flex-wrap gap-6">
            <Field label={text.perPlay}>
              <Segmented
                label={text.perPlay}
                value={String(perPlay)}
                options={Array.from({ length: maxPerPlay }, (_, i) => ({
                  value: String(i + 1),
                  label: String(i + 1),
                }))}
                onChange={(value) => setPerPlay(Number(value))}
              />
            </Field>
            <Field label={text.order}>
              <Segmented
                label={text.order}
                value={shuffle ? 'shuffle' : 'turn'}
                options={[
                  { value: 'shuffle', label: text.shuffled },
                  { value: 'turn', label: text.inTurn },
                ]}
                onChange={(value) => setShuffle(value === 'shuffle')}
              />
            </Field>
          </div>
        </fieldset>
        <fieldset className="space-y-3">
          <legend className="text-control font-medium text-ink">{text.often}</legend>
          <Segmented
            label={text.often}
            value={waits ? 'wait' : 'every'}
            options={[
              { value: 'every', label: text.everyPlay },
              { value: 'wait', label: text.onceEvery },
            ]}
            onChange={(value) => setWaits(value === 'wait')}
          />
          {waits && (
            <Field
              label={text.hours}
              help={text.hoursHelp(maxEveryHours)}
              error={tried && badHours ? text.badHours(maxEveryHours) : undefined}
            >
              <NumberInput
                value={everyHours}
                onValue={(value) => setEveryHours(value === null ? null : Math.trunc(value))}
                min={1}
                max={maxEveryHours}
                step={1}
                suffix={text.hoursSuffix}
              />
            </Field>
          )}
        </fieldset>
        {save.isError && <Notice tone="danger">{prerollError(t, save.error)}</Notice>}
      </form>
    </Modal>
  )
}

/** Today in the browser's time zone, `YYYY-MM-DD`. */
function today(): string {
  const now = new Date()
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

/**
 * Settings › Pre-rolls › Test: a movie or an episode, a user and a day, and what would play before
 * the title for them that day, with each rule's verdict, changing nothing.
 */
export function PrerollTestPanel() {
  const { t, language } = useI18n()
  const text = t.settings.prerolls
  const me = useSessionUser()
  const prerolls = usePrerolls()
  const users = useQuery({ queryKey: queryKeys.users, queryFn: ({ signal }) => fetchUsers(signal) })
  const [user, setUser] = useState('')
  const [date, setDate] = useState(today)
  const [title, setTitle] = useState<AccountTitle | null>(null)
  const answer = useQuery({
    queryKey: ['prerolls', 'test', title?.id ?? '', user, date] as const,
    queryFn: () => testPrerolls(title!.id, user, date),
    enabled: title !== null && date !== '',
    staleTime: 0,
    gcTime: 0,
  })
  const ruleName = (id: string) =>
    prerolls.data?.rules.find((rule) => rule.id === id)?.name ?? text.someone
  const titleName =
    title === null
      ? ''
      : title.kind === 'episode'
        ? `${title.seriesName} · ${formatEpisode(title.season, title.episode)} · ${title.name}`
        : title.name

  return (
    <div className="flex flex-col gap-4" data-testid="preroll-test">
      <PartHead title={text.testTitle} help={text.testHelp} />
      <div className="flex flex-wrap items-start gap-4">
        <Field label={text.testUser} className="w-64 max-w-full">
          <Select
            value={user}
            options={[
              { value: '', label: t.versions.you(me.name) },
              ...(users.data ?? [])
                .filter((other) => other.id !== me.id)
                .map((other) => ({ value: other.id, label: other.name })),
            ]}
            onValue={(value) => {
              setUser(value)
              setTitle(null)
            }}
          />
        </Field>
        <Field label={text.testDate} help={text.testDateHelp}>
          <TextInput
            type="date"
            value={date}
            onValue={(value) => setDate(value)}
            className="w-48"
          />
        </Field>
      </div>
      {title === null ? (
        <TitleFinder key={user} user={user} onPick={setTitle} />
      ) : (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <p className="min-w-0 text-control font-medium break-words text-ink">{titleName}</p>
            <Button size="sm" variant="ghost" icon={ArrowLeftIcon} onClick={() => setTitle(null)}>
              {text.testOther}
            </Button>
          </div>
          {answer.isPending ? (
            <SkeletonRows rows={2} label={text.testing} />
          ) : answer.isError ? (
            <InlineError onRetry={() => void answer.refetch()} retrying={answer.isFetching}>
              {prerollError(t, answer.error)}
            </InlineError>
          ) : (
            <div className="flex flex-col gap-3" aria-live="polite">
              <p className="text-small text-ink-2">
                {[
                  text.kinds[answer.data.title.kind],
                  answer.data.title.genres.length > 0
                    ? text.genresSummary(answer.data.title.genres.join(', '))
                    : text.noGenres,
                  answer.data.title.rating !== ''
                    ? text.ratingsSummary(answer.data.title.rating)
                    : text.noRating,
                ].join(' · ')}
              </p>
              {answer.data.optedOut ? (
                <Notice tone="info">{text.optedOut}</Notice>
              ) : answer.data.rule === null ? (
                <Notice tone="info">{text.playsNothing}</Notice>
              ) : (
                <Notice tone="ok">
                  {text.plays(
                    ruleName(answer.data.rule),
                    answer.data.clips.map((clip) => clip.name).join(', '),
                  )}
                </Notice>
              )}
              {answer.data.verdicts.length > 0 && (
                <RowList compact aria-label={text.verdicts}>
                  {answer.data.verdicts.map((verdict, index) => (
                    <Row
                      key={verdict.rule}
                      leading={
                        <span className="figures w-6 shrink-0 text-small text-ink-3">
                          {index + 1}
                        </span>
                      }
                      title={ruleName(verdict.rule)}
                      titleAside={
                        verdict.reasons.length === 0 ? (
                          <Badge tone="ok">{text.verdictPlays}</Badge>
                        ) : undefined
                      }
                      meta={
                        verdict.reasons.length === 0
                          ? text.verdictPlaysHelp
                          : verdict.reasons
                              .map((reason) =>
                                reason === 'waiting' && verdict.nextAt !== null
                                  ? text.waitingUntil(dateTime(verdict.nextAt, language))
                                  : text.reasons[reason],
                              )
                              .join(' · ')
                      }
                    />
                  ))}
                </RowList>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
