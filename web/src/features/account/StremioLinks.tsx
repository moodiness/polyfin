import {
  CheckIcon,
  CopyIcon,
  DownloadSimpleIcon,
  PlusIcon,
  PuzzlePieceIcon,
} from '@phosphor-icons/react'
import { useMutation } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import {
  createStremioLink,
  queryClient,
  queryKeys,
  revokeStremioLink,
  type IptvLink,
  type NewStremioLink,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Button, EmptyState, ExternalButtonLink, Field, Modal, Notice, TextInput } from '@/ui'
import { IptvLinkList } from './IptvLinks'

/** The longest device name the server takes. */
const maxNameLength = 64

/**
 * My account › Stremio apps: the user's links for Stremio and Nuvio apps, each with when it was
 * made and last used, and Revoke; Make a link while they may and have fewer than the most they may
 * keep. A link made shows the addon's address once, to copy, and installs it in a Stremio app when
 * the address is https://.
 */
export default function StremioLinks({
  allowed,
  max,
  links,
}: {
  /** Whether the server allows the addon, and the user may have it. */
  allowed: boolean
  max: number
  links: IptvLink[]
}) {
  const { t } = useI18n()
  const text = t.stremioLinks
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
        <EmptyState icon={PuzzlePieceIcon} title={text.empty} action={create || undefined}>
          {text.emptyHelp}
        </EmptyState>
      ) : (
        <>
          {create && <div className="flex justify-end">{create}</div>}
          <IptvLinkList
            links={links}
            queryKey={queryKeys.ownStremioLinks}
            revoke={revokeStremioLink}
            text={text}
            label={t.account.sections.stremioLinks}
            icon={PuzzlePieceIcon}
          />
        </>
      )}
      {creating && <NewLinkModal onClose={() => setCreating(false)} />}
    </div>
  )
}

/**
 * The form making a link, named after its device, in a floating panel; once made, the addon's
 * address, which the server gives this one time only.
 */
function NewLinkModal({ onClose }: { onClose: () => void }) {
  const { t } = useI18n()
  const text = t.stremioLinks
  const [name, setName] = useState('')
  const creation = useMutation({
    mutationFn: () => createStremioLink(name.trim()),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.ownStremioLinks }),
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
          form="stremio-link-form"
          loading={creation.isPending}
          disabled={name.trim() === ''}
        >
          {creation.isPending ? text.creating : text.submit}
        </Button>
      }
    >
      <form id="stremio-link-form" className="space-y-4 p-5" onSubmit={submit}>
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
 * The addon's address of a link just made, to copy, and Install in Stremio when the address is
 * https://; else what Stremio apps need. The server gives the address this one time only.
 */
function NewLink({ link, onClose }: { link: NewStremioLink; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.stremioLinks
  // The address is at the server's root, beside the admin app.
  const address =
    link.manifestUrl ?? `${window.location.origin}/stremio/${link.token}/manifest.json`
  const secure = address.startsWith('https://')
  const install =
    link.installUrl ?? (secure ? `stremio://${address.slice('https://'.length)}` : null)
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)

  async function copy() {
    try {
      // The clipboard is missing outside secure contexts, such as plain http on a local network.
      await navigator.clipboard.writeText(address)
      setCopied(true)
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
        <div className="space-y-1.5">
          <p className="text-small font-semibold text-ink">{text.address}</p>
          <code className="block rounded-field bg-s2 px-4 py-2.5 font-mono text-control break-all text-ink select-all">
            {address}
          </code>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" icon={copied ? CheckIcon : CopyIcon} onClick={() => void copy()}>
              {text.copy}
            </Button>
            {install !== null && (
              <ExternalButtonLink
                size="sm"
                variant="primary"
                icon={DownloadSimpleIcon}
                href={install}
              >
                {text.install}
              </ExternalButtonLink>
            )}
          </div>
        </div>
        {!secure && <Notice tone="info">{text.https}</Notice>}
        <div aria-live="polite">
          {copied && !failed && <Notice tone="ok">{text.copied}</Notice>}
          {failed && <Notice tone="danger">{text.copyFailed}</Notice>}
        </div>
      </div>
    </Modal>
  )
}
