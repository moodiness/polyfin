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
  type IptvLink,
  type NewIptvLink,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import {
  Button,
  ConfirmDialog,
  EmptyState,
  Field,
  Modal,
  Notice,
  RelativeTime,
  Row,
  RowList,
  TextInput,
  useToast,
} from '@/ui'

/** The longest device name the server takes. */
const maxNameLength = 64

/**
 * My account › IPTV apps: the user's links for IPTV apps, each with when it was made and last
 * used, and Revoke; Make a link while they may and have fewer than the most they may keep. A link
 * made shows its playlist and guide addresses once, to copy.
 */
export default function IptvLinks({
  allowed,
  max,
  links,
}: {
  /** Whether the server allows the playlists, and the user may have them. */
  allowed: boolean
  max: number
  links: IptvLink[]
}) {
  const { t } = useI18n()
  const text = t.iptvLinks
  const [creating, setCreating] = useState(false)
  const full = links.length >= max
  const create = allowed && !full && (
    <Button icon={PlusIcon} onClick={() => setCreating(true)}>
      {text.create}
    </Button>
  )

  return (
    <div className="space-y-3">
      {!allowed && <Notice tone="warn">{text.off}</Notice>}
      {allowed && full && <Notice tone="info">{text.full(max)}</Notice>}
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
            label={t.account.sections.iptvLinks}
          />
        </>
      )}
      {creating && <NewLinkModal onClose={() => setCreating(false)} />}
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

/**
 * The links, each with when it was made and last used, and Revoke: the user's own on My account,
 * any user's on their page for an administrator. queryKey lists them, revoke revokes one; text and
 * label word them, icon shows each, for links of IPTV apps or of Stremio apps.
 */
export function IptvLinkList({
  links,
  queryKey,
  revoke,
  text,
  label,
  icon = TelevisionIcon,
}: {
  links: IptvLink[]
  queryKey: QueryKey
  revoke: (id: string) => Promise<void>
  text: LinkListText
  label: string
  icon?: Icon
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
        {text.revokeConfirm}
      </ConfirmDialog>
    </>
  )
}

/**
 * The form making a link, named after its device, in a floating panel; once made, the playlist and
 * guide addresses, which the server gives this one time only, each with Copy.
 */
function NewLinkModal({ onClose }: { onClose: () => void }) {
  const { t } = useI18n()
  const text = t.iptvLinks
  const [name, setName] = useState('')
  const creation = useMutation({
    mutationFn: () => createIptvLink(name.trim()),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.ownIptvLinks }),
  })

  if (creation.data !== undefined) return <NewLink link={creation.data} onClose={onClose} />

  function submit(event: FormEvent) {
    event.preventDefault()
    if (name.trim() !== '') creation.mutate()
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={text.create}
      width={480}
      footer={
        <Button
          variant="primary"
          type="submit"
          form="iptv-link-form"
          loading={creation.isPending}
          disabled={name.trim() === ''}
        >
          {creation.isPending ? text.creating : text.submit}
        </Button>
      }
    >
      <form id="iptv-link-form" className="space-y-4 p-5" onSubmit={submit}>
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

/** The addresses of a link just made, each to copy: the server gives them this one time only. */
function NewLink({ link, onClose }: { link: NewIptvLink; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.iptvLinks
  // The addresses are at the server's root, beside the admin app.
  const base = `${window.location.origin}/iptv/${link.token}`
  const addresses = [
    {
      label: text.playlist,
      copy: text.copyPlaylist,
      address: link.playlistUrl ?? `${base}/playlist.m3u`,
    },
    { label: text.guide, copy: text.copyGuide, address: link.guideUrl ?? `${base}/guide.xml` },
  ]
  const [copied, setCopied] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)

  async function copy(address: string) {
    try {
      // The clipboard is missing outside secure contexts, such as plain http on a local network.
      await navigator.clipboard.writeText(address)
      setCopied(address)
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={text.createdTitle}
      width={600}
      footer={<Button onClick={onClose}>{text.done}</Button>}
    >
      <div className="space-y-4 p-5">
        <Notice tone="warn" live>
          {text.createdNotice}
        </Notice>
        {addresses.map(({ label, copy: copyLabel, address }) => (
          <div key={label} className="space-y-1.5">
            <p className="text-small font-semibold text-ink">{label}</p>
            <code className="block rounded-field bg-s2 px-4 py-2.5 font-mono text-control break-all text-ink select-all">
              {address}
            </code>
            <Button
              size="sm"
              icon={copied === address ? CheckIcon : CopyIcon}
              onClick={() => void copy(address)}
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
