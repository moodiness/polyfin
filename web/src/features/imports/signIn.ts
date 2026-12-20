import { useMutation } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useRef, useState } from 'react'

/**
 * A connection belongs to the form that requested it. Abort requests when the form changes.
 * The per-call callbacks also detach on reset or unmount if an answer is already on its way.
 */
export function useImportReader<Request, Result>(
  read: (request: Request, signal: AbortSignal) => Promise<Result>,
  onRead: (result: Result) => void,
  stayConnected?: boolean,
) {
  const active = useRef<AbortController | null>(null)
  const request = useMutation({
    mutationFn: ({ value, signal }: { value: Request; signal: AbortSignal }) => read(value, signal),
    mutationKey: ['import-reader', stayConnected],
    gcTime: 0,
  })

  function abort() {
    active.current?.abort()
    active.current = null
  }
  useEffect(() => abort, [stayConnected])

  function reset() {
    abort()
    request.reset()
  }

  function submit(value: Request, onError?: () => void) {
    if (active.current) return
    active.current = new AbortController()
    request.mutate(
      { value, signal: active.current.signal },
      {
        onSuccess: onRead,
        onError,
        onSettled: () => {
          active.current = null
        },
      },
    )
  }

  return {
    error: request.error,
    isError: request.isError,
    isPending: request.isPending,
    submit,
    reset,
  }
}

/**
 * A Plex or Stremio sign-in waits for approval on another page. Poll only after the previous
 * request finished. Cancel immediately, even when dropping the server's sign-in takes longer.
 */
export function useLinkSignIn<Link extends object, Account extends object>(
  start: (signal: AbortSignal) => Promise<Link>,
  poll: (signal: AbortSignal) => Promise<Account | { pending: true }>,
  onRead: (account: Account) => void,
  delay: number,
) {
  const [link, setLink] = useState<Link | null>(null)
  const [failure, setFailure] = useState<unknown>(null)
  const create = useImportReader((_: void, signal) => start(signal), setLink)
  const pending = useRef<AbortController | null>(null)
  const check = useEffectEvent(poll)
  const received = useEffectEvent(onRead)

  function begin() {
    if (link !== null) return
    setFailure(null)
    create.submit()
  }

  function clear() {
    pending.current?.abort()
    create.reset()
    setLink(null)
    setFailure(null)
  }

  useEffect(() => {
    if (link === null) return
    const request = new AbortController()
    pending.current = request
    const { signal } = request
    async function once() {
      if (signal.aborted) return
      try {
        const answer = await check(signal)
        if (signal.aborted) return
        if ('pending' in answer) timer = setTimeout(once, delay)
        else {
          setLink(null)
          received(answer)
        }
      } catch (error) {
        if (signal.aborted) return
        setLink(null)
        setFailure(error)
      }
    }
    let timer = setTimeout(once, delay)
    return () => {
      request.abort()
      clearTimeout(timer)
    }
  }, [link, delay])

  return { link, begin, starting: create.isPending, failure: create.error ?? failure, clear }
}
