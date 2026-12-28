import { WarningCircleIcon } from '@phosphor-icons/react'
import { createContext, use, useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import { cx } from './cx'
import { visibleArea } from './viewport'

type FieldContextValue = {
  /** The id of the control, which the label points to. */
  id: string
  /** The ids of the help and error texts, for `aria-describedby`. */
  describedBy: string | undefined
  invalid: boolean
}

const FieldContext = createContext<FieldContextValue | null>(null)

/**
 * The label, help and error of the Field around a control. TextInput, NumberInput, Select,
 * Textarea and Switch read it, so they need no `id` of their own inside a Field.
 */
export function useField(): FieldContextValue | null {
  return use(FieldContext)
}

/** Find the error associated with this control among its help and previous value. */
export function fieldError(field: Element) {
  if (!field.matches('[aria-invalid="true"]')) return
  return field
    .getAttribute('aria-describedby')
    ?.split(' ')
    .map((id) => document.getElementById(id))
    .find((element) => element?.getAttribute('role') === 'alert')
}

/** The space at the end of a phone form includes its save bar and keyboard. */
export function revealPhoneField(field: Element, space: HTMLElement) {
  const sections = space.closest('main')?.querySelector<HTMLElement>('[data-section-bar]')
  const pinned =
    sections && getComputedStyle(sections).position === 'sticky' ? sections.offsetHeight : 0
  const view = visibleArea(window.innerHeight, window.visualViewport)
  const top = Math.max(view.top, pinned) + 8
  const bottom = view.top + window.innerHeight - space.offsetHeight - 16
  const rect = field.getBoundingClientRect()
  // Let the browser track the caret in an editor taller than the space left.
  if (rect.height > bottom - top && rect.bottom > top && rect.top < bottom) return
  const message = fieldError(field)?.getBoundingClientRect()
  const end = message && message.bottom - rect.top <= bottom - top ? message.bottom : rect.bottom
  const delta = rect.top < top ? rect.top - top : Math.max(0, end - bottom)
  if (delta) window.scrollBy({ top: delta, behavior: 'instant' })
}

/** Return to the first field rejected by a save, even when the submit button is outside the form. */
export function useFormError(error: unknown) {
  const form = useRef<HTMLFormElement>(null)
  useLayoutEffect(() => {
    if (!error) return
    const field = form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    if (!field?.getClientRects().length) return
    // Enter submits without moving focus. The error still needs to fit above the save bar.
    const space = form.current?.querySelector<HTMLElement>('[data-phone-space]')
    field.focus({ preventScroll: true })
    if (space) return revealPhoneField(field, space)
    field.scrollIntoView({ block: 'center', behavior: 'instant' })
    if (field.closest('dialog')) {
      fieldError(field)?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
    }
  }, [error])
  return form
}

/** Joins `aria-describedby` ids, dropping empty ones. */
export function describedBy(...ids: (string | undefined)[]): string | undefined {
  const joined = ids.filter(Boolean).join(' ')
  return joined === '' ? undefined : joined
}

export type FieldProps = {
  /** The visible label. Use sentence case, no colon. */
  label: ReactNode
  /** A short explanation under the control: range, default, consequence. */
  help?: ReactNode
  /** The error under the control, from validation or the server. Marks the control invalid. */
  error?: ReactNode
  /** Hides the label visually (it stays for screen readers), when the context already names it. */
  hideLabel?: boolean
  /** Something at the end of the label row, such as a StatusPill or an "optional" word. */
  aside?: ReactNode
  /** Puts the help between the label and the control, as settings rows do. */
  helpFirst?: boolean
  /** One control: TextInput, NumberInput, Select, Textarea, or a row holding one. */
  children: ReactNode
  className?: string
}

/**
 * A labelled control with its help and error. The control gets its id and `aria-describedby`
 * from the Field, so a click on the label focuses it and screen readers read the help:
 *
 *   <Field label={t.users.name} help={t.common.nameRule} error={nameError}>
 *     <TextInput value={name} onValue={setName} />
 *   </Field>
 */
export function Field({
  label,
  help,
  error,
  hideLabel = false,
  aside,
  helpFirst = false,
  children,
  className,
}: FieldProps) {
  const id = useId()
  const helpId = help ? `${id}-help` : undefined
  const errorId = error ? `${id}-error` : undefined
  const helpText = help && (
    <p id={helpId} className={cx('max-w-measure text-small text-ink-2', helpFirst && '-mt-0.5')}>
      {help}
    </p>
  )
  return (
    <FieldContext
      value={{ id, describedBy: describedBy(helpId, errorId), invalid: Boolean(error) }}
    >
      <div className={cx('flex min-w-0 flex-col gap-1.5', className)}>
        <div className={cx('flex items-center justify-between gap-3', hideLabel && 'sr-only')}>
          <label htmlFor={id} className={fieldLabel}>
            {label}
          </label>
          {aside}
        </div>
        {helpFirst && helpText}
        {children}
        {!helpFirst && helpText}
        {error && <FieldError id={errorId}>{error}</FieldError>}
      </div>
    </FieldContext>
  )
}

/** The look of a control's label: 17 px, semibold, softer than the value typed under it. */
export const fieldLabel = 'text-small font-semibold text-ink-2'

/** An error under a control, with its icon. Field draws it; use it alone only outside a Field. */
export function FieldError({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} role="alert" className="flex items-start gap-2 text-small font-medium text-danger">
      <WarningCircleIcon size="1.25rem" aria-hidden="true" className="mt-px shrink-0" />
      <span>{children}</span>
    </p>
  )
}
