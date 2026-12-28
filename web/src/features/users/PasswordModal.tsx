import { KeyIcon } from '@phosphor-icons/react'
import { useId, useState, type FormEvent } from 'react'
import { ApiError, type User } from '@/api'
import { useSessionUser } from '@/app/session'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Button, Field, Modal, TextInput, useFormError, useToast } from '@/ui'
import { useUserPatch } from './shared'

/** The refusals of the current password, shown under its field. */
const currentPasswordErrors = ['password_required', 'wrong_password']

/**
 * A new password for the user, set at once; it signs out their Jellyfin devices. Opened from the
 * user's page and from the "…" menu of their row in the list. One's own, from a session the web
 * client's sign-in opened, needs the current one too.
 */
export default function PasswordModal({
  user,
  open,
  onClose,
}: {
  user: User
  open: boolean
  onClose: () => void
}) {
  const { t } = useI18n()
  const toast = useToast()
  const formId = useId()
  const self = useSessionUser()
  const asksCurrent = self.fromDevice && self.id === user.id
  const [password, setPassword] = useState('')
  const [currentPassword, setCurrentPassword] = useState('')
  const resetPassword = useUserPatch(user)
  const form = useFormError(resetPassword.error)
  const failure = resetPassword.isError ? errorMessage(t, resetPassword.error) : undefined
  const currentError =
    resetPassword.error instanceof ApiError &&
    currentPasswordErrors.includes(resetPassword.error.code)
      ? failure
      : undefined
  const error = currentError === undefined ? failure : undefined

  function close() {
    resetPassword.reset()
    setPassword('')
    setCurrentPassword('')
    onClose()
  }

  return (
    <Modal
      open={open}
      onClose={close}
      title={t.users.resetPassword}
      width={520}
      footer={
        <>
          <Button variant="ghost" onClick={close}>
            {t.common.cancel}
          </Button>
          <Button
            variant="primary"
            type="submit"
            form={formId}
            icon={KeyIcon}
            loading={resetPassword.isPending}
          >
            {resetPassword.isPending ? t.common.saving : t.users.resetPassword}
          </Button>
        </>
      }
    >
      <form
        ref={form}
        id={formId}
        noValidate
        className="space-y-4 p-5"
        onSubmit={(event: FormEvent<HTMLFormElement>) => {
          event.preventDefault()
          resetPassword.mutate(asksCurrent ? { password, currentPassword } : { password }, {
            onSuccess: () => {
              toast(t.users.passwordReset)
              close()
            },
          })
        }}
      >
        {asksCurrent && (
          <Field
            label={t.account.currentPassword}
            help={t.account.ownerPassword}
            error={currentError}
          >
            <TextInput
              type="password"
              revealable
              value={currentPassword}
              onValue={(value) => {
                resetPassword.reset()
                setCurrentPassword(value)
              }}
              autoComplete="current-password"
              required
              invalid={currentError !== undefined}
            />
          </Field>
        )}
        <Field
          label={t.users.newPassword}
          help={`${t.common.passwordRule} ${t.users.resetPasswordHelp}`}
          error={error}
        >
          <TextInput
            type="password"
            revealable
            value={password}
            onValue={(value) => {
              resetPassword.reset()
              setPassword(value)
            }}
            autoComplete="new-password"
            required
            invalid={error !== undefined}
          />
        </Field>
      </form>
    </Modal>
  )
}
