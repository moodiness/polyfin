import {
  ArrowClockwiseIcon,
  ArrowSquareInIcon,
  FileTextIcon,
  MagnifyingGlassIcon,
  PlugsConnectedIcon,
  TrashIcon,
} from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import {
  ApiError,
  choosePlaylistEntry,
  deletePlaylist,
  deletePlaylistImport,
  disconnectSpotify,
  fetchListenBrainzPlaylists,
  fetchPlaylistImport,
  fetchPlaylistImports,
  fetchSpotifyPlaylists,
  fetchUsers,
  followPlaylistImport,
  queryClient,
  queryKeys,
  savePlaylistImport,
  searchPlaylistEntrySongs,
  spotifyReturnAddress,
  startPlaylistFileImport,
  startPlaylistImport,
  startSpotifySignIn,
  syncPlaylistImport,
  type PlaylistEntryFilter,
  type OwnPlaylist,
  type PlaylistCandidate,
  type PlaylistFollow,
  type PlaylistImport,
  type PlaylistImportEntry,
  type PlaylistImports as PlaylistImportsData,
  type PlaylistImportSource,
  type SourcePlaylist,
} from '@/api'
import { useSessionUser } from '@/app/session'
import { errorMessage, formatBytes, formatClock } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import {
  Button,
  ConfirmDialog,
  EmptyState,
  Field,
  Notice,
  NumberInput,
  Panel,
  PanelFooter,
  ProgressBar,
  RelativeTime,
  Row,
  RowList,
  Segmented,
  Select,
  SkeletonRows,
  StatusPill,
  Tabs,
  TextInput,
  useField,
  useToast,
  type StatusTone,
} from '@/ui'
import { candidateOffer } from './playlistCandidates'

/** How often the imports are read while one reads, matches or syncs. */
const pollMs = 2000
/** The entries a page of the preview shows. */
const pageSize = 100

const stateTones: Record<PlaylistImport['state'], StatusTone> = {
  reading: 'live',
  matching: 'live',
  ready: 'warn',
  saved: 'ok',
  failed: 'danger',
}

const filters: readonly PlaylistEntryFilter[] = ['', 'matched', 'likely', 'not_found', 'left_out']

/** The message of a failed request: the imports' own codes first, then the app's. */
function importError(t: Messages, error: unknown): string {
  const text = t.playlistImports
  if (error instanceof ApiError) {
    if (Object.hasOwn(text.errors, error.code)) return text.errors[error.code]
    const problem = error.code.replace(/^source_/, '')
    if (error.code !== problem && Object.hasOwn(text.problems, problem))
      return text.problems[problem]
  }
  return errorMessage(t, error)
}

/** The message of what stopped an import or a sync, by its code. */
function problemText(t: Messages, code: string): string {
  const text = t.playlistImports
  return Object.hasOwn(text.problems, code) ? text.problems[code] : t.errors.generic
}

const refresh = () => void queryClient.invalidateQueries({ queryKey: queryKeys.ownPlaylistImports })

/** A Spotify import another user made: only they can have it follow Spotify, or sync it. */
const throughAnother = (imp: PlaylistImport, meId: string) =>
  imp.source === 'spotify' && imp.startedBy?.id !== meId

/** The headings the focus goes to once a playlist of their list is deleted, with its row. */
const importsTitleId = 'playlist-imports-list'
const ownTitleId = 'own-playlists-list'

/**
 * My account › Playlists: the form that imports a playlist, the imports with their progress, the
 * preview of one ready to save, the saved playlists that follow their source, and the user's own
 * playlists, which they delete here.
 */
export default function PlaylistImports() {
  const { t } = useI18n()
  const text = t.playlistImports
  const imports = useQuery({
    queryKey: queryKeys.ownPlaylistImports,
    queryFn: ({ signal }) => fetchPlaylistImports(signal),
    refetchInterval: (query) =>
      query.state.data?.imports.some(
        (i) => i.state === 'reading' || i.state === 'matching' || i.syncing,
      )
        ? pollMs
        : false,
  })
  const [previewId, setPreviewId] = useState<string | null>(null)
  const data = imports.data
  if (data === undefined) {
    return imports.isError ? (
      <Notice tone="danger">{errorMessage(t, imports.error)}</Notice>
    ) : (
      <SkeletonRows rows={3} />
    )
  }
  const previewed = data.imports.find((i) => i.id === previewId && i.state === 'ready')
  return (
    <div className="flex flex-col gap-6">
      <ImportForm data={data} onStarted={setPreviewId} />
      {previewed !== undefined && (
        <Preview current={previewed} onClose={() => setPreviewId(null)} />
      )}
      <section aria-labelledby={importsTitleId} className="flex flex-col gap-2">
        <h3 id={importsTitleId} tabIndex={-1} className="text-h3 text-ink focus:outline-none">
          {text.listTitle}
        </h3>
        {data.imports.length === 0 ? (
          <EmptyState title={text.none} />
        ) : (
          <RowList variant="boxed">
            {data.imports.map((current) => (
              <ImportRow
                key={current.id}
                current={current}
                playlistName={
                  data.playlists.find((p) => p.id === current.playlistId)?.name ?? current.name
                }
                previewing={current.id === previewId}
                onPreview={() => setPreviewId(current.id)}
              />
            ))}
          </RowList>
        )}
      </section>
      <OwnPlaylists playlists={data.playlists} imports={data.imports} />
    </div>
  )
}

/** The user's own playlists, imported or made in an app, each with Delete. */
function OwnPlaylists({
  playlists,
  imports,
}: {
  playlists: OwnPlaylist[]
  imports: PlaylistImport[]
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  return (
    <section aria-labelledby={ownTitleId} className="flex flex-col gap-2">
      <h3 id={ownTitleId} tabIndex={-1} className="text-h3 text-ink focus:outline-none">
        {text.ownTitle}
      </h3>
      <p className="max-w-measure text-small text-ink-2">{text.ownHelp}</p>
      {playlists.length === 0 ? (
        <EmptyState title={text.noOwn} />
      ) : (
        <RowList variant="boxed">
          {playlists.map((p) => {
            const imported = imports.find((i) => i.playlistId === p.id)
            return (
              <Row
                key={p.id}
                title={p.name}
                meta={
                  <span>
                    {[
                      imported !== undefined ? text.importedFrom[imported.source] : null,
                      p.hasEntries ? null : text.emptyPlaylist,
                    ]
                      .filter((part) => part !== null)
                      .map((part) => `${part} · `)
                      .join('')}
                    {text.created}
                    {t.common.colon} <RelativeTime iso={p.createdAt} />
                  </span>
                }
                actions={
                  <DeletePlaylist
                    id={p.id}
                    name={p.name}
                    imported={imported !== undefined}
                    focusAfter={ownTitleId}
                  />
                }
              />
            )
          })}
        </RowList>
      )}
    </section>
  )
}

/**
 * Delete for a playlist, once a dialog naming it is confirmed: its import, if any, goes with it.
 * The focus then goes to the heading of its list, as its row is gone.
 */
function DeletePlaylist({
  id,
  name,
  imported,
  focusAfter,
}: {
  id: string
  name: string
  imported: boolean
  focusAfter: string
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  const toast = useToast()
  const [asked, setAsked] = useState(false)
  const remove = useMutation({
    mutationFn: () => deletePlaylist(id),
    onSuccess: async () => {
      setAsked(false)
      toast(text.playlistDeleted(name))
      // Once the list no longer holds its row, where the dialog gave the focus back.
      await queryClient.invalidateQueries({ queryKey: queryKeys.ownPlaylistImports })
      document.getElementById(focusAfter)?.focus()
    },
  })
  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        icon={TrashIcon}
        aria-label={text.deletePlaylistNamed(name)}
        onClick={() => {
          remove.reset()
          setAsked(true)
        }}
      >
        {text.deletePlaylist}
      </Button>
      <ConfirmDialog
        open={asked}
        onClose={() => setAsked(false)}
        onConfirm={() => remove.mutate()}
        title={text.deleteTitle(name)}
        confirmLabel={remove.isPending ? text.deleting : text.deletePlaylist}
        busy={remove.isPending}
        error={remove.isError ? importError(t, remove.error) : undefined}
      >
        {imported ? text.deleteImportedBody : text.deleteBody}
      </ConfirmDialog>
    </>
  )
}

/** Imports a playlist from a file or a service, for the user, or another one for an administrator. */
function ImportForm({
  data,
  onStarted,
}: {
  data: PlaylistImportsData
  onStarted: (id: string) => void
}) {
  const { t, language } = useI18n()
  const text = t.playlistImports
  const toast = useToast()
  const me = useSessionUser()
  const [source, setSource] = useState<PlaylistImportSource>('file')
  const [userId, setUserId] = useState(me.id)
  const users = useQuery({
    queryKey: queryKeys.users,
    queryFn: ({ signal }) => fetchUsers(signal),
    enabled: me.isAdministrator,
  })
  const owner = userId === me.id ? undefined : userId
  const started = (imp: PlaylistImport) => {
    toast(text.started)
    refresh()
    onStarted(imp.id)
  }

  return (
    <Panel title={text.newTitle} titleAs="h3">
      <div className="flex max-w-[40rem] flex-col gap-4">
        {me.isAdministrator && users.data !== undefined && users.data.length > 1 && (
          <Field label={text.forUser} help={text.forUserHelp}>
            <UserSelect
              value={userId}
              onValue={setUserId}
              options={users.data.map((u) => ({
                value: u.id,
                label: u.id === me.id ? text.myself(u.name) : u.name,
              }))}
            />
          </Field>
        )}
        <Segmented
          label={text.source}
          value={source}
          onChange={setSource}
          options={(['file', 'listenbrainz', 'lastfm', 'spotify'] as const).map((value) => ({
            value,
            label: text.sources[value],
          }))}
        />
        {source === 'file' && (
          <FileSource
            maxBytes={data.maxFileBytes}
            maxText={formatBytes(data.maxFileBytes, language)}
            owner={owner}
            onStarted={started}
          />
        )}
        {source === 'listenbrainz' && <ListenBrainzSource owner={owner} onStarted={started} />}
        {source === 'lastfm' &&
          (data.lastFm ? (
            <LastFmSource periods={data.lastFmPeriods} owner={owner} onStarted={started} />
          ) : (
            <Notice tone="warn">{text.lastFmOff}</Notice>
          ))}
        {source === 'spotify' && <SpotifySource data={data} owner={owner} onStarted={started} />}
      </div>
    </Panel>
  )
}

function UserSelect({
  value,
  onValue,
  options,
}: {
  value: string
  onValue: (value: string) => void
  options: { value: string; label: string }[]
}) {
  const field = useField()
  return (
    <Select
      id={field?.id}
      aria-describedby={field?.describedBy}
      value={value}
      onValue={onValue}
      options={options}
      className="w-full max-w-[20rem]"
    />
  )
}

type SourceProps = { owner?: string; onStarted: (imp: PlaylistImport) => void }

function FileSource({
  maxBytes,
  maxText,
  owner,
  onStarted,
}: SourceProps & { maxBytes: number; maxText: string }) {
  const { t } = useI18n()
  const text = t.playlistImports
  const [file, setFile] = useState<File | null>(null)
  const send = useMutation({
    mutationFn: (chosen: File) => startPlaylistFileImport(chosen, owner),
    onSuccess: (imp) => {
      setFile(null)
      onStarted(imp)
    },
  })
  const tooLarge = file !== null && file.size > maxBytes
  const error = tooLarge
    ? text.tooLarge(maxText)
    : send.isError
      ? importError(t, send.error)
      : undefined

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (file !== null && !tooLarge) send.mutate(file)
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label={text.file} help={text.fileHelp(maxText)} error={error}>
        <FilePicker
          file={file}
          onFile={(chosen) => {
            send.reset()
            setFile(chosen)
          }}
        />
      </Field>
      <div>
        <Button
          type="submit"
          icon={ArrowSquareInIcon}
          loading={send.isPending}
          disabled={file === null || tooLarge}
        >
          {send.isPending ? text.importing : text.import}
        </Button>
      </div>
    </form>
  )
}

/** Chooses the playlist's file, and shows the one chosen with its size. */
function FilePicker({ file, onFile }: { file: File | null; onFile: (file: File) => void }) {
  const { t, language } = useI18n()
  const text = t.playlistImports
  const field = useField()
  const input = useRef<HTMLInputElement>(null)
  return (
    <div className="flex flex-wrap items-center gap-3">
      <input
        ref={input}
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        type="file"
        accept=".csv,.tsv,.txt,.xspf,text/csv,application/xspf+xml"
        className="sr-only"
        tabIndex={-1}
        onChange={(event) => {
          const chosen = event.target.files?.[0]
          event.target.value = ''
          if (chosen) onFile(chosen)
        }}
      />
      <Button variant="secondary" icon={FileTextIcon} onClick={() => input.current?.click()}>
        {file === null ? text.choose : text.chooseAnother}
      </Button>
      {file !== null && (
        <span className="min-w-0 text-small break-all text-ink-2">
          <span className="font-mono text-ink">{file.name}</span> ·{' '}
          {formatBytes(file.size, language)}
        </span>
      )}
    </div>
  )
}

/** A ListenBrainz playlist's link or identifier, rather than a user name. */
const playlistLink = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i

function ListenBrainzSource({ owner, onStarted }: SourceProps) {
  const { t } = useI18n()
  const text = t.playlistImports
  const [value, setValue] = useState('')
  const [user, setUser] = useState<string | null>(null)
  const link = playlistLink.test(value)
  const listed = useQuery({
    queryKey: ['listenbrainz-playlists', user],
    queryFn: ({ signal }) => fetchListenBrainzPlaylists(user ?? '', signal),
    enabled: user !== null,
    retry: false,
    staleTime: 60_000,
  })
  const send = useMutation({
    mutationFn: (ref: string) =>
      startPlaylistImport({ source: 'listenbrainz', ref, userId: owner }),
    onSuccess: onStarted,
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const typed = value.trim()
    if (typed === '') return
    if (link) send.mutate(typed)
    else setUser(typed)
  }

  return (
    <div className="flex flex-col gap-4">
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        <Field label={text.listenBrainzUser} help={text.listenBrainzHelp}>
          <TextInput value={value} onValue={setValue} autoComplete="off" />
        </Field>
        <div>
          <Button
            type="submit"
            icon={link ? ArrowSquareInIcon : MagnifyingGlassIcon}
            loading={link ? send.isPending : listed.isFetching}
            disabled={value.trim() === ''}
          >
            {link ? text.import : text.findPlaylists}
          </Button>
        </div>
      </form>
      {listed.isError && (
        <Notice tone="danger" live>
          {importError(t, listed.error)}
        </Notice>
      )}
      {send.isError && (
        <Notice tone="danger" live>
          {importError(t, send.error)}
        </Notice>
      )}
      {listed.data !== undefined && (
        <SourcePlaylists
          playlists={listed.data}
          importing={send.isPending ? send.variables : undefined}
          onImport={(p) => send.mutate(p.ref)}
        />
      )}
    </div>
  )
}

function LastFmSource({ periods, owner, onStarted }: SourceProps & { periods: string[] }) {
  const { t } = useI18n()
  const text = t.playlistImports
  const [user, setUser] = useState('')
  const [what, setWhat] = useState<'loved' | 'top'>('loved')
  const [period, setPeriod] = useState(periods[0] ?? 'overall')
  const [count, setCount] = useState<number | null>(100)
  const send = useMutation({
    mutationFn: () =>
      startPlaylistImport({
        source: 'lastfm',
        ref: user.trim(),
        userId: owner,
        ...(what === 'top' ? { period, count: count ?? 100 } : {}),
      }),
    onSuccess: onStarted,
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (user.trim() !== '') send.mutate()
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <p className="text-small text-ink-3">{text.lastFmHelp}</p>
      <Field label={text.lastFmUser}>
        <TextInput value={user} onValue={setUser} autoComplete="off" />
      </Field>
      <Segmented
        label={text.lastFmWhat}
        value={what}
        onChange={setWhat}
        options={[
          { value: 'loved', label: text.lastFmLoved },
          { value: 'top', label: text.lastFmTop },
        ]}
      />
      {what === 'top' && (
        <div className="flex flex-wrap gap-4">
          <Field label={text.lastFmPeriod}>
            <PeriodSelect
              value={period}
              onValue={setPeriod}
              options={periods.map((p) => ({ value: p, label: text.lastFmPeriods[p] ?? p }))}
            />
          </Field>
          <Field label={text.lastFmCount}>
            <CountInput value={count} onValue={setCount} />
          </Field>
        </div>
      )}
      {send.isError && (
        <Notice tone="danger" live>
          {importError(t, send.error)}
        </Notice>
      )}
      <div>
        <Button
          type="submit"
          icon={ArrowSquareInIcon}
          loading={send.isPending}
          disabled={user.trim() === ''}
        >
          {send.isPending ? text.importing : text.import}
        </Button>
      </div>
    </form>
  )
}

function PeriodSelect(props: {
  value: string
  onValue: (value: string) => void
  options: { value: string; label: string }[]
}) {
  const field = useField()
  return <Select id={field?.id} className="w-[14rem]" {...props} />
}

function CountInput(props: { value: number | null; onValue: (value: number | null) => void }) {
  const field = useField()
  return <NumberInput id={field?.id} min={1} max={1000} {...props} />
}

function SpotifySource({ data, owner, onStarted }: SourceProps & { data: PlaylistImportsData }) {
  const { t } = useI18n()
  const text = t.playlistImports
  const toast = useToast()
  const spotify = data.spotify
  const playlists = useQuery({
    queryKey: ['spotify-playlists', spotify.account],
    queryFn: ({ signal }) => fetchSpotifyPlaylists(signal),
    enabled: spotify.connected,
    retry: false,
  })
  const connect = useMutation({
    mutationFn: () => startSpotifySignIn(spotifyReturnAddress()),
    onSuccess: (address) => window.location.assign(address),
  })
  const disconnect = useMutation({
    mutationFn: disconnectSpotify,
    onSuccess: () => {
      toast(text.disconnected)
      refresh()
    },
  })
  const send = useMutation({
    mutationFn: (ref: string) => startPlaylistImport({ source: 'spotify', ref, userId: owner }),
    onSuccess: onStarted,
  })

  if (!spotify.available) return <Notice tone="warn">{text.spotifyOff}</Notice>
  if (!spotify.connected) {
    return (
      <div className="flex flex-col gap-4">
        <p className="text-small text-ink-2">{text.spotifyHelp}</p>
        {connect.isError && (
          <Notice tone="danger" live>
            {importError(t, connect.error)}
          </Notice>
        )}
        <div>
          <Button
            icon={PlugsConnectedIcon}
            loading={connect.isPending}
            onClick={() => connect.mutate()}
          >
            {connect.isPending ? text.connecting : text.connectSpotify}
          </Button>
        </div>
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <p className="text-small text-ink-2">{text.connectedAs(spotify.account ?? '')}</p>
        <Button
          variant="ghost"
          size="sm"
          loading={disconnect.isPending}
          onClick={() => disconnect.mutate()}
        >
          {text.disconnect}
        </Button>
      </div>
      {spotify.problem !== null && <Notice tone="warn">{text.spotifyProblem}</Notice>}
      {playlists.isError && (
        <Notice tone="danger" live>
          {importError(t, playlists.error)}
        </Notice>
      )}
      {send.isError && (
        <Notice tone="danger" live>
          {importError(t, send.error)}
        </Notice>
      )}
      {playlists.isPending ? (
        <SkeletonRows rows={3} />
      ) : (
        playlists.data !== undefined && (
          <SourcePlaylists
            playlists={playlists.data}
            importing={send.isPending ? send.variables : undefined}
            onImport={(p) => send.mutate(p.ref)}
          />
        )
      )}
    </div>
  )
}

/** A source's playlists, each with Import. */
function SourcePlaylists({
  playlists,
  importing,
  onImport,
}: {
  playlists: SourcePlaylist[]
  importing: string | undefined
  onImport: (playlist: SourcePlaylist) => void
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  if (playlists.length === 0) return <EmptyState title={text.noPlaylists} />
  return (
    <RowList variant="separate" compact>
      {playlists.map((p) => (
        <Row
          key={p.ref}
          title={p.kind === 'liked' ? text.likedSongs : p.name}
          meta={[
            text.kinds[p.kind],
            p.owner !== '' && p.kind !== 'liked' ? text.by(p.owner) : null,
            p.tracks !== null ? text.songs(p.tracks) : null,
          ]
            .filter((part) => part !== null)
            .join(' · ')}
          actions={
            <Button
              variant="secondary"
              size="sm"
              icon={ArrowSquareInIcon}
              loading={importing === p.ref}
              disabled={importing !== undefined}
              onClick={() => onImport(p)}
            >
              {text.import}
            </Button>
          }
        />
      ))}
    </RowList>
  )
}

/** An import: its progress, then Check and save, or the playlist saved and how it follows. */
function ImportRow({
  current,
  playlistName,
  previewing,
  onPreview,
}: {
  current: PlaylistImport
  /** The saved playlist's name now, which its user may have changed in an app. */
  playlistName: string
  previewing: boolean
  onPreview: () => void
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  const toast = useToast()
  const me = useSessionUser()
  const remove = useMutation({
    mutationFn: () => deletePlaylistImport(current.id),
    onSuccess: () => {
      toast(current.state === 'saved' ? text.forgotten : text.discarded)
      refresh()
    },
  })
  const follow = useMutation({
    mutationFn: (value: PlaylistFollow) => followPlaylistImport(current.id, value),
    onSuccess: (_, value) => {
      toast(value === '' ? text.stopped : text.followSaved)
      refresh()
    },
  })
  const sync = useMutation({
    mutationFn: () => syncPlaylistImport(current.id),
    onSuccess: () => {
      toast(text.syncStarted)
      refresh()
    },
  })
  const running = current.state === 'reading' || current.state === 'matching'
  const locked = throughAnother(current, me.id)
  const failure = remove.error ?? follow.error ?? sync.error
  const meta = [
    text.sources[current.source],
    current.userId !== me.id ? text.forName(current.userName) : null,
  ]
    .filter((part) => part !== null)
    .join(' · ')

  return (
    <Row
      title={current.name}
      titleAside={
        <StatusPill tone={current.syncing ? 'live' : stateTones[current.state]}>
          {current.syncing ? text.syncing : text.states[current.state]}
        </StatusPill>
      }
      meta={meta}
    >
      <div className="flex flex-col gap-2 pt-2">
        {running && (
          <ProgressBar
            value={current.total === 0 ? 0 : current.done / current.total}
            label={text.progressLabel}
            valueText={text.progress(current.done, current.total)}
          />
        )}
        {running && current.total > 0 && (
          <p className="text-small text-ink-3">{text.progress(current.done, current.total)}</p>
        )}
        {current.state === 'ready' && (
          <p className="text-small text-ink-2">
            {text.counts(current.matched, current.likely, current.notFound)}
          </p>
        )}
        {current.state === 'failed' && current.problem !== null && (
          <Notice tone="danger">{problemText(t, current.problem)}</Notice>
        )}
        {current.state !== 'saved' && (
          <div className="flex flex-wrap items-center gap-2">
            {current.state === 'ready' && (
              <Button variant={previewing ? 'secondary' : 'primary'} size="sm" onClick={onPreview}>
                {text.preview}
              </Button>
            )}
            <Button
              variant="ghost"
              size="sm"
              loading={remove.isPending}
              onClick={() => remove.mutate()}
            >
              {text.discard}
            </Button>
          </div>
        )}
        {current.state === 'saved' && current.source === 'file' && current.playlistId !== null && (
          <div className="flex flex-wrap items-center gap-2">
            <DeletePlaylist
              id={current.playlistId}
              name={playlistName}
              imported
              focusAfter={importsTitleId}
            />
          </div>
        )}
        {current.state === 'saved' && current.source !== 'file' && (
          <Following
            current={current}
            locked={locked}
            follow={follow.mutate}
            following={follow.isPending}
          >
            {!locked && (
              <Button
                variant="secondary"
                size="sm"
                icon={ArrowClockwiseIcon}
                loading={sync.isPending || current.syncing}
                onClick={() => sync.mutate()}
              >
                {text.syncNow}
              </Button>
            )}
            {current.follow !== '' ? (
              <Button
                variant="ghost"
                size="sm"
                loading={follow.isPending && follow.variables === ''}
                onClick={() => follow.mutate('')}
              >
                {text.stopFollowing}
              </Button>
            ) : (
              <Button
                variant="ghost"
                size="sm"
                loading={remove.isPending}
                onClick={() => remove.mutate()}
              >
                {text.forget}
              </Button>
            )}
            {current.playlistId !== null && (
              <DeletePlaylist
                id={current.playlistId}
                name={playlistName}
                imported
                focusAfter={importsTitleId}
              />
            )}
          </Following>
        )}
        {failure !== null && (
          <Notice tone="danger" live>
            {importError(t, failure)}
          </Notice>
        )}
      </div>
    </Row>
  )
}

/** A saved playlist's following: how often, the last sync and its result, and its actions. */
function Following({
  current,
  locked,
  follow,
  following,
  children,
}: {
  current: PlaylistImport
  /** Only Not followed is offered: another user made this Spotify import. */
  locked: boolean
  follow: (value: PlaylistFollow) => void
  following: boolean
  children: ReactNode
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-small font-semibold text-ink-2">{text.follow}</span>
        <Select
          aria-label={text.follow}
          size="sm"
          value={current.follow}
          disabled={following}
          onValue={follow}
          options={(['', 'daily', 'weekly'] as const)
            .filter((value) => !locked || value === '' || value === current.follow)
            .map((value) => ({
              value,
              label: text.follows[value],
            }))}
          className="w-[12rem]"
        />
        {children}
      </div>
      {locked && (
        <p className="text-small text-ink-3">
          {text.onlyImporter(current.startedBy?.name ?? null)}
        </p>
      )}
      <p className="text-small text-ink-3">
        {text.lastSync}
        {t.common.colon}{' '}
        {current.syncedAt === null ? (
          text.neverSynced
        ) : (
          <>
            <RelativeTime iso={current.syncedAt} /> ·{' '}
            {text.syncResult(current.syncAdded, current.syncRemoved, current.syncUnmatched)}
          </>
        )}
        {current.follow !== '' && current.nextSyncAt !== null && (
          <>
            {' '}
            · {text.nextSync}
            {t.common.colon} <RelativeTime iso={current.nextSyncAt} />
          </>
        )}
      </p>
      {current.syncProblem !== null && (
        <Notice tone="warn">
          {text.syncFailed}
          {t.common.colon} {problemText(t, current.syncProblem)}
        </Notice>
      )}
      {current.follow !== '' && <p className="text-small text-ink-3">{text.followHelp}</p>}
    </div>
  )
}

/** The preview of an import ready to save: its entries by state, the choices, and Save. */
function Preview({ current, onClose }: { current: PlaylistImport; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.playlistImports
  const toast = useToast()
  const me = useSessionUser()
  const [filter, setFilter] = useState<PlaylistEntryFilter>('')
  const [offset, setOffset] = useState(0)
  const [name, setName] = useState(current.name)
  const [follow, setFollow] = useState<PlaylistFollow>('')
  const page = useQuery({
    queryKey: [...queryKeys.playlistImport(current.id), filter, offset],
    queryFn: ({ signal }) => fetchPlaylistImport(current.id, filter, offset, pageSize, signal),
    placeholderData: (previous) => previous,
  })
  const save = useMutation({
    mutationFn: () => savePlaylistImport(current.id, name.trim(), follow),
    onSuccess: (saved) => {
      toast(
        saved.userId === me.id
          ? text.saved(saved.name)
          : `${text.saved(saved.name)} ${text.savedFor(saved.userName)}`,
      )
      onClose()
      refresh()
    },
  })
  const counts: Record<PlaylistEntryFilter, number> = {
    '': current.total,
    matched: current.matched,
    likely: current.likely,
    not_found: current.notFound,
    left_out: current.leftOut,
  }
  const total = page.data?.total ?? 0

  return (
    <Panel
      title={text.previewTitle(current.name)}
      titleAs="h3"
      description={current.userId !== me.id ? text.savedFor(current.userName) : undefined}
      actions={
        <Button variant="ghost" size="sm" onClick={onClose}>
          {text.close}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="max-w-measure text-small text-ink-2">{text.previewHelp}</p>
        <Tabs
          variant="underline"
          label={text.filtersLabel}
          value={filter}
          onChange={(id) => {
            setFilter(id as PlaylistEntryFilter)
            setOffset(0)
          }}
          items={filters.map((f) => ({
            id: f,
            label: text.filters[f === '' ? 'all' : f],
            count: counts[f],
          }))}
        />
        {page.isError && <Notice tone="danger">{importError(t, page.error)}</Notice>}
        {page.data === undefined ? (
          <SkeletonRows rows={5} />
        ) : page.data.entries.length === 0 ? (
          <EmptyState title={text.noEntries} />
        ) : (
          <RowList variant="separate">
            {page.data.entries.map((entry) => (
              <EntryRow key={entry.position} importId={current.id} entry={entry} />
            ))}
          </RowList>
        )}
        {total > pageSize && (
          <div className="flex flex-wrap items-center gap-3">
            <Button
              variant="secondary"
              size="sm"
              disabled={offset === 0}
              onClick={() => setOffset(Math.max(0, offset - pageSize))}
            >
              {text.previous}
            </Button>
            <span className="text-small text-ink-3 tabular-nums">
              {text.page(offset + 1, Math.min(offset + pageSize, total), total)}
            </span>
            <Button
              variant="secondary"
              size="sm"
              disabled={offset + pageSize >= total}
              onClick={() => setOffset(offset + pageSize)}
            >
              {text.next}
            </Button>
          </div>
        )}
      </div>
      <form
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          if (name.trim() !== '') save.mutate()
        }}
      >
        <div className="mt-6 flex flex-wrap items-end gap-4">
          <Field label={text.name} className="min-w-[16rem] flex-1">
            <TextInput value={name} onValue={setName} />
          </Field>
          {current.source !== 'file' && !throughAnother(current, me.id) && (
            <Field label={text.follow}>
              <FollowSelect value={follow} onValue={setFollow} />
            </Field>
          )}
        </div>
        {throughAnother(current, me.id) && (
          <p className="mt-2 max-w-measure text-small text-ink-3">
            {text.onlyImporter(current.startedBy?.name ?? null)}
          </p>
        )}
        {save.isError && (
          <div className="mt-4">
            <Notice tone="danger" live>
              {importError(t, save.error)}
            </Notice>
          </div>
        )}
        <PanelFooter>
          <Button type="submit" loading={save.isPending} disabled={name.trim() === ''}>
            {save.isPending ? text.saving : text.save}
          </Button>
        </PanelFooter>
      </form>
    </Panel>
  )
}

function FollowSelect({
  value,
  onValue,
}: {
  value: PlaylistFollow
  onValue: (value: PlaylistFollow) => void
}) {
  const { t } = useI18n()
  const field = useField()
  return (
    <Select
      id={field?.id}
      value={value}
      onValue={onValue}
      className="w-[12rem]"
      options={(['', 'daily', 'weekly'] as const).map((v) => ({
        value: v,
        label: t.playlistImports.follows[v],
      }))}
    />
  )
}

/** A song's words: title, artist, album and length, as known. */
function songLine(song: { title: string; artist?: string; album?: string; durationMs?: number }) {
  return [
    song.artist,
    song.album,
    song.durationMs ? formatClock(Math.round(song.durationMs / 1000)) : undefined,
  ]
    .filter((part) => part !== undefined && part !== '')
    .join(' · ')
}

/**
 * An entry of the preview: the source's song, the song chosen, its candidates and its choice, and
 * the search that finds its song by hand.
 */
function EntryRow({ importId, entry }: { importId: string; entry: PlaylistImportEntry }) {
  const { t } = useI18n()
  const text = t.playlistImports
  const choose = useMutation({
    mutationFn: (choice: { itemId?: string; leftOut?: boolean }) =>
      choosePlaylistEntry(importId, entry.position, choice),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.playlistImport(importId) })
      refresh()
    },
  })
  const [searching, setSearching] = useState(false)
  const toggleId = useId()
  // Closing the search gives the focus back to the button that opened it.
  const refocus = useRef(false)
  useEffect(() => {
    if (!searching && refocus.current) {
      refocus.current = false
      document.getElementById(toggleId)?.focus()
    }
  }, [searching, toggleId])
  const closeSearch = () => {
    refocus.current = true
    setSearching(false)
  }
  const leftOut = entry.choice === 'left_out'
  const chosen = entry.candidates.find((c) => c.id === entry.itemId)
  const offer = candidateOffer(entry)
  const pill: { tone: StatusTone; label: string } | null = leftOut
    ? { tone: 'muted', label: text.leftOutPill }
    : entry.choice === 'picked'
      ? { tone: 'ok', label: text.pickedPill }
      : entry.status !== null
        ? {
            tone: entry.status === 'matched' ? 'ok' : entry.status === 'likely' ? 'warn' : 'danger',
            label: text.statuses[entry.status],
          }
        : null

  return (
    <Row
      title={
        <>
          <span className="mr-2 text-ink-3 tabular-nums">{entry.position + 1}</span>
          {entry.title}
        </>
      }
      titleAside={pill && <StatusPill tone={pill.tone}>{pill.label}</StatusPill>}
      meta={songLine({ ...entry, durationMs: entry.durationMs })}
      muted={leftOut}
      actions={
        leftOut || entry.choice === 'picked' ? (
          <Button
            variant="ghost"
            size="sm"
            loading={choose.isPending}
            onClick={() => choose.mutate({})}
          >
            {leftOut ? text.putBack : text.takeBack}
          </Button>
        ) : entry.status !== 'not_found' && entry.status !== null ? (
          <Button
            variant="ghost"
            size="sm"
            loading={choose.isPending}
            onClick={() => choose.mutate({ leftOut: true })}
          >
            {text.leaveOut}
          </Button>
        ) : undefined
      }
    >
      {!leftOut && (
        <div className="flex flex-col gap-1 pt-2">
          {offer === 'none' ? null : offer === 'pick' ? (
            <Select
              aria-label={text.song}
              size="sm"
              wrap
              value={entry.itemId ?? ''}
              disabled={choose.isPending}
              onValue={(itemId) => choose.mutate({ itemId })}
              options={entry.candidates.map((c) => ({
                value: c.id,
                label: c.title,
                detail: `${songLine(c)} · ${c.local ? text.musicFolder : text.addon}`,
              }))}
              className="w-full max-w-[36rem]"
            />
          ) : (
            chosen !== undefined && (
              <p className="text-small text-ink-2">
                <span className="text-ink">{chosen.title}</span>
                {songLine(chosen) !== '' && <> · {songLine(chosen)}</>} ·{' '}
                {chosen.local ? text.musicFolder : text.addon}
              </p>
            )
          )}
          {searching ? (
            <EntrySearch
              importId={importId}
              entry={entry}
              picking={choose.isPending}
              onPick={(itemId) => choose.mutate({ itemId }, { onSuccess: closeSearch })}
              onClose={closeSearch}
            />
          ) : (
            <div>
              <Button
                id={toggleId}
                variant="ghost"
                size="sm"
                icon={MagnifyingGlassIcon}
                onClick={() => setSearching(true)}
              >
                {text.findSong}
              </Button>
            </div>
          )}
        </div>
      )}
      {choose.isError && (
        <Notice tone="danger" live>
          {importError(t, choose.error)}
        </Notice>
      )}
    </Row>
  )
}

/**
 * Searches an entry's song among the songs of the music folders and music addons, its artist and
 * title first, and picks one found as its song. Escape closes it.
 */
function EntrySearch({
  importId,
  entry,
  picking,
  onPick,
  onClose,
}: {
  importId: string
  entry: PlaylistImportEntry
  picking: boolean
  onPick: (itemId: string) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const text = t.playlistImports
  const [term, setTerm] = useState(() =>
    [entry.artist, entry.title].filter((part) => part !== '').join(' '),
  )
  const [asked, setAsked] = useState(() => term.trim())
  const songs = useQuery({
    queryKey: queryKeys.playlistImportSongs(importId, entry.position, asked),
    queryFn: ({ signal }) => searchPlaylistEntrySongs(importId, entry.position, asked, signal),
    enabled: asked !== '',
  })
  const found: PlaylistCandidate[] = songs.data ?? []
  const status = songs.isFetching
    ? text.searchingSongs
    : songs.data === undefined
      ? ''
      : found.length === 0
        ? text.noSongFound
        : text.songsFound(found.length)

  return (
    <div
      role="group"
      aria-label={text.findSongOf(entry.title)}
      className="flex max-w-[44rem] flex-col gap-3 rounded-control bg-s2 p-3"
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.stopPropagation()
          onClose()
        }
      }}
    >
      <form
        noValidate
        className="flex flex-wrap items-end gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          if (term.trim() !== '') setAsked(term.trim())
        }}
      >
        <Field label={text.searchSong} className="min-w-[12rem] flex-1">
          <TextInput
            type="search"
            icon={MagnifyingGlassIcon}
            value={term}
            onValue={setTerm}
            maxLength={200}
            autoFocus
          />
        </Field>
        <div className="flex gap-2">
          <Button type="submit" loading={songs.isFetching} disabled={term.trim() === ''}>
            {text.search}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t.common.cancel}
          </Button>
        </div>
      </form>
      <p role="status" className="text-small text-ink-3">
        {status}
      </p>
      {songs.isError && <Notice tone="danger">{importError(t, songs.error)}</Notice>}
      {found.length > 0 && (
        <RowList variant="plain" compact>
          {found.map((song) => {
            const current = song.id === entry.itemId
            return (
              <Row
                key={song.id}
                title={song.title}
                titleAside={current ? <StatusPill tone="ok">{text.currentSong}</StatusPill> : null}
                meta={[songLine(song), song.local ? text.musicFolder : text.addon]
                  .filter((part) => part !== '')
                  .join(' · ')}
                actions={
                  <Button
                    size="sm"
                    disabled={picking || current}
                    aria-label={text.pickSongNamed(song.title)}
                    onClick={() => onPick(song.id)}
                  >
                    {text.pickSong}
                  </Button>
                }
              />
            )
          })}
        </RowList>
      )}
    </div>
  )
}
