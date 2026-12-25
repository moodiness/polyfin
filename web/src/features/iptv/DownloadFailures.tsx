import { useI18n } from '@/i18n'
import { RelativeTime } from '@/ui'

/** A failed download can leave the last successful list or guide in use.
 * Some views already give the next attempt alongside the last success.
 */
export function DownloadFailures({ count, nextAt }: { count: number; nextAt?: string | null }) {
  const { language, t } = useI18n()
  if (!(count > 0)) return null
  return (
    <span className="block figures">
      {t.iptv.failures}
      {t.common.colon} {count.toLocaleString(language)}
      {nextAt && (
        <>
          {' · '}
          {t.iptv.nextFetch}
          {t.common.colon} <RelativeTime iso={nextAt} />
        </>
      )}
    </span>
  )
}
