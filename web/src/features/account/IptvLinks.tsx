import {
  CheckIcon,
  CopyIcon,
  PlusIcon,
  ProhibitIcon,
  TelevisionIcon,
  type Icon,
} from '@phosphor-icons/react'
import { useMutation, type QueryKey } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import {
  ApiError,
  createIptvLink,
  queryClient,
  queryKeys,
  revokeIptvLink,
  type AppLinkKind,
  type IptvLink,
  type NewIptvLink,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import {
  Badge,
  Button,
  ConfirmDialog,
  EmptyState,
  Field,
  Modal,
  Notice,
  RelativeTime,
  Row,
  RowList,
  Segmented,
  TextInput,
  useToast,
} from '@/ui'

/** The longest device name the server takes. */
const maxNameLength = 64

const kinds: readonly AppLinkKind[] = ['iptv', 'xtream']

/**
 * My account › IPTV apps: the user's playlist links and Xtream sign-ins, each with when it was made
 * and last used, and Revoke; Make a link while they may and have fewer than the most they may keep
 * of a kind. A link made shows its playlist and guide addresses once, a sign-in its server, user
 * name and password, to copy.
 */
export default function IptvLinks({
  allowed,
  max,
  links,
}: {
  /** Whether the server allows the playlists, and the user may have them. */
  allowed: boolean
  /** The most links the user may keep of each kind. */
  max: number
  links: IptvLink[]
}) {
  const { t } = useI18n()
  const text = t.iptvLinks
  const [creating, setCreating] = useState(false)
  const full = kinds.filter((kind) => links.filter((link) => link.kind === kind).length >= max)
  const create = allowed && full.length < kinds.length && (
    <Button icon={PlusIcon} onClick={() => setCreating(true)}>
      {text.create}
    </Button>
  )

  return (
    <div className="space-y-3">
      {!allowed && <Notice tone="warn">{text.off}</Notice>}
      {allowed && full.length === kinds.length && <Notice tone="info">{text.full(max)}</Notice>}
      {links.length === 0 ? (
        <EmptyState icon={TelevisionIcon} title={text.empty} action={create || undefined}>
          {text.emptyHelp}
        </EmptyState>
      ) : (
        <>
          {create && <div className="flex justify-end">{create}</div>}
          <IptvLinkList
            links={links}
            queryKey={queryKeys.ownIptvLinks}
            revoke={revokeIptvLink}
            text={text}
            kinds={text}
            label={t.account.sections.iptvLinks}
          />
        </>
      )}
      {creating && (
        <NewLinkModal
          full={full}
          max={max}
          initial={kinds.find((kind) => !full.includes(kind)) ?? 'iptv'}
          onClose={() => setCreating(false)}
        />
      )}
    </div>
  )
}

/** What a list of links says, which each kind of link words its own way. */
export type LinkListText = Pick<
  Messages['iptvLinks'],
  | 'made'
  | 'lastUsed'
  | 'neverUsed'
  | 'revoke'
  | 'revokeLabel'
  | 'revokeTitle'
  | 'revokeConfirm'
  | 'revoking'
  | 'revoked'
>

/** What a list of IPTV apps' links says of their kinds: playlist links and Xtream sign-ins. */
export type LinkKindText = Pick<Messages['iptvLinks'], 'kinds' | 'revokeXtreamConfirm'>

/**
 * The links, each with when it was made and last used, and Revoke: the user's own on My account,
 * any user's on their page for an administrator. queryKey lists them, revoke revokes one; text and
 * label word them, icon shows each, for links of IPTV apps or of Stremio apps; kinds, for IPTV
 * apps' links only, words each link's kind and an Xtream sign-in's revocation.
 */
export function IptvLinkList({
  links,
  queryKey,
  revoke,
  text,
  label,
  icon = TelevisionIcon,
  kinds,
}: {
  links: IptvLink[]
  queryKey: QueryKey
  revoke: (id: string) => Promise<void>
  text: LinkListText
  label: string
  icon?: Icon
  kinds?: LinkKindText
}) {
  const { t } = useI18n()
  const toast = useToast()
  const [asked, setAsked] = useState<IptvLink | null>(null)
  const revocation = useMutation({
    mutationFn: (link: IptvLink) => revoke(link.id),
    onSuccess: () => {
      setAsked(null)
      toast(text.revoked, { tone: 'ok' })
    },
    onSettled: (_data, error) => {
      if (error === null || (error instanceof ApiError && error.status === 404)) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })

  return (
    <>
      <RowList aria-label={label}>
        {links.map((link) => (
          <Row
            key={link.id}
            leading={icon}
            title={link.name}
            titleAside={kinds && <Badge>{kinds.kinds[link.kind]}</Badge>}
            meta={
              <span className="truncate">
                {text.made} <RelativeTime iso={link.createdAt} />
                {' · '}
                {link.lastUsedAt === null ? (
                  text.neverUsed
                ) : (
                  <>
                    {text.lastUsed} <RelativeTime iso={link.lastUsedAt} />
                  </>
                )}
              </span>
            }
            trailing={
              <Button
                size="sm"
                variant="danger"
                icon={ProhibitIcon}
                aria-label={text.revokeLabel(link.name)}
                loading={revocation.isPending && revocation.variables.id === link.id}
                onClick={() => {
                  revocation.reset()
                  setAsked(link)
                }}
              >
                {text.revoke}
              </Button>
            }
          />
        ))}
      </RowList>
      <ConfirmDialog
        open={asked !== null}
        onClose={() => setAsked(null)}
        onConfirm={() => asked && revocation.mutate(asked)}
        title={text.revokeTitle}
        confirmLabel={revocation.isPending ? text.revoking : text.revoke}
        busy={revocation.isPending}
        error={revocation.isError ? errorMessage(t, revocation.error) : undefined}
      >
        {kinds && asked?.kind === 'xtream' ? kinds.revokeXtreamConfirm : text.revokeConfirm}
      </ConfirmDialog>
    </>
  )
}

/**
 * The form making a link, of a kind and named after its device, in a floating panel; once made,
 * what the server gives this one time only, each with Copy. A kind the user has the most of is
 * refused here, before the server would.
 */
function NewLinkModal({
  full,
  max,
  initial,
  onClose,
}: {
  full: AppLinkKind[]
  max: number
  initial: AppLinkKind
  onClose: () => void
}) {
  const { t } = useI18n()
  const text = t.iptvLinks
  const [kind, setKind] = useState(initial)
  const [name, setName] = useState('')
  const creation = useMutation({
    mutationFn: () => createIptvLink(name.trim(), kind),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.ownIptvLinks }),
  })
  const kindFull = full.includes(kind)

  if (creation.data !== undefined) return <NewLink link={creation.data} onClose={onClose} />

  function submit(event: FormEvent) {
    event.preventDefault()
    if (name.trim() !== '' && !kindFull) creation.mutate()
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={text.create}
      width={520}
      footer={
        <Button
          variant="primary"
          type="submit"
          form="iptv-link-form"
          loading={creation.isPending}
          disabled={name.trim() === '' || kindFull}
        >
          {creation.isPending ? text.creating : text.submit}
        </Button>
      }
    >
      <form id="iptv-link-form" className="space-y-4 p-5" onSubmit={submit}>
        <div className="flex flex-col gap-2">
          <span aria-hidden className="text-control font-medium text-ink">
            {text.kindLabel}
          </span>
          <Segmented
            label={text.kindLabel}
            value={kind}
            options={kinds.map((value) => ({ value, label: text.kinds[value] }))}
            onChange={(value) => {
              creation.reset()
              setKind(value)
            }}
            className="self-start"
          />
          <p className="max-w-measure text-small text-ink-2">{text.kindHelp[kind]}</p>
        </div>
        {kindFull && <Notice tone="info">{text.kindFull(max)}</Notice>}
        <Field
          label={text.nameLabel}
          help={text.nameHelp}
          error={creation.isError ? errorMessage(t, creation.error) : undefined}
        >
          <TextInput
            value={name}
            onValue={(value) => {
              creation.reset()
              setName(value)
            }}
            maxLength={maxNameLength}
            autoComplete="off"
            required
          />
        </Field>
      </form>
    </Modal>
  )
}

/**
 * What a link just made gives, each to copy, as the server gives it this one time only: a playlist
 * link's playlist and guide addresses, an Xtream sign-in's server, user name and password.
 */
function NewLink({ link, onClose }: { link: NewIptvLink; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.iptvLinks
  // The addresses are at the server's root, beside the admin app.
  const origin = window.location.origin
  const values =
    link.kind === 'xtream'
      ? [
          { label: text.server, copy: text.copyServer, value: link.serverUrl ?? origin },
          { label: text.userName, copy: text.copyUserName, value: link.userName },
          { label: text.password, copy: text.copyPassword, value: link.password },
        ]
      : [
          {
            label: text.playlist,
            copy: text.copyPlaylist,
            value: link.playlistUrl ?? `${origin}/iptv/${link.token}/playlist.m3u`,
          },
          {
            label: text.guide,
            copy: text.copyGuide,
            value: link.guideUrl ?? `${origin}/iptv/${link.token}/guide.xml`,
          },
        ]
  const [copied, setCopied] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)

  async function copy(label: string, value: string) {
    try {
      // The clipboard is missing outside secure contexts, such as plain http on a local network.
      await navigator.clipboard.writeText(value)
      setCopied(label)
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={link.kind === 'xtream' ? text.xtreamCreatedTitle : text.createdTitle}
      width={600}
      footer={<Button onClick={onClose}>{text.done}</Button>}
    >
      <div className="space-y-4 p-5">
        <Notice tone="warn" live>
          {link.kind === 'xtream' ? text.xtreamCreatedNotice : text.createdNotice}
        </Notice>
        {values.map(({ label, copy: copyLabel, value }) => (
          <div key={label} className="space-y-1.5">
            <p className="text-small font-semibold text-ink">{label}</p>
            <code className="block rounded-field bg-s2 px-4 py-2.5 font-mono text-control break-all text-ink select-all">
              {value}
            </code>
            <Button
              size="sm"
              icon={copied === label ? CheckIcon : CopyIcon}
              onClick={() => void copy(label, value)}
            >
              {copyLabel}
            </Button>
          </div>
        ))}
        <div aria-live="polite">
          {copied !== null && !failed && <Notice tone="ok">{text.copied}</Notice>}
          {failed && <Notice tone="danger">{text.copyFailed}</Notice>}
        </div>
      </div>
    </Modal>
  )
}
