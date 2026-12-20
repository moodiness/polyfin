import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  clearMapping,
  setMapping,
  type CatalogTarget,
  type GuideMapping,
  type MappingItem,
  type Scope,
} from '@/api'
import { errorMessage } from '@/format'
import { useI18n, type Messages } from '@/i18n'
import { Badge, Button, FieldError } from '@/ui'
import GuidePicker from './GuidePicker'

/** How a channel's mapping reads: the guide channel, or none, and whether it was set by hand. */
export function MappingText({ mapping }: { mapping: GuideMapping | null }) {
  const { t } = useI18n()
  const text = t.lineup.mapping
  if (mapping === null || mapping.guideChannelId === null) {
    return (
      <span className="inline-flex flex-wrap items-center gap-1.5">
        <span className="text-ink-3">{text.none}</span>
        {mapping?.manual && <Badge tone="accent">{text.manualNone}</Badge>}
      </span>
    )
  }
  return (
    <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span className="font-semibold text-ink">
        {mapping.guideChannelName ?? mapping.guideChannelId}
      </span>
      <span className="figures text-micro break-all text-ink-3">{mapping.guideChannelId}</span>
      <Badge tone={mapping.manual ? 'accent' : 'neutral'}>
        {mapping.manual ? text.manual : text.automatic}
      </Badge>
    </span>
  )
}

/**
 * One channel's Change, which opens under it, full width, the choice of its guide channel, with
 * "No guide" and, once set by hand, "Back to automatic" beside Cancel.
 */
export function MappingControls({
  scope,
  target,
  channelId,
  channelName,
  mapping,
  onChanged,
}: {
  scope: Scope
  target: CatalogTarget
  channelId: string
  channelName: string
  mapping: GuideMapping | null
  onChanged: (item: MappingItem) => void
}) {
  const { t } = useI18n()
  const text = t.lineup.mapping
  const [picking, setPicking] = useState(false)
  const change = useMutation({
    mutationFn: (guide: { guideId: string; guideChannelId: string } | null | 'automatic') =>
      guide === 'automatic'
        ? clearMapping(scope, target, channelId)
        : setMapping(scope, target, channelId, guide),
    onSuccess: (item) => {
      setPicking(false)
      onChanged(item)
    },
  })
  const busy = change.isPending
  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        aria-expanded={picking}
        aria-label={text.changeLabel(channelName)}
        disabled={busy}
        onClick={() => {
          change.reset()
          setPicking((open) => !open)
        }}
      >
        {text.change}
      </Button>
      {change.isError && (
        <div className="w-full">
          <FieldError>{errorMessage(t, change.error)}</FieldError>
        </div>
      )}
      {picking && (
        <div className="w-full">
          <GuidePicker
            scope={scope}
            target={target}
            channelName={channelName}
            busy={busy}
            onPick={(channel) =>
              change.mutate({ guideId: channel.guideId, guideChannelId: channel.id })
            }
            onCancel={() => {
              if (!busy) change.reset()
              setPicking(false)
            }}
            actions={
              <>
                {!(mapping?.manual && mapping.guideChannelId === null) && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    aria-label={text.noGuideLabel(channelName)}
                    onClick={() => change.mutate(null)}
                  >
                    {text.noGuide}
                  </Button>
                )}
                {mapping?.manual && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    aria-label={text.automaticLabel(channelName)}
                    onClick={() => change.mutate('automatic')}
                  >
                    {text.backToAutomatic}
                  </Button>
                )}
              </>
            }
          />
        </div>
      )}
    </>
  )
}

/** The words of a mapping, for a message saying what changed. */
export function mappingWords(t: Messages, item: MappingItem): string {
  const mapping = item.mapping
  if (mapping === null || mapping.guideChannelId === null) return t.lineup.mapping.none
  return mapping.guideChannelName ?? mapping.guideChannelId
}
