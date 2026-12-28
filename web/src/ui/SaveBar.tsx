import { CheckIcon } from '@phosphor-icons/react'
import {
  createContext,
  use,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '@/i18n'
import { Button } from './Button'
import { cx } from './cx'
import { FieldError, revealPhoneField } from './Field'
import { watchViewport } from './viewport'

/**
 * The place of the unsaved dock on a split page: an element under the section list, which
 * `PageLayout` provides. On a wide screen a SaveBar moves into it; without it, the SaveBar draws
 * itself where it is, and on a phone it is a bar along the bottom (see SaveBar).
 */
export const DockSlotContext = createContext<HTMLElement | null>(null)

// A phone on its side can be wide enough for a sidebar with little height for the dock.
const phone = '(width < 48rem), (pointer: coarse) and (height < 30rem)'

function subscribePhone(onChange: () => void) {
  const query = matchMedia(phone)
  query.addEventListener('change', onChange)
  return () => query.removeEventListener('change', onChange)
}

// Keep the last control reachable even when a translated label wraps or a save error appears.
// Only move the page on focus and layout changes, never while the user scrolls past a field.
function fitPhoneForm(anchor: HTMLElement, bar: HTMLElement, shown: boolean) {
  const form = anchor.closest('form')
  if (!form) return
  let visibleTop = 0
  let visibleBottom = 0

  const reveal = () => {
    const field = document.activeElement
    if (
      !field ||
      !form.contains(field) ||
      !field.matches('input, textarea, select, :focus-visible')
    )
      return
    revealPhoneField(field, anchor)
  }

  const reserve = (bottom: number) => {
    visibleBottom = bottom
    anchor.style.height = `${window.innerHeight - bottom + visibleTop}px`
  }
  const stop = watchViewport(({ top, bottom, height }, change) => {
    // If the user scrolled away, a browser toolbar opening or closing should not pull them back.
    const rect = change === 'height' ? document.activeElement?.getBoundingClientRect() : null
    const inView = rect && rect.top < visibleBottom && rect.bottom > visibleTop
    bar.style.setProperty('--keyboard', `${bottom}px`)
    bar.style.setProperty('--visible-height', `${height}px`)
    visibleTop = top
    reserve(shown ? bar.offsetTop : top + height)
    if (change === 'layout' || inView) reveal()
  })
  const observer = new ResizeObserver(() => {
    if (!shown || visibleBottom === bar.offsetTop) return
    reserve(bar.offsetTop)
    reveal()
  })
  if (shown) observer.observe(bar)
  form.addEventListener('focusin', reveal)
  return () => {
    stop()
    observer.disconnect()
    form.removeEventListener('focusin', reveal)
    anchor.style.removeProperty('height')
  }
}

/**
 * The unsaved dock of a form page (a settings section, a user, a source's options): "2 changes",
 * Discard changes and Save. It shows while there are changes and stays out of the way otherwise.
 * - On a split page it docks under the section list (see DockSlotContext), clear of every row.
 * - Elsewhere it sticks to the bottom of the form, at its end, so the last row scrolls clear.
 * - On a phone it is a bar along the bottom; the form keeps room under its last row for it. The
 *   bar moves to the end of the page's `main` (or of its dialog): an ancestor's transform, such as
 *   the one an entrance animation leaves, would otherwise hold it at that ancestor's foot.
 *
 * Put it inside the `<form>`, once per page: its Save button submits that form, even from the
 * dock or the bar (`form` attribute).
 */
export function SaveBar({
  dirty,
  saving,
  changes,
  onDiscard,
  error,
  saveLabel,
  savingLabel,
  note,
}: {
  /** Whether the form differs from what is saved. */
  dirty: boolean
  /** While the save runs. */
  saving: boolean
  /** How many settings differ from what is saved: "2 changes". Without it, "Unsaved changes". */
  changes?: number
  /** Puts the form back as saved; the "Discard changes" button shows only with it. */
  onDiscard?: () => void
  /** A save error not tied to one setting. Setting errors go under their row. */
  error?: string
  /** Defaults to the shared "Save". */
  saveLabel?: string
  /** Defaults to the shared "Saving…". */
  savingLabel?: string
  /** A line under the count while there are changes: "Applied to the next playback." */
  note?: ReactNode
}) {
  const { t } = useI18n()
  const slot = use(DockSlotContext)
  const anchor = useRef<HTMLDivElement>(null)
  const bar = useRef<HTMLDivElement>(null)
  const isPhone = useSyncExternalStore(subscribePhone, () => matchMedia(phone).matches)
  const ownId = useId()
  const [formId, setFormId] = useState<string | undefined>(undefined)
  const [phoneHost, setPhoneHost] = useState<HTMLElement | null>(null)
  const shown = dirty || saving
  const docked = slot !== null && !isPhone
  const host = isPhone ? phoneHost : slot

  // The dock may leave the form's DOM: its Save button names the form by id.
  useLayoutEffect(() => {
    const at = anchor.current
    setPhoneHost(at?.closest('dialog') ?? at?.closest('main') ?? document.body)
    const form = at?.closest('form')
    if (!form) return
    if (form.id === '') form.id = `form-${ownId.replace(/[^a-zA-Z0-9_-]/g, '')}`
    setFormId(form.id)
  }, [ownId])

  useLayoutEffect(() => {
    if (!isPhone || !host || !anchor.current || !bar.current) return
    return fitPhoneForm(anchor.current, bar.current, shown)
  }, [host, isPhone, shown])

  const count = changes === undefined ? t.ui.unsaved : t.ui.changes(changes)
  const action = isPhone
    ? 'min-h-[44px]! min-w-0 whitespace-normal! text-balance max-[24rem]:px-2!'
    : docked
      ? 'w-full'
      : ''

  const discard = onDiscard && (
    <Button
      size="sm"
      onClick={onDiscard}
      disabled={saving}
      className={cx(action, !isPhone && !docked && 'justify-self-start')}
    >
      {t.ui.discard}
    </Button>
  )

  const save = (
    <Button
      type="submit"
      form={host ? formId : undefined}
      variant="primary"
      size="sm"
      icon={CheckIcon}
      loading={saving}
      disabled={!shown}
      className={cx(action, isPhone && !onDiscard && 'col-end-[-1]')}
    >
      {saving ? (savingLabel ?? t.common.saving) : (saveLabel ?? t.common.save)}
    </Button>
  )

  const dock = (
    <div
      ref={bar}
      inert={!shown}
      className={cx(
        'z-30 rounded-panel raised transition-[translate,opacity] duration-500 ease-nuit motion-reduce:transition-none',
        // The slot of a split page takes no clicks: the shown dock takes its own.
        shown
          ? 'pointer-events-auto translate-y-0 opacity-100'
          : 'pointer-events-none translate-y-8 opacity-0',
        // A bar along the bottom of a phone.
        isPhone
          ? 'fixed inset-x-2.5 bottom-[calc(var(--keyboard,0px)+max(0.625rem,env(safe-area-inset-bottom)))] grid grid-cols-2 gap-1.5 p-1.5 min-[24rem]:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)] min-[32rem]:grid-cols-[minmax(0,1fr)_auto_auto]'
          : 'gap-x-2 gap-y-2.5 px-2.5 pt-3 pb-2.5',
        // A card at the end of the form: Discard and Save side by side. Docked under the section
        // list, the column is too narrow for both in most languages: one column, Save first and
        // full width, Discard under it.
        docked && 'grid w-full grid-cols-1',
        !isPhone &&
          !docked &&
          (shown
            ? 'sticky bottom-7 mt-8 ml-auto grid w-max min-w-[16rem] grid-cols-[1fr_auto]'
            : 'hidden'),
      )}
    >
      <div
        className={cx(
          'flex min-w-0 items-center pl-2 font-semibold text-ink',
          isPhone
            ? 'gap-2 text-small max-[32rem]:col-span-full'
            : 'col-span-full gap-2.5 text-control',
        )}
      >
        <span aria-hidden="true" className="size-2 shrink-0 rounded-full bg-link" />
        <span className="min-w-0">{count}</span>
      </div>
      {!isPhone && note !== undefined && (
        <p className="col-span-full -mt-1.5 pl-6.5 text-small text-ink-2">{note}</p>
      )}
      {docked ? (
        <>
          {save}
          {discard}
        </>
      ) : (
        <>
          {discard ?? (!isPhone && <span />)}
          {save}
        </>
      )}
      {error && (
        <div
          className={cx(
            'col-span-full min-w-0 px-2 pt-1 wrap-anywhere',
            isPhone && 'max-h-[calc(var(--visible-height,100dvh)/4)] overflow-y-auto',
          )}
        >
          <FieldError>{error}</FieldError>
        </div>
      )}
    </div>
  )

  return (
    <>
      <div ref={anchor} data-phone-space={isPhone || undefined} aria-hidden="true" />
      {/* Says the count as it changes, and "All changes saved" once a save went through. */}
      <p aria-live="polite" className="sr-only">
        {shown ? count : t.ui.allSaved}
      </p>
      {host ? createPortal(dock, host) : dock}
    </>
  )
}
