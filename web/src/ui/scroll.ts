import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useState,
  type RefCallback,
  type RefObject,
} from 'react'
import { scaledPx } from './cx'

/**
 * Keep the active option in view when moving through a list or when the keyboard shrinks it.
 * The list is positioned so its options' offsets are local. Only scroll the list itself.
 */
export function useActiveInView(list: RefObject<HTMLElement | null>, activeId: string | undefined) {
  useLayoutEffect(() => {
    const scroller = list.current
    if (!scroller || !activeId) return
    const reveal = () => {
      const item = document.getElementById(activeId)
      if (!item) return
      const end = item.offsetTop + item.offsetHeight
      if (item.offsetTop < scroller.scrollTop) {
        scroller.scrollTop = item.offsetTop - scaledPx(10)
      } else if (end > scroller.scrollTop + scroller.clientHeight) {
        scroller.scrollTop = end - scroller.clientHeight + scaledPx(10)
      }
    }
    reveal()
    const resized = new ResizeObserver(reveal)
    resized.observe(scroller)
    return () => resized.disconnect()
  }, [list, activeId])
}

/**
 * Once a phone menu opens, start at the current page. In the main menu its area comes first,
 * followed by the more specific link. After a rotation follow the link the user has focused.
 */
export function useMenuFocus(ref: RefObject<HTMLElement | null>, open: boolean) {
  useEffect(() => {
    const menu = ref.current
    if (!open || !menu) return
    const links = menu.querySelectorAll<HTMLAnchorElement>('a[aria-current="page"]')
    links[links.length - 1]?.focus({ preventScroll: true })
    const reveal = () => {
      const link = document.activeElement
      if (link instanceof HTMLAnchorElement && menu.contains(link)) {
        link.scrollIntoView({ block: 'nearest', behavior: 'instant' })
      }
    }
    reveal()
    window.addEventListener('resize', reveal)
    return () => window.removeEventListener('resize', reveal)
  }, [ref, open])
}

/**
 * Scrolls a sideways row (tabs on a phone) so that its current item shows, without ever scrolling
 * the page vertically as `scrollIntoView` would.
 */
function keepCurrentInView(row: HTMLElement) {
  if (row.scrollWidth <= row.clientWidth) return
  const current = row.querySelector<HTMLElement>('[aria-current], [aria-selected="true"]')
  if (!current) return
  const bounds = row.getBoundingClientRect()
  const item = current.getBoundingClientRect()
  const margin = scaledPx(16)
  if (item.left < bounds.left) row.scrollLeft -= bounds.left - item.left + margin
  else if (item.right > bounds.right) row.scrollLeft += item.right - bounds.right + margin
}

/**
 * Marks a row that scrolls sideways with `data-more-start` and `data-more-end` while items lie
 * past that edge, so that the `scroll-fade` utility fades the edge: the cue that the row scrolls.
 * Follows scrolling, resizing and items coming and going. A tab or section strip also keeps
 * the current item in view on selection and resize, without undoing a swipe on every render.
 */
export function useScrollFade(ref: RefObject<HTMLElement | null>, { followCurrent = false } = {}) {
  useEffect(() => {
    const row = ref.current
    if (!row) return
    const update = () => {
      const hidden = row.scrollWidth - row.clientWidth
      row.toggleAttribute('data-more-start', hidden > 1 && row.scrollLeft > 1)
      row.toggleAttribute('data-more-end', hidden > 1 && row.scrollLeft < hidden - 1)
    }
    const layout = () => {
      if (followCurrent) keepCurrentInView(row)
      update()
    }
    const resized = new ResizeObserver(layout)
    const observeAll = () => {
      resized.disconnect()
      resized.observe(row)
      for (const item of row.children) resized.observe(item)
      layout()
    }
    const changed = new MutationObserver((changes) => {
      if (changes.some((change) => change.type === 'childList')) observeAll()
      else layout()
    })
    observeAll()
    changed.observe(
      row,
      followCurrent
        ? {
            childList: true,
            subtree: true,
            characterData: true,
            attributeFilter: ['aria-current', 'aria-selected'],
          }
        : { childList: true },
    )
    row.addEventListener('scroll', update, { passive: true })
    return () => {
      resized.disconnect()
      changed.disconnect()
      row.removeEventListener('scroll', update)
    }
  }, [ref, followCurrent])
}

/**
 * Whether an element shows on screen, for what is worth reading again only while it is seen: give
 * the callback as its ref.
 */
export function useOnScreen<T extends Element>(): [RefCallback<T>, boolean] {
  const [onScreen, setOnScreen] = useState(false)
  const ref = useCallback((element: T | null) => {
    if (!element) return
    const observer = new IntersectionObserver(([entry]) =>
      setOnScreen(entry?.isIntersecting ?? false),
    )
    observer.observe(element)
    return () => observer.disconnect()
  }, [])
  return [ref, onScreen]
}
