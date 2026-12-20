import { CaretRightIcon, MagnifyingGlassIcon } from '@phosphor-icons/react'
import {
  createContext,
  use,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { useNavigate } from 'react-router'
import { useSessionUser } from '@/app/session'
import { loadSettingsMessages, useI18n } from '@/i18n'
import { cx, Kbd, useToast } from '@/ui'
import './navigationEntries'
import { paletteSources, type PaletteEntry } from './registry'
import { paletteSearch } from './search'

// Each area registers its entries in `src/features/<area>/palette.ts`; loading them here is all
// it takes for the palette to offer them. They load on the palette's first opening, not with the
// app, as do the actions: the settings' entries bring the settings catalog and two languages'
// words for it, and read the settings' names in the language shown, which Settings' messages
// hold; the actions bring the English verbs.
const areaEntries = [
  ...Object.values(import.meta.glob('/src/features/*/palette.ts')),
  () => import('./actionEntries'),
  loadSettingsMessages,
]

const PaletteContext = createContext<() => void>(() => {})

/** Opens the command palette, for a search button. */
export function useOpenPalette(): () => void {
  return use(PaletteContext)
}

/** Whether a key press happens while typing, where "/" must stay a character. */
function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return (
    target.isContentEditable ||
    target.matches('input:not([type=checkbox],[type=radio],[type=button]), textarea, select')
  )
}

/**
 * Holds the command palette of the signed-in shell, and its shortcuts: ⌘K or Ctrl K anywhere,
 * and "/" outside a text field.
 */
export function CommandPaletteProvider({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  // Drawn once the areas' entries are in: each source is a hook, so the list of them must not
  // change while the palette is drawn.
  const [ready, setReady] = useState(false)
  useEffect(() => {
    if (!open || ready) return
    // Imports and language downloads cache successful loads. A failure
    // must let the next opening retry, even after a change of account.
    let active = true
    void Promise.all(areaEntries.map((load) => load())).then(
      () => {
        if (active) setReady(true)
      },
      () => {
        if (!active) return
        setOpen(false)
        toast(t.errors.generic, { tone: 'danger' })
      },
    )
    return () => {
      active = false
    }
  }, [open, ready, t, toast])

  useEffect(() => {
    function onKeyDown(event: globalThis.KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setOpen((current) => !current)
        return
      }
      if (
        event.key === '/' &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.altKey &&
        !isTyping(event.target) &&
        // Not over another modal (a dialog or the phone menu).
        document.querySelector('dialog[open]') === null
      ) {
        event.preventDefault()
        setOpen(true)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [])

  return (
    <PaletteContext value={() => setOpen(true)}>
      {children}
      {ready && <CommandPalette open={open} onClose={() => setOpen(false)} />}
    </PaletteContext>
  )
}

function CommandPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const element = dialog.current
    if (!element) return
    if (open && !element.open) element.showModal()
    if (!open && element.open) element.close()
  }, [open])

  return (
    <dialog
      ref={dialog}
      aria-label={t.palette.label}
      onCancel={(event) => {
        event.preventDefault()
        onClose()
      }}
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
      className="raised mx-auto mt-[14vh] w-[42.5rem] max-w-[calc(100vw-1.5rem)] overflow-hidden rounded-panel p-0 text-ink backdrop:bg-scrim backdrop:backdrop-blur-[6px] open:animate-pop max-md:mt-3"
    >
      {open && <PaletteBody onClose={onClose} />}
    </dialog>
  )
}

/** Keep the source hooks above the input so typing and navigation cannot re-run them. */
function PaletteBody({ onClose }: { onClose: () => void }) {
  const { t } = useI18n()
  const user = useSessionUser()
  const entries = paletteSources().flatMap((source) => source.use({ t, user }))
  return <PaletteResults entries={entries} onClose={onClose} />
}

function PaletteResults({ entries, onClose }: { entries: PaletteEntry[]; onClose: () => void }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const id = useId()
  const list = useRef<HTMLDivElement>(null)
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState(0)

  const search = useMemo(() => paletteSearch(entries), [entries])
  const groups = useMemo(() => search(query), [query, search])
  const flat = useMemo(() => groups.flatMap((group) => group.entries), [groups])
  const current = Math.min(selected, Math.max(0, flat.length - 1))
  const optionId = (index: number) => `${id}-option-${index}`

  // The selected entry stays in view as the arrows move through the list.
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [current])

  function go(entry: PaletteEntry | undefined) {
    if (!entry) return
    onClose()
    void navigate(entry.to)
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (flat.length === 0) return
      const step = event.key === 'ArrowDown' ? 1 : -1
      setSelected((current + step + flat.length) % flat.length)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      go(flat[current])
    }
  }

  let index = -1
  return (
    <>
      <div className="m-3 flex h-16 items-center gap-3.5 rounded-field bg-s2 px-5">
        <MagnifyingGlassIcon size="1.375rem" aria-hidden="true" className="shrink-0 text-ink-2" />
        <input
          autoFocus
          type="text"
          role="combobox"
          aria-expanded="true"
          aria-controls={`${id}-list`}
          aria-activedescendant={flat.length > 0 ? optionId(current) : undefined}
          aria-autocomplete="list"
          aria-label={t.palette.input}
          placeholder={t.palette.placeholder}
          autoComplete="off"
          spellCheck={false}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value)
            setSelected(0)
          }}
          onKeyDown={onKeyDown}
          className="h-full min-w-0 flex-1 bg-transparent text-lead text-ink outline-none placeholder:text-ink-3 focus-visible:outline-none"
        />
        <Kbd>{t.palette.escape}</Kbd>
      </div>
      <div
        ref={list}
        id={`${id}-list`}
        role="listbox"
        aria-label={t.palette.label}
        className="max-h-[min(28.75rem,60dvh)] overflow-y-auto px-3 pb-3"
      >
        {flat.length === 0 ? (
          <p className="px-4 py-10 text-center text-body text-ink-2">
            {t.palette.empty(query.trim())}
          </p>
        ) : (
          groups.map((group) => (
            <div key={group.group} role="group" aria-labelledby={`${id}-${group.group}`}>
              <p
                id={`${id}-${group.group}`}
                className="px-4 pt-4 pb-2 text-small font-semibold text-ink-2"
              >
                {t.palette.groups[group.group]}
              </p>
              {group.entries.map((entry) => {
                index += 1
                const position = index
                const isSelected = position === current
                return (
                  <div
                    key={entry.id}
                    id={optionId(position)}
                    role="option"
                    aria-selected={isSelected}
                    onMouseMove={() => {
                      if (!isSelected) setSelected(position)
                    }}
                    onClick={() => go(entry)}
                    className={cx(
                      'flex min-h-15 cursor-pointer items-center gap-4 rounded-choice px-4 py-2 transition-[background-color,color] duration-220 ease-nuit',
                      isSelected ? 'lit' : 'text-ink',
                    )}
                  >
                    <entry.icon
                      size="1.375rem"
                      aria-hidden="true"
                      className="shrink-0 text-ink-2"
                    />
                    <span className="min-w-0 flex-1 truncate text-body font-semibold">
                      {entry.label}
                    </span>
                    {entry.hint && (
                      <span className="max-w-[45%] shrink-0 truncate text-small text-ink-3">
                        {entry.hint}
                      </span>
                    )}
                    <CaretRightIcon
                      size="1.25rem"
                      aria-hidden="true"
                      className="shrink-0 text-ink-3"
                    />
                  </div>
                )
              })}
            </div>
          ))
        )}
      </div>
      <div className="flex gap-6 px-6 pt-1 pb-4 text-micro text-ink-3 max-md:hidden">
        <span className="inline-flex items-center gap-1.5">
          <Kbd>↑</Kbd>
          <Kbd>↓</Kbd>
          {t.palette.choose}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <Kbd>↵</Kbd>
          {t.palette.open}
        </span>
      </div>
    </>
  )
}
