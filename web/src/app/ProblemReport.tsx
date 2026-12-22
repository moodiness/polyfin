import { CaretRightIcon, CheckIcon, CopyIcon } from '@phosphor-icons/react'
import { useId, useRef, useState } from 'react'
import type { UpFrontMessages } from '@/i18n'
import { Button } from '@/ui'

/**
 * The details, folded under a quiet button: the report, and a button that copies it. Where the
 * browser refuses the clipboard (plain http on a local network), the report is selected instead.
 */
export function ProblemReport({
  words,
  content,
}: {
  words: UpFrontMessages['appError']
  content: string
}) {
  const [open, setOpen] = useState(false)
  const [copy, setCopy] = useState<'idle' | 'copied' | 'failed'>('idle')
  const text = useRef<HTMLPreElement>(null)
  const id = useId()

  async function copyReport() {
    try {
      await navigator.clipboard.writeText(content)
      setCopy('copied')
    } catch {
      setCopy('failed')
      if (text.current) window.getSelection()?.selectAllChildren(text.current)
    }
  }

  return (
    <div className="min-w-0">
      <Button
        variant="ghost"
        icon={CaretRightIcon}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="-ml-3.5 [&>svg]:transition-transform [&>svg]:duration-200 [&>svg]:ease-nuit aria-expanded:[&>svg]:rotate-90"
      >
        {words.details}
      </Button>
      <div id={id} hidden={!open} className="mt-3 max-w-[60rem] rounded-panel bg-s1 p-5 max-sm:p-4">
        <p className="mb-3 max-w-measure text-small text-ink-2">{words.privacy}</p>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button
            size="sm"
            icon={copy === 'copied' ? CheckIcon : CopyIcon}
            onClick={() => void copyReport()}
          >
            {words.copy}
          </Button>
          <p role="status" className="text-small text-ink-2">
            {copy === 'copied' ? words.copied : copy === 'failed' ? words.copyFailed : ''}
          </p>
        </div>
        <pre
          ref={text}
          className="mt-4 max-h-[45dvh] overflow-y-auto font-mono text-micro leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap text-ink-2"
        >
          {content}
        </pre>
      </div>
    </div>
  )
}
