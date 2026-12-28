import { XIcon } from '@phosphor-icons/react'
import { useEffect, useId, useRef, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '@/i18n'
import { Button, IconButton } from './Button'
import { cx, rem } from './cx'
import { FieldError, fieldError } from './Field'
import { watchViewport } from './viewport'

/**
 * Opens a native `<dialog>` as a modal while `open` is true: the page behind is inert, the focus
 * stays inside, and Escape or a click on the backdrop calls `onClose`. The focus returns to where
 * it was when it closes.
 */
export function useModal(open: boolean, onClose?: () => void): RefObject<HTMLDialogElement | null> {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const element = dialog.current
    if (!element) return
    if (open && !element.open) element.showModal()
    if (!open && element.open) element.close()
    if (!open) return
    return watchViewport(({ top, bottom, height }, change) => {
      element.style.insetBlock = `${top}px ${bottom}px`
      element.style.setProperty('--visible-height', `${height}px`)
      // When the header and footer would squeeze the form out, scroll the whole panel.
      element.toggleAttribute('data-short', height < 256)
      const field = document.activeElement
      if (
        change !== 'pan' &&
        field &&
        element.contains(field) &&
        field.matches('input, textarea, select')
      ) {
        field.scrollIntoView({ block: 'nearest', behavior: 'instant' })
        fieldError(field)?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
      }
    })
  }, [open])
  useEffect(() => {
    const element = dialog.current
    if (!element) return
    function onCancel(event: Event) {
      event.preventDefault()
      onClose?.()
    }
    function onClick(event: MouseEvent) {
      if (event.target === element) onClose?.()
    }
    element.addEventListener('cancel', onCancel)
    element.addEventListener('click', onClick)
    return () => {
      element.removeEventListener('cancel', onCancel)
      element.removeEventListener('click', onClick)
    }
  }, [onClose])
  return dialog
}

export type ConfirmDialogProps = {
  open: boolean
  /** Called on cancel, Escape, a click outside, and after nothing else: close it here. */
  onClose: () => void
  /** Called on the confirm button. Close the dialog once the action succeeds. */
  onConfirm: () => void
  /** A question naming the thing: "Delete the user sam?" */
  title: ReactNode
  /** What happens, in plain words: "Their devices are signed out. This cannot be undone." */
  children?: ReactNode
  /** The action, as a verb: "Delete". */
  confirmLabel: string
  /** Defaults to the shared "Cancel". */
  cancelLabel?: string
  /** `danger` (red button) for destructive actions, `primary` otherwise. */
  tone?: 'danger' | 'primary'
  /** While the action runs: the confirm button spins and Escape still cancels. */
  busy?: boolean
  /** The error of the action, shown in the dialog so it can be tried again. */
  error?: string
}

/**
 * Asks before an action that cannot be undone or that disconnects someone. The focus starts on
 * Cancel, the safe choice.
 */
export function ConfirmDialog({
  open,
  onClose,
  onConfirm,
  title,
  children,
  confirmLabel,
  cancelLabel,
  tone = 'danger',
  busy = false,
  error,
}: ConfirmDialogProps) {
  const { t } = useI18n()
  const dialog = useModal(open, onClose)
  const titleId = useId()
  const bodyId = useId()
  // In the body, wherever it is declared: the page's spacing and entrance motion stay off it, and
  // a list or a table never holds a dialog.
  return createPortal(
    <dialog
      ref={dialog}
      aria-labelledby={titleId}
      aria-describedby={children ? bodyId : undefined}
      className="m-auto max-h-[calc(var(--visible-height,100dvh)-1.5rem)] w-[min(27.5rem,calc(100vw-1.5rem))] overflow-y-auto overscroll-contain rounded-panel p-0 text-ink raised backdrop:bg-scrim backdrop:backdrop-blur-[6px] open:animate-modal"
    >
      <div className="px-5 pt-5 pb-4">
        <h2 id={titleId} className="text-group text-ink">
          {title}
        </h2>
        {children && (
          <div id={bodyId} className="mt-2 text-body text-ink-2">
            {children}
          </div>
        )}
        {error && (
          <div className="mt-3">
            <FieldError>{error}</FieldError>
          </div>
        )}
      </div>
      <div className="flex flex-wrap justify-end gap-2 px-5 pt-1 pb-5 max-sm:pb-4">
        <Button variant="ghost" onClick={onClose} autoFocus>
          {cancelLabel ?? t.common.cancel}
        </Button>
        <Button
          variant={tone === 'danger' ? 'danger' : 'primary'}
          className={tone === 'danger' ? 'bg-danger/14' : undefined}
          loading={busy}
          onClick={onConfirm}
        >
          {confirmLabel}
        </Button>
      </div>
    </dialog>,
    document.body,
  )
}

export type ModalProps = {
  open: boolean
  /** Omit while an action cannot be dismissed, such as a server restart. */
  onClose?: () => void
  /** The heading of the panel and its accessible name. */
  title: ReactNode
  /** Hides the title visually, when the content starts with its own header (the phone menu). */
  hideTitle?: boolean
  /** Width in px on screens wider than it; a phone gets the full width less a 12 px margin. */
  width?: number
  /** Buttons at the bottom (save, cancel). They stay put while the body scrolls. */
  footer?: ReactNode
  children: ReactNode
}

/** A field to type in: a text, password, number or search well, or a textarea. */
const firstTextField = [
  'input:not([type=hidden],[type=checkbox],[type=radio],[readonly],:disabled)',
  'textarea:not([readonly],:disabled)',
].join(',')

/**
 * A panel floating at the center of the page over a lightly blurred backdrop: the phone menu, a
 * form or an editor too large for a row. The header and footer stay put while the body scrolls.
 * The first text field takes focus when a form opens. Without one, the panel takes focus,
 * so Tab reaches the close button first when available.
 */
export function Modal({
  open,
  onClose,
  title,
  hideTitle = false,
  width = 480,
  footer,
  children,
}: ModalProps) {
  const { t } = useI18n()
  const dialog = useModal(open, onClose)
  const body = useRef<HTMLDivElement>(null)
  const titleId = useId()
  // After showModal, which gives the focus to the first control, the close button: a text field
  // takes it, else the panel. A field's autoFocus cannot do it: React runs it before the effect
  // that shows the dialog.
  useEffect(() => {
    if (!open) return
    const field = body.current?.querySelector<HTMLElement>(firstTextField)
    if (field) field.focus()
    else dialog.current?.focus()
  }, [open, dialog])
  return createPortal(
    <dialog
      ref={dialog}
      tabIndex={-1}
      aria-labelledby={titleId}
      style={{ width: `min(${rem(width)}, calc(100vw - 1.5rem))` }}
      className={cx(
        'm-auto max-h-[min(85dvh,calc(var(--visible-height,100dvh)-1.5rem))] max-w-none scroll-py-3 flex-col overflow-y-auto overscroll-contain rounded-panel p-0 text-ink raised outline-none open:not-data-short:flex open:animate-modal',
        'backdrop:bg-scrim backdrop:backdrop-blur-[6px]',
      )}
    >
      <div className="flex h-14 shrink-0 items-center justify-between gap-3 pr-3 pl-5">
        <h2 id={titleId} className={cx('text-group text-ink', hideTitle && 'sr-only')}>
          {title}
        </h2>
        {onClose && (
          <IconButton label={t.ui.close} icon={XIcon} onClick={onClose} className="ml-auto" />
        )}
      </div>
      <div ref={body} className="min-h-0 flex-1 scroll-py-3 overflow-y-auto overscroll-contain">
        {children}
      </div>
      {footer && (
        <div className="flex shrink-0 flex-wrap justify-end gap-2 px-5 py-3.5 shadow-[inset_0_1px_0_var(--color-line-2)] max-[24rem]:gap-1 max-[24rem]:p-2.5 max-[24rem]:[&>button]:px-2.5">
          {footer}
        </div>
      )}
    </dialog>,
    document.body,
  )
}
