import { ArrowSquareOutIcon, NewspaperClippingIcon } from '@phosphor-icons/react'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { fetchStatus, queryKeys } from '@/api'
import { useSessionUser } from '@/app/session'
import { useI18n } from '@/i18n'
import { Badge, Button, ExternalButtonLink, Modal } from '@/ui'
import { historyKey, lastRead, releaseHistory, rememberRead, stableVersion } from './releaseHistory'

const releases = 'https://github.com/moodiness/polyfin/releases'

/** Home shares the server identity and version already followed by the shell. */
export function ReleaseNotes() {
  const user = useSessionUser()
  const { data } = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
    enabled: false,
  })
  if (!data?.serverId || !stableVersion(data.version)) return null
  const storageKey = historyKey(data.serverId, user.id)
  return (
    <History key={storageKey + ':' + data.version} storageKey={storageKey} running={data.version} />
  )
}

function History({ storageKey, running }: { storageKey: string; running: string }) {
  const { t } = useI18n()
  const text = t.dashboard.whatsNew
  const [seen, setSeen] = useState(() => lastRead(storageKey))
  const [open, setOpen] = useState(false)
  useEffect(() => {
    function changed(event: StorageEvent) {
      if (event.key === storageKey || event.key === null) setSeen(lastRead(storageKey))
    }
    window.addEventListener('storage', changed)
    return () => window.removeEventListener('storage', changed)
  }, [storageKey])
  const entries = useMemo(
    () => releaseHistory(text.highlights, running, seen),
    [text.highlights, running, seen],
  )
  function close() {
    setSeen(rememberRead(storageKey, running))
    setOpen(false)
  }

  return (
    <>
      <Button icon={NewspaperClippingIcon} aria-haspopup="dialog" onClick={() => setOpen(true)}>
        {text.title}
        {entries[0].unread && <Badge tone="accent">{text.new}</Badge>}
      </Button>
      <Modal
        open={open}
        title={text.title}
        width={560}
        onClose={close}
        footer={
          <>
            <ExternalButtonLink
              variant="ghost"
              href={releases}
              target="_blank"
              rel="noopener noreferrer"
              iconEnd={ArrowSquareOutIcon}
            >
              {text.all}
            </ExternalButtonLink>
            <Button onClick={close}>{t.ui.close}</Button>
          </>
        }
      >
        {open && (
          <ol className="divide-y divide-line-2 px-5">
            {entries.map(({ version, summary, unread }) => (
              <li key={version} className="py-4 first:pt-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="figures text-body font-semibold">Polyfin {version}</h3>
                  {version === running && <Badge>{text.installed}</Badge>}
                  {unread && <Badge tone="accent">{text.new}</Badge>}
                </div>
                {summary && <p className="my-2 text-body text-ink-2">{summary}</p>}
                <a
                  className="focus-lit inline-flex items-center gap-1 rounded-chip text-small font-medium text-link hover:underline"
                  href={releases + '/tag/v' + version}
                  target="_blank"
                  rel="noopener noreferrer"
                  aria-label={t.dashboard.overview.releaseNotes + ' ' + version}
                >
                  {t.dashboard.overview.releaseNotes}
                  <ArrowSquareOutIcon size="1rem" aria-hidden="true" />
                </a>
              </li>
            ))}
          </ol>
        )}
      </Modal>
    </>
  )
}
