import { CheckIcon, CopyIcon, MusicNotesIcon, PlusIcon } from '@phosphor-icons/react'
import { useMutation } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import {
  createAppPassword,
  queryClient,
  queryKeys,
  revokeAppPassword,
  type IptvLink,
  type NewAppPassword,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Button, EmptyState, Field, Modal, Notice, TextInput } from '@/ui'
import { IptvLinkList } from './IptvLinks'

/** The longest device name the server takes. */
const maxNameLength = 64

/**
 * My account › Music apps: the user's app passwords for music apps of the Subsonic API, each with
 * when it was made and last used, and Revoke; Make a password while they may and have fewer than
 * the most they may keep. A password made shows the server's address, the user name and the
 * password once, to copy.
 */
export default function AppPasswords({
  allowed,
  max,
  links,
}: {
  /** Whether the server allows music apps, and the user may make passwords for them. */
  allowed: boolean
  max: number
  links: IptvLink[]
}) {
  const { t } = useI18n()
  const text = t.appPasswords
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
        <EmptyState icon={MusicNotesIcon} title={text.empty} action={create || undefined}>
          {text.emptyHelp}
        </EmptyState>
      ) : (
        <>
          {create && <div className="flex justify-end">{create}</div>}
          <IptvLinkList
            links={links}
            queryKey={queryKeys.ownAppPasswords}
            revoke={revokeAppPassword}
            text={text}
            label={t.account.sections.musicApps}
            icon={MusicNotesIcon}
          />
        </>
      )}
      {creating && <NewPasswordModal onClose={() => setCreating(false)} />}
    </div>
  )
}

/**
 * The form making an app password, named after its device, in a floating panel; once made, what
 * the app signs in with, which the server gives this one time only, each with Copy.
 */
function NewPasswordModal({ onClose }: { onClose: () => void }) {
  const { t } = useI18n()
  const text = t.appPasswords
  const [name, setName] = useState('')
  const creation = useMutation({
    mutationFn: () => createAppPassword(name.trim()),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.ownAppPasswords }),
  })

  if (creation.data !== undefined) return <NewPassword made={creation.data} onClose={onClose} />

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
          form="app-password-form"
          loading={creation.isPending}
          disabled={name.trim() === ''}
        >
          {creation.isPending ? text.creating : text.submit}
        </Button>
      }
    >
      <form id="app-password-form" className="space-y-4 p-5" onSubmit={submit}>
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
 * What the app signs in with, each to copy: the server gives the password this one time only. The
 * password shows in groups of four, to read and type, and is copied without the spaces.
 */
function NewPassword({ made, onClose }: { made: NewAppPassword; onClose: () => void }) {
  const { t } = useI18n()
  const text = t.appPasswords
  // The API is at the server's root, beside the admin app.
  const fields = [
    { label: text.server, copy: text.copyServer, value: made.serverUrl ?? window.location.origin },
    { label: text.userName, copy: text.copyUserName, value: made.userName },
    {
      label: text.password,
      copy: text.copyPassword,
      value: made.token,
      shown: made.token.replace(/(.{4})(?=.)/g, '$1 '),
      hint: text.passwordHint,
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
      title={text.createdTitle}
      width={600}
      footer={<Button onClick={onClose}>{text.done}</Button>}
    >
      <div className="space-y-4 p-5">
        <Notice tone="warn" live>
          {text.createdNotice}
        </Notice>
        {fields.map(({ label, copy: copyLabel, value, shown, hint }) => (
          <div key={label} className="space-y-1.5">
            <p className="text-small font-semibold text-ink">{label}</p>
            <code className="block rounded-field bg-s2 px-4 py-2.5 font-mono text-control break-all text-ink select-all">
              {shown ?? value}
            </code>
            {hint !== undefined && <p className="text-small text-ink-3">{hint}</p>}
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
