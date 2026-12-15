import { useId, useState, type FormEvent } from 'react'
import { ApiError } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Button, Field, Modal, Notice, TextInput } from '@/ui'

/** The refusals of the password itself, shown under its field. */
const passwordErrors = ['password_required', 'wrong_password']

/**
 * Asks the account's password before a change only its owner may make, from a session the web
 * client's sign-in opened (see `SessionUser.fromDevice`), which stands for its token alone.
 * `onPassword` makes the change; `error` is its failure, and `onEdit` is called as the password is
 * typed again, for the failure to be cleared.
 */
export default function OwnerPassword({
  title,
  action,
  pending,
  error,
  onPassword,
  onEdit,
  onClose,
}: {
  title: string
  action: string
  pending: boolean
  error: Error | null
  onPassword: (password: string) => void
  onEdit: () => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const formId = useId()
  const [password, setPassword] = useState('')
  const failure = error === null ? undefined : errorMessage(t, error)
  const fieldError =
    error instanceof ApiError && passwordErrors.includes(error.code) ? failure : undefined

  return (
    <Modal
      open
      onClose={onClose}
      title={title}
      width={520}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button
            variant="primary"
            type="submit"
            form={formId}
            loading={pending}
            disabled={password === ''}
          >
            {action}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        noValidate
        className="space-y-4 p-5"
        onSubmit={(event: FormEvent<HTMLFormElement>) => {
          event.preventDefault()
          onPassword(password)
        }}
      >
        <p className="text-control text-ink-2">{t.account.ownerPassword}</p>
        <Field label={t.account.currentPassword} error={fieldError}>
          <TextInput
            type="password"
            revealable
            value={password}
            onValue={(next) => {
              onEdit()
              setPassword(next)
            }}
            autoComplete="current-password"
            autoFocus
            required
            invalid={fieldError !== undefined}
          />
        </Field>
        {failure !== undefined && fieldError === undefined && (
          <Notice tone="danger" live>
            {failure}
          </Notice>
        )}
      </form>
    </Modal>
  )
}
