import { ClockCounterClockwiseIcon, LockKeyIcon, UploadSimpleIcon } from '@phosphor-icons/react'
import { useMutation } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import {
  ApiError,
  fetchStatus,
  setupRestoreDiscard,
  setupRestoreStart,
  setupRestoreUnlock,
  setupRestoreUpload,
  type RestorePlan,
} from '@/api'
import { errorMessage, formatBytes } from '@/format'
import { useI18n } from '@/i18n'
import { Button, Field, Notice, Spinner, TextInput } from '@/ui'
import {
  backupFileTypes,
  failure,
  UnlockField,
  unreadableKinds,
  UnreadableKeys,
  useRestartWatch,
} from '@/features/system/RestoreBackup'
import { authForm, wideButton } from './AuthFrame'

/**
 * "Restore a backup instead" on the setup page: the setup code and a backup file, the passphrase
 * of an encrypted one, then the restore, after which Polyfin starts again on the backup and the
 * page shows the sign-in. `onCancel` goes back to creating the first administrator.
 */
export default function SetupRestore({
  setupCode,
  onSetupCode,
  onCancel,
}: {
  setupCode: string
  onSetupCode: (code: string) => void
  onCancel: () => void
}) {
  const { language, t } = useI18n()
  const text = t.setup
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [plan, setPlan] = useState<RestorePlan | null>(null)
  const [passphrase, setPassphrase] = useState('')
  const code = setupCode.trim()

  // Only one step can run or hold an error. Upload and unlock return the next plan.
  // Once the server accepts the restore, no further input is needed.
  const action = useMutation({
    mutationFn: async (target: File | RestorePlan) => {
      if (target instanceof File) return setupRestoreUpload(code, target)
      if (target.locked) return setupRestoreUnlock(code, target.id, passphrase)
      await setupRestoreStart(code, target.id, unreadableKinds(t, target).length > 0)
      return null
    },
    meta: { public: true },
    onSuccess: (next) => {
      setPlan(next)
      setPassphrase('')
    },
    onError: (error, target) => {
      if (!(error instanceof ApiError) || target instanceof File) return
      // Discarded and expired plans must be sent again. A wrong passphrase can be retried.
      if (
        error.code === 'restore_expired' ||
        (target.locked && error.code !== 'wrong_passphrase')
      ) {
        setPlan(null)
        setPassphrase('')
      }
    },
  })

  function cancel() {
    if (plan !== null) void setupRestoreDiscard(code, plan.id).catch(() => undefined)
    onCancel()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (action.isPending || code === '' || (plan?.locked && passphrase === '')) return
    const target = plan ?? file
    if (target !== null) action.mutate(target)
  }

  if (action.data === null) return <Restoring />

  const { error, isPending } = action
  const wrong = error instanceof ApiError && error.code === 'wrong_passphrase'
  return (
    <form onSubmit={submit} noValidate className={authForm}>
      <Field label={text.setupCode} help={text.setupCodeHint}>
        <TextInput
          value={setupCode}
          onValue={(value) => {
            action.reset()
            onSetupCode(value)
          }}
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          placeholder="XXXX-XXXX"
          mono
          disabled={plan !== null || isPending}
          autoFocus
          required
        />
      </Field>
      <Field label={text.restoreFile} help={text.restoreFileHelp}>
        <div>
          <input
            ref={input}
            type="file"
            disabled={plan !== null || isPending}
            accept={backupFileTypes}
            className="sr-only"
            tabIndex={-1}
            onChange={(event) => {
              const chosen = event.target.files?.[0]
              event.target.value = ''
              if (chosen) {
                action.reset()
                setFile(chosen)
              }
            }}
          />
          {/* A well like the fields: the file chosen, or the words to choose one. */}
          <button
            type="button"
            disabled={plan !== null || isPending}
            onClick={() => input.current?.click()}
            className="flex min-h-12 w-full cursor-pointer items-center gap-3 rounded-field bg-s2 px-3.5 py-2 text-start focus-lit [--lift:1.02] hover:bg-s3 disabled:cursor-not-allowed disabled:opacity-60"
          >
            <UploadSimpleIcon size="1.25rem" aria-hidden="true" className="shrink-0 text-ink-2" />
            {file === null ? (
              <span className="text-control font-medium text-ink">{text.restoreChoose}</span>
            ) : (
              <span className="min-w-0 flex-1">
                <span className="block font-mono text-control break-all text-ink">{file.name}</span>
                <span className="block text-small text-ink-2">
                  {formatBytes(file.size, language)} · {text.restoreChoose}
                </span>
              </span>
            )}
          </button>
        </div>
      </Field>
      {plan?.locked && (
        <>
          <p className="text-small text-ink-2">{text.restoreUnlockHelp}</p>
          <UnlockField
            passphrase={passphrase}
            disabled={isPending}
            onPassphrase={(value) => {
              action.reset()
              setPassphrase(value)
            }}
            error={wrong ? errorMessage(t, error) : undefined}
          />
        </>
      )}
      {plan !== null && !plan.locked && (
        <div className="space-y-3">
          <Notice tone="ok">{text.restoreReady(plan.file)}</Notice>
          <ul className="list-disc space-y-1.5 pl-5 text-small text-ink-2">
            {text.restoreSteps.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ul>
          <UnreadableKeys plan={plan} />
        </div>
      )}
      {action.isError && !wrong && (
        <Notice tone="danger" live>
          {failure(t, error)}
        </Notice>
      )}
      <Button
        type="submit"
        variant={plan && !plan.locked ? 'danger' : 'primary'}
        icon={
          plan === null ? UploadSimpleIcon : plan.locked ? LockKeyIcon : ClockCounterClockwiseIcon
        }
        loading={isPending}
        disabled={file === null || code === '' || (plan?.locked && passphrase === '')}
        className={wideButton}
      >
        {plan === null
          ? isPending
            ? text.restoreSending
            : text.restoreSend
          : plan.locked
            ? isPending
              ? t.backups.restore.unlocking
              : t.backups.restore.unlock
            : isPending
              ? t.backups.restore.starting
              : unreadableKinds(t, plan).length > 0
                ? t.backups.restore.anyway
                : text.restoreStart}
      </Button>
      <Button variant="ghost" onClick={cancel} disabled={isPending} className="w-full">
        {text.createInstead}
      </Button>
    </form>
  )
}

/**
 * While Polyfin restores the backup and starts again: once it answers, the page reloads on the
 * sign-in when an administrator exists, and tells the restore failed otherwise.
 */
function Restoring() {
  const { t } = useI18n()
  const [failed, setFailed] = useState(false)
  useRestartWatch(() => {
    void fetchStatus()
      .then((status) => {
        if (status.setupRequired) setFailed(true)
        else window.location.reload()
      })
      .catch(() => window.location.reload())
  })
  if (failed) {
    return (
      <div className="flex flex-col gap-4">
        <Notice tone="danger" live>
          {t.setup.restoreFailed}
        </Notice>
        <Button variant="secondary" onClick={() => window.location.reload()} className="w-full">
          {t.setup.createInstead}
        </Button>
      </div>
    )
  }
  return (
    <p className="flex items-center gap-3 text-small text-ink-2" aria-live="polite">
      <Spinner size={20} /> {t.setup.restoreRestoring}
    </p>
  )
}
