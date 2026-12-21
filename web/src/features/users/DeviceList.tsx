import {
  SlidersHorizontalIcon,
  BrowserIcon,
  DevicesIcon,
  SignOutIcon,
  TelevisionIcon,
} from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  ApiError,
  queryClient,
  queryKeys,
  saveDevicePlayback,
  type Device,
  type DevicePlayback,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import {
  Button,
  ConfirmDialog,
  Checkbox,
  Field,
  NumberInput,
  Modal,
  EmptyState,
  InlineError,
  Notice,
  Row,
  RowList,
  SkeletonRows,
  useToast,
  RelativeTime,
} from '@/ui'

export type DeviceListProps = {
  userId?: string
  /** The query key of the list; it is refreshed after a sign-out. */
  queryKey: readonly unknown[]
  /** Loads the devices. */
  load: (signal: AbortSignal) => Promise<Device[]>
  /** Signs one device out. */
  signOut: (deviceId: string) => Promise<void>
}

/** A rough kind of device from its name and app, for the row's icon only. */
function deviceIcon(device: Device) {
  const words = `${device.deviceName} ${device.client}`.toLowerCase()
  if (/\btv\b|television|télé/.test(words)) return TelevisionIcon
  if (/web|browser|firefox|chrome|safari|edge/.test(words)) return BrowserIcon
  return DevicesIcon
}

/**
 * The Jellyfin devices signed in as one user, each with a Sign out action asked in a dialog.
 * Used on a user's page and on My account.
 */
export default function DeviceList({ queryKey, load, signOut, userId }: DeviceListProps) {
  const { t } = useI18n()
  const toast = useToast()
  const [editing, setEditing] = useState<Device | null>(null)
  const [asked, setAsked] = useState<Device | null>(null)
  const devices = useQuery({ queryKey, queryFn: ({ signal }) => load(signal) })
  const mutation = useMutation({
    mutationFn: (device: Device) => signOut(device.id),
    onSuccess: (_data, device) => {
      setAsked(null)
      toast(t.devices.signedOut(device.deviceName))
    },
    onSettled: (_data, error) => {
      // A 404 means the device is already gone: refresh either way.
      if (error === null || (error instanceof ApiError && error.status === 404)) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })

  if (devices.isPending) return <SkeletonRows rows={2} boxed label={t.common.loading} />
  if (devices.isError) {
    return (
      <InlineError onRetry={() => void devices.refetch()} retrying={devices.isFetching}>
        {errorMessage(t, devices.error)}
      </InlineError>
    )
  }

  return (
    <div className="space-y-3">
      {mutation.isError && asked === null && (
        <Notice tone="danger">{errorMessage(t, mutation.error)}</Notice>
      )}
      {devices.data.length === 0 ? (
        <EmptyState icon={DevicesIcon} title={t.devices.empty}>
          {t.users.devicesEmptyHelp}
        </EmptyState>
      ) : (
        <RowList compact aria-label={t.users.devicesTitle}>
          {devices.data.map((device) => (
            <Row
              key={device.id}
              leading={deviceIcon(device)}
              title={device.deviceName}
              meta={
                <span className="truncate">
                  {device.client} {device.clientVersion}
                  {/* On a phone the time moves here, as the right column hides. */}
                  <span className="sm:hidden">
                    {', '}
                    <RelativeTime iso={device.lastActivityAt} />
                  </span>
                </span>
              }
              trailing={
                <div className="flex flex-wrap items-center justify-end gap-1 sm:gap-3">
                  <div className="text-right text-small max-sm:hidden">
                    <p className="text-ink-2">
                      <span className="sr-only">{t.devices.lastActivity} </span>
                      <RelativeTime iso={device.lastActivityAt} />
                    </p>
                    <p className="figures text-micro break-all text-ink-3">
                      <span className="sr-only">{t.devices.address} </span>
                      {device.remoteAddress}
                    </p>
                  </div>
                  {device.playback && (
                    <Button
                      size="sm"
                      icon={SlidersHorizontalIcon}
                      aria-label={`${t.devices.playback} · ${device.deviceName}`}
                      onClick={() => setEditing(device)}
                    >
                      {t.devices.playback}
                    </Button>
                  )}
                  <Button
                    variant="ghost"
                    size="sm"
                    icon={SignOutIcon}
                    aria-label={`${t.devices.signOut}: ${device.deviceName}`}
                    loading={mutation.isPending && mutation.variables.id === device.id}
                    onClick={() => {
                      mutation.reset()
                      setAsked(device)
                    }}
                  >
                    {t.devices.signOut}
                  </Button>
                </div>
              }
            />
          ))}
        </RowList>
      )}
      {editing?.playback && (
        <PlaybackDialog
          device={editing}
          initial={editing.playback}
          user={userId}
          close={() => setEditing(null)}
        />
      )}
      <ConfirmDialog
        open={asked !== null}
        onClose={() => setAsked(null)}
        onConfirm={() => asked && mutation.mutate(asked)}
        title={t.devices.signOut}
        confirmLabel={t.devices.signOut}
        busy={mutation.isPending}
        error={mutation.isError ? errorMessage(t, mutation.error) : undefined}
      >
        {asked && t.devices.signOutConfirm(asked.deviceName)}
      </ConfirmDialog>
    </div>
  )
}

function PlaybackDialog({
  device,
  initial,
  user,
  close,
}: {
  device: Device
  initial: DevicePlayback
  user?: string
  close: () => void
}) {
  const { t } = useI18n()
  const toast = useToast()
  const [draft, setDraft] = useState(initial)
  const networks = ['home', 'remote'] as const
  const valid = (n: number) => Number.isInteger(n) && n >= 0 && n <= 1000
  const save = useMutation({
    mutationFn: () => saveDevicePlayback(device.id, draft, user),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.myDevices })
      if (user) void queryClient.invalidateQueries({ queryKey: queryKeys.userDevices(user) })
      void queryClient.invalidateQueries({ queryKey: ['title-versions'] })
      toast(t.devices.saved)
      close()
    },
  })
  const text = t.devices
  return (
    <Modal
      open
      onClose={save.isPending ? undefined : close}
      title={
        <span className="line-clamp-2 wrap-anywhere">
          {text.playback + ' · ' + device.deviceName}
        </span>
      }
      footer={
        <>
          <Button disabled={save.isPending} onClick={close}>
            {t.common.cancel}
          </Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!networks.every((key) => valid(draft[key].maxMbps))}
            onClick={() => save.mutate()}
          >
            {t.common.save}
          </Button>
        </>
      }
    >
      <div className="space-y-5 px-5 pb-5">
        <p className="text-small text-ink-2">{text.limitHelp}</p>
        {networks.map((key) => {
          const profile = draft[key]
          return (
            <fieldset key={key} className="min-w-0 space-y-3" disabled={save.isPending}>
              <legend className="font-semibold">{text[key]}</legend>
              <Field label={text.limit} error={valid(profile.maxMbps) ? undefined : text.limitHelp}>
                <NumberInput
                  min={0}
                  max={1000}
                  step={1}
                  value={Number.isNaN(profile.maxMbps) ? null : profile.maxMbps}
                  suffix="Mbps"
                  onValue={(value) =>
                    setDraft({ ...draft, [key]: { ...profile, maxMbps: value ?? NaN } })
                  }
                />
              </Field>
              <Checkbox
                checked={profile.adaptive}
                label={text.adaptive}
                onChange={(adaptive) => setDraft({ ...draft, [key]: { ...profile, adaptive } })}
              />
            </fieldset>
          )
        })}
        <p className="text-small text-ink-2">{text.adaptiveHelp}</p>
        {save.isError && <Notice tone="danger">{errorMessage(t, save.error)}</Notice>}
      </div>
    </Modal>
  )
}
