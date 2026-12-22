import { ArrowClockwiseIcon, HouseIcon } from '@phosphor-icons/react'
import { use, useLayoutEffect, type ReactNode } from 'react'
import { isRouteErrorResponse, useRouteError } from 'react-router'
import { queryClient, queryKeys, type Status } from '@/api'
import { useShownLanguage, type UpFrontMessages } from '@/i18n'
import { Button, ButtonLink, cx, ExternalButtonLink, rem } from '@/ui'
import { ProblemReport } from './ProblemReport'
import { pageReport } from './report'
import { SubAreaContext } from './PageLayout'
import { pageFrame } from './shellParts'

type Words = UpFrontMessages['appError']

/**
 * The words when no language is shown, as when the language's own file could not load: English,
 * as in `en/common.ts`.
 */
const fallback: { words: Words } = {
  words: {
    title: 'This page could not be shown',
    description: 'Polyfin ran into an error while showing it. Reload to try again.',
    updatedTitle: 'Polyfin was updated',
    updatedDescription:
      'This tab still runs the version from before the update. Reload to use the new one.',
    reload: 'Reload',
    home: 'Back to the home page',
    details: 'Report a problem',
    privacy: 'Review these technical details before copying them. Nothing is sent automatically.',
    copy: 'Copy the details',
    copied: 'Details copied.',
    copyFailed: 'The details could not be copied. Select them and copy them by hand.',
    version: 'Version',
    address: 'Address',
    browser: 'Browser',
  },
}

/**
 * A file of the app that did not load: Chrome's, Firefox's and Safari's words for a page's file,
 * and Vite's for its styles. After an update, a tab still open asks for its version's files,
 * which are gone.
 */
const missingFile =
  /dynamically imported module|Importing a module script failed|Unable to preload CSS/i

/**
 * What happened in one sentence, Reload, the way home, and the details folded. A file of the app
 * gone after an update says so, without the error's words. `home` is the link to Home. The head
 * is a page's (PageHeader's title and lede), drawn here: the lede's More reads the messages, which
 * may be missing. In an area (Content, System), the area's sub-area words show under it, as on
 * its other pages, so that they lead to them; elsewhere, the head sits lower, as a dead end's.
 */
function ErrorView({ error, home }: { error: unknown; home: (words: Words) => ReactNode }) {
  const shown = useShownLanguage()
  const subArea = use(SubAreaContext)
  const claim = subArea?.claim
  useLayoutEffect(() => claim?.(), [claim])
  const words = shown?.t.appError ?? fallback.words
  const version = queryClient.getQueryData<Status>(queryKeys.status)?.version
  const isUpdate = error instanceof Error && missingFile.test(error.message)
  return (
    <div
      data-error-page={isUpdate ? 'updated' : 'error'}
      className={cx('animate-fade', !subArea && 'pt-10 max-md:pt-4')}
    >
      <header className="mb-7 max-md:mb-6">
        <h1 className="hyphenate text-h1 text-ink">
          {isUpdate ? words.updatedTitle : words.title}
        </h1>
        <p className="mt-1.5 max-w-measure text-lead text-ink-2">
          {isUpdate ? words.updatedDescription : words.description}
        </p>
        {subArea && <div className="mt-3">{subArea.words}</div>}
      </header>
      <div className="flex flex-wrap gap-3">
        <Button
          variant="primary"
          icon={ArrowClockwiseIcon}
          onClick={() => window.location.reload()}
        >
          {words.reload}
        </Button>
        {home(words)}
      </div>
      <div className="mt-6">
        <ProblemReport
          words={words}
          content={pageReport(
            version,
            error,
            isUpdate,
            isRouteErrorResponse(error) ? error.status : undefined,
          )}
        />
      </div>
    </div>
  )
}

/**
 * In place of a page that failed to draw, or whose file did not load: the shell stays, so the
 * top bar and the menu still lead elsewhere, and leaving the page clears the error.
 */
export function PageError() {
  const error = useRouteError()
  return (
    <ErrorView
      error={error}
      home={(words) => (
        <ButtonLink to="/" icon={HouseIcon}>
          {words.home}
        </ButtonLink>
      )}
    />
  )
}

/**
 * In place of the whole app, when its frame failed: the logo and name, as signed out, and the
 * error, with nothing else of the app's, and a plain link home, which loads the app anew. It also
 * draws outside the router and without a language, when the language's file did not load
 * (`main.tsx`).
 */
export function AppErrorScreen({ error }: { error: unknown }) {
  return (
    <div className="flex min-h-dvh flex-col">
      <header
        className={cx(
          pageFrame,
          'flex h-[6.25rem] items-center pt-[1.375rem] max-md:h-[4.75rem] max-md:pt-3',
        )}
      >
        <span className="flex shrink-0 items-center gap-3.5 text-[1.5rem] font-[650] tracking-[-0.01em] text-ink">
          <img
            src={`${import.meta.env.BASE_URL}polyfin.svg`}
            alt=""
            width={40}
            height={40}
            className="shrink-0"
            style={{ width: rem(40), height: rem(40) }}
          />
          <span className="max-md:sr-only">Polyfin</span>
        </span>
      </header>
      <main id="main" className="mx-auto w-full max-w-[880px] flex-1 px-5 pt-5 pb-20 max-md:pt-7">
        <ErrorView
          error={error}
          home={(words) => (
            <ExternalButtonLink href={import.meta.env.BASE_URL} icon={HouseIcon}>
              {words.home}
            </ExternalButtonLink>
          )}
        />
      </main>
    </div>
  )
}

/** The router's error in place of the whole app. */
export function AppError() {
  return <AppErrorScreen error={useRouteError()} />
}
