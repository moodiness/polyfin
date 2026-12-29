import { ListBulletsIcon, MagnifyingGlassIcon, TerminalIcon } from '@phosphor-icons/react'
import { useQuery } from '@tanstack/react-query'
import {
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react'
import { Link, Navigate, useLocation, useParams } from 'react-router'
import { fetchSettings, fetchVariables, queryKeys, type Settings } from '@/api'
import { PageLayout } from '@/app/PageLayout'
import {
  isSettingsSection,
  settingsNavigation,
  settingsPath,
  settingsSections,
  type SettingsSectionId,
} from '@/app/navigation'
import NotFoundRoute from '@/features/home/NotFoundRoute'
import { errorMessage } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import {
  Button,
  EmptyState,
  InlineError,
  Modal,
  Row,
  RowList,
  scaledPx,
  searchable,
  SectionNav,
  SettingHelp,
  Skeleton,
  SkeletonText,
  useMenuFocus,
} from '@/ui'
import { rangeText } from './bounds'
import { settingEntries, variableAnchor, type SettingEntry } from './catalog'
import { matchesIn, searchTerms, settingsSearch } from './search'
import SectionForm from './SectionForm'
import { sectionFields } from './sections'

/**
 * `/settings/:section`: one section of the server settings. A link to a setting that moved to
 * another section (`/settings/general#moonfin-defaults`, now in Moonfin) opens it there.
 */
export default function SettingsRoute() {
  const { section } = useParams()
  const { hash } = useLocation()
  if (!isSettingsSection(section)) return <NotFoundRoute />
  const anchor = settingAnchor(hash)
  const home = anchor === '' ? undefined : settingEntries.find((entry) => entry.anchor === anchor)
  if (home !== undefined && home.section !== section) {
    return <Navigate to={settingsPath(home.section, anchor)} replace />
  }
  return <SettingsPage section={section} />
}

/** How long a setting opened by its anchor stays highlighted. */
const flashFor = 2_000
const sections = new Map(settingsSections.map((item) => [item.id, item]))

function settingAnchor(hash: string) {
  try {
    return decodeURIComponent(hash.slice(1))
  } catch {
    return ''
  }
}

function SettingsPage({ section }: { section: SettingsSectionId }) {
  const { t } = useI18n()
  const text = t.settingsPage
  const settings = useQuery({
    queryKey: queryKeys.settings,
    queryFn: ({ signal }) => fetchSettings(signal),
  })
  const [search, setSearch] = useState('')
  const location = useLocation()
  const searching = search.trim() !== ''

  // Browsers can scroll a focused field into view between beforeinput and input. Record the
  // position before typing, and restore it only when clearing the search on this same page.
  const searchField = useRef<HTMLInputElement>(null)
  const origin = useRef<{ location: typeof location; top: number } | null>(null)
  useLayoutEffect(() => {
    const field = searchField.current
    if (searching || !field) return
    const saved = origin.current
    origin.current = null
    if (saved?.location === location) window.scrollTo({ top: saved.top, behavior: 'instant' })
    const remember = () => {
      origin.current = { location, top: window.scrollY }
    }
    field.addEventListener('beforeinput', remember)
    return () => field.removeEventListener('beforeinput', remember)
  }, [location, searching])

  // Opening a setting (from the search, the palette or a link) ends the search.
  const [opened, setOpened] = useState(location)
  if (opened !== location) {
    setOpened(location)
    setSearch('')
  }

  // A setting's anchor scrolls to it once its section is drawn, and highlights it for a moment.
  const loaded = settings.data !== undefined
  useEffect(() => {
    if (!loaded || location.hash === '') return
    const target = document.getElementById(settingAnchor(location.hash))
    if (target === null) return
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    target.scrollIntoView({ block: 'center', behavior: still ? 'auto' : 'smooth' })
    target
      .querySelector<HTMLElement>(
        '[data-setting-head], input, textarea, [role="combobox"], button[role="switch"]',
      )
      ?.focus({ preventScroll: true })
    target.dataset.flash = ''
    const timer = setTimeout(() => delete target.dataset.flash, flashFor)
    return () => {
      clearTimeout(timer)
      delete target.dataset.flash
    }
  }, [loaded, location.hash, location.key])

  const current = sections.get(section)!
  const groups = settingsNavigation(t)
  const lede = sectionLede(t, section, settings.data)

  return (
    <PageLayout
      title={t.settings.title}
      lede={t.settings.description}
      nav={
        <SectionNav
          label={t.nav.settingsSectionsLabel}
          items={groups}
          // While the results show, no section is the one shown.
          current={searching ? null : undefined}
          search={{
            ref: searchField,
            value: search,
            onChange: setSearch,
            placeholder: text.searchPlaceholder,
            hint: text.searchHint,
            mobileAction: <SectionPicker groups={groups} current={searching ? null : section} />,
          }}
        />
      }
    >
      {searching && (
        <SearchResults query={search.trim()} settings={settings.data} field={searchField} />
      )}
      <div hidden={searching}>
        <header className="max-md:pt-4">
          <h2 className="text-h2 text-ink">{t.nav.settingsSections[current.key]}</h2>
          {lede !== undefined && (
            <SettingHelp
              key={current.key}
              id={`${current.key}-lede`}
              lines="lede"
              className="mt-1 max-w-measure text-lead text-ink-2"
            >
              {lede}
            </SettingHelp>
          )}
        </header>
        {settings.isPending ? (
          <div aria-busy="true" aria-label={t.common.loading} className="mt-5 space-y-1.5">
            <SkeletonText lines={1} className="mb-3 w-56" />
            {[0, 1, 2, 3].map((index) => (
              <Skeleton key={index} className="h-[3.375rem] w-full rounded-row" />
            ))}
          </div>
        ) : settings.isError ? (
          <InlineError
            className="mt-8"
            onRetry={() => void settings.refetch()}
            retrying={settings.isFetching}
          >
            {errorMessage(t, settings.error)}
          </InlineError>
        ) : (
          <SectionForm
            key={section}
            section={section}
            initial={settings.data}
            searching={searching}
          >
            {sectionFields[section]}
          </SectionForm>
        )}
      </div>
    </PageLayout>
  )
}

/** A direct route to every section, even from the bottom of a long form on a phone. */
function SectionPicker({
  groups,
  current,
}: {
  groups: ReturnType<typeof settingsNavigation>
  current: SettingsSectionId | null
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const id = useId()
  const location = useLocation()
  const menu = useRef<HTMLElement>(null)
  useEffect(() => setOpen(false), [location])
  useMenuFocus(menu, open)
  return (
    <>
      <Button
        icon={ListBulletsIcon}
        aria-haspopup="dialog"
        aria-expanded={open}
        title={t.nav.settingsSectionsLabel}
        onClick={() => setOpen(true)}
        className="min-h-11 md:hidden max-[23rem]:w-11"
      >
        <span className="max-[23rem]:sr-only">{t.settingsPage.browseSections}</span>
      </Button>
      <Modal open={open} onClose={() => setOpen(false)} title={t.nav.settingsSectionsLabel}>
        {open && (
          <nav
            ref={menu}
            aria-label={t.nav.settingsSectionsLabel}
            className="space-y-2.5 px-3 pb-3"
          >
            {groups.map((group) => (
              <div key={group.id} role="group" aria-labelledby={`${id}-${group.id}`}>
                <h3
                  id={`${id}-${group.id}`}
                  className="mb-1 px-2 text-micro font-semibold text-ink-3"
                >
                  {group.label}
                </h3>
                <div className="flex flex-wrap gap-1">
                  {group.items.map(({ id, to, label }) => {
                    const Icon = sections.get(id)!.icon
                    return (
                      <Link
                        key={id}
                        to={to}
                        aria-current={id === current ? 'page' : undefined}
                        onClick={() => setOpen(false)}
                        className="flex min-h-11 max-w-full flex-[1_1_45%] items-center gap-2 rounded-chip bg-s1 px-2.5 py-1 text-control leading-snug font-medium text-ink-2 focus-lit-row hover:bg-s2 hover:text-ink aria-[current]:font-semibold aria-[current]:text-ink aria-[current]:current-row max-[23rem]:flex-auto"
                      >
                        <Icon size="1.125rem" className="shrink-0" aria-hidden="true" />
                        <span className="min-w-0 hyphenate">{label}</span>
                      </Link>
                    )
                  })}
                </div>
              </div>
            ))}
          </nav>
        )}
      </Modal>
    </>
  )
}

/** The line under a section's title; some say where files go, from the settings. */
function sectionLede(
  t: Messages,
  section: SettingsSectionId,
  settings:
    | Pick<
        Settings,
        | 'recording'
        | 'recordingsFolder'
        | 'recordingsFolderDefault'
        | 'backups'
        | 'backupFolder'
        | 'backupFolderDefault'
      >
    | undefined,
): string | undefined {
  const s = t.settings
  const ledes = t.settingsPage.ledes
  switch (section) {
    case 'general':
      return ledes.general
    case 'moonfin':
      return ledes.moonfin
    case 'pre-rolls':
      return ledes.prerolls
    case 'playback':
      return ledes.playback
    case 'versions':
      return ledes.versions
    case 'conversion':
      return s.conversion.description
    case 'content':
      return ledes.content
    case 'catalogs':
      return ledes.catalogs
    case 'thumbnails':
      return s.thumbnailsHelp
    case 'security':
      return ledes.security
    case 'tracking':
      return s.tracking.description
    case 'live-tv':
      return ledes.liveTv
    case 'recordings':
      return settings?.recording
        ? s.recordingsFolder(settings.recordingsFolder || settings.recordingsFolderDefault)
        : undefined
    case 'dlna':
      return s.dlna.description
    case 'torrents':
      return s.torrents.description
    case 'backups':
      return settings?.backups
        ? s.backupsFolder(settings.backupFolder || settings.backupFolderDefault)
        : undefined
    case 'notifications':
      return ledes.notifications
    case 'web-player':
      return s.webPlayerHelp
    case 'diagnostics':
      return ledes.diagnostics
  }
}

// Within each kind of match, keep the order of the sections and the fields on their pages.
const orderedEntries = settingsSections.flatMap(({ id }) =>
  settingEntries.filter((entry) => entry.section === id),
)

function SearchResults({
  query,
  settings,
  field,
}: {
  query: string
  settings: Settings | undefined
  field: RefObject<HTMLInputElement | null>
}) {
  const { t, language } = useI18n()
  const bounds = settings?.bounds
  const find = useMemo(
    () =>
      settingsSearch(
        orderedEntries,
        t,
        (name, scale) => rangeText(bounds?.[name], language, scale),
        (id) => t.nav.settingsSections[sections.get(id)!.key],
      ),
    [t, language, bounds],
  )
  // Typing can start far down a form. The keyboard can also shrink the visible part of the
  // page after results appear. Leave the page alone if the first match already fits.
  const heading = useRef<HTMLHeadingElement>(null)
  useLayoutEffect(() => {
    const title = heading.current
    if (!title) return
    const viewport = window.visualViewport
    const reveal = () => title.scrollIntoView({ block: 'start', behavior: 'instant' })
    const resize = () => {
      if (document.activeElement !== field.current) return
      // A toolbar can resize the viewport while scrolling through matches. Don't jump back.
      const top = viewport?.offsetTop ?? 0
      if (title.getBoundingClientRect().top < top) return
      const first = title.parentElement?.querySelector('a') ?? title
      if (first.getBoundingClientRect().bottom > top + (viewport?.height ?? window.innerHeight)) {
        reveal()
      }
    }
    if (title.getBoundingClientRect().top < (viewport?.offsetTop ?? 0) + scaledPx(64)) reveal()
    else resize()
    const view = viewport ?? window
    view.addEventListener('resize', resize)
    return () => view.removeEventListener('resize', resize)
  }, [query, field])
  const text = t.settingsPage
  const variables = useQuery({
    queryKey: queryKeys.variables,
    queryFn: ({ signal }) => fetchVariables(signal),
    staleTime: Infinity,
  })
  const words = searchTerms(query, t.nav.settings)
  const trail = (id: SettingsSectionId) =>
    t.nav.trail(t.nav.settings, t.nav.settingsSections[sections.get(id)!.key])
  const matches = [
    ...find(words).map(({ entry, label, excerpt }) => ({
      key: `${entry.section}:${entry.anchor}`,
      title: <Marked text={label} words={words} />,
      trail: trail(entry.section),
      excerpt,
      value: settingValue(entry, settings, t, language),
      icon: sections.get(entry.section)!.icon,
      to: settingsPath(entry.section, entry.anchor),
    })),
    ...(variables.data ?? [])
      .filter(({ name }) => {
        if (words.length === 1 && words[0] === '#' + variableAnchor(name)) return true
        const key = searchable(name)
        return words.length > 0 && words.every((word) => key.includes(word))
      })
      .map((variable) => ({
        key: `variable:${variable.name}`,
        title: <Marked text={variable.name} words={words} />,
        trail: `${trail('diagnostics')} › ${text.variableHint}`,
        excerpt: undefined,
        value: undefined,
        icon: TerminalIcon,
        to: settingsPath('diagnostics', variableAnchor(variable.name)),
      })),
  ]

  return (
    // Even a single result needs room to scroll above an overlay keyboard. The search, strip
    // and page padding already take up about 12rem. Keep the field above the heading in view.
    <section
      aria-labelledby="settings-search-title"
      className="max-md:min-h-[calc(100dvh-12rem)] max-md:pt-2"
    >
      <h2
        ref={heading}
        id="settings-search-title"
        role="status"
        className="mb-4 scroll-mt-12 text-h3 text-ink max-md:mb-2 max-md:scroll-mt-24"
      >
        {text.results(matches.length)}
      </h2>
      {matches.length === 0 ? (
        <EmptyState icon={MagnifyingGlassIcon} title={text.noMatch}>
          {text.noMatchHelp}
        </EmptyState>
      ) : (
        <RowList aria-label={text.results(matches.length)}>
          {matches.map((match) => (
            <Row
              key={match.key}
              leading={match.icon}
              title={match.title}
              meta={
                <>
                  <span className="min-w-0 hyphenate">{match.trail}</span>
                  {match.excerpt !== undefined && (
                    <span className="line-clamp-1 basis-full text-ink-2">
                      <Marked text={match.excerpt} words={words} />
                    </span>
                  )}
                </>
              }
              trailing={
                match.value === undefined ? undefined : (
                  <span className="block max-w-[min(14rem,24vw)] truncate">{match.value}</span>
                )
              }
              to={match.to}
            />
          ))}
        </RowList>
      )}
    </section>
  )
}

/** The words of a text that matched the search, marked. */
function Marked({ text, words }: { text: string; words: readonly string[] }) {
  const parts: ReactNode[] = []
  let last = 0
  for (const [start, end] of matchesIn(text, words)) {
    parts.push(text.slice(last, start))
    parts.push(
      <mark key={start} className="rounded-[0.25rem] bg-link/25 text-ink">
        {text.slice(start, end)}
      </mark>,
    )
    last = end
  }
  parts.push(text.slice(last))
  return <>{parts}</>
}

/** A setting's value as a result shows it: On or Off, a number, a text; nothing while empty. */
function settingValue(
  entry: SettingEntry,
  settings: Settings | undefined,
  t: Messages,
  language: string,
): string | undefined {
  if (entry.setting === undefined || settings === undefined) return undefined
  const value: unknown = settings[entry.setting]
  if (typeof value === 'boolean') return value ? t.ui.on : t.ui.off
  if (typeof value === 'number') return new Intl.NumberFormat(language).format(value)
  if (typeof value === 'string' && value !== '') return value
  return undefined
}
