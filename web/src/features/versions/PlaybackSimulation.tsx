import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  fetchMyDevices,
  fetchUserDevices,
  previewTitleVersions,
  queryKeys,
  type PlaybackNetwork,
} from '@/api'
import { formatBitrate } from '@/format'
import { useI18n } from '@/i18n'
import { Button, Field, InlineError, Modal, Select, SkeletonRows } from '@/ui'

type Props = { user: string; id: string }

export default function PlaybackSimulation(props: Props) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button onClick={() => setOpen(true)}>{t.devices.simulate}</Button>
      {open && (
        <Modal open title={t.devices.simulate} onClose={() => setOpen(false)}>
          <div className="px-5 pb-5">
            <Simulation {...props} />
          </div>
        </Modal>
      )}
    </>
  )
}

function Simulation({ user, id }: Props) {
  const { t, language } = useI18n()
  const text = t.devices
  const devices = useQuery({
    queryKey: user ? queryKeys.userDevices(user) : queryKeys.myDevices,
    queryFn: ({ signal }) => (user ? fetchUserDevices(user, signal) : fetchMyDevices(signal)),
  })
  const [selected, select] = useState('')
  const [network, setNetwork] = useState<PlaybackNetwork>('home')
  const device = devices.data?.find((d) => d.id === selected) ?? devices.data?.[0]
  const preview = useQuery({
    queryKey: [...queryKeys.titleVersions(id, user), 'preview', device?.id, network],
    queryFn: ({ signal }) => previewTitleVersions(id, user, device?.id ?? '', network, signal),
    enabled: !!device,
    gcTime: 0,
    retry: false,
  })
  if (devices.isPending) return <SkeletonRows rows={2} label={t.common.loading} />
  if (devices.isError)
    return <InlineError error={devices.error} onRetry={() => void devices.refetch()} />
  if (!device) return <p>{text.empty}</p>
  const result = preview.data
  const source = result?.sources.find((s) => s.streams.some((v) => v.place === 1))
  const first = source?.streams.find((v) => v.place === 1)
  const budget = result?.preview
  return (
    <div className="space-y-4">
      <Field label={text.device}>
        <Select
          value={device.id}
          options={devices.data.map((d) => ({
            label: d.deviceName + ' · ' + d.client,
            value: d.id,
          }))}
          onValue={select}
        />
      </Field>
      <Field label={text.network}>
        <Select<PlaybackNetwork>
          value={network}
          options={[
            { value: 'home', label: text.home },
            { value: 'remote', label: text.remote },
          ]}
          onValue={setNetwork}
        />
      </Field>
      <div aria-live="polite" className="space-y-2">
        {preview.isPending ? (
          <SkeletonRows rows={2} label={t.common.loading} />
        ) : preview.isError ? (
          <InlineError error={preview.error} onRetry={() => void preview.refetch()} />
        ) : (
          <>
            <h3 className="font-semibold">{text.first}</h3>
            <p className="wrap-anywhere">
              {first && source
                ? [first.name || first.filename, source.name].filter(Boolean).join(' · ')
                : text.none}
            </p>
            <div className="text-small text-ink-2">
              {budget && budget.target > 0 && (
                <p>
                  {text.target} · {formatBitrate(budget.target, language)}
                </p>
              )}
              {budget && budget.measured > 0 && (
                <p>
                  {text.measured} · {formatBitrate(budget.measured, language)}
                </p>
              )}
            </div>
            {!!result?.pending && (
              <Button loading={preview.isFetching} onClick={() => void preview.refetch()}>
                {t.account.requests.refresh}
              </Button>
            )}
          </>
        )}
      </div>
    </div>
  )
}
