/** Insets of the visible part of the window, in the coordinates of a fixed element. */
export function visibleArea(
  windowHeight: number,
  view: Pick<VisualViewport, 'height' | 'offsetTop' | 'scale'> | null,
) {
  // A pinch zoom also reduces the visible area. Leave the page in place so the user can pan it.
  if (!view || view.scale !== 1 || view.height <= 0) {
    return { top: 0, bottom: 0, height: windowHeight }
  }
  const height = Math.min(windowHeight, view.height)
  const top = Math.min(windowHeight - height, Math.max(0, view.offsetTop))
  return { top, bottom: windowHeight - height - top, height }
}

/**
 * A keyboard can cover part of the window or resize it. The browser can then pan the visible
 * area to the caret. Follow the pan without scrolling back to the field on every swipe.
 */
export function watchViewport(
  update: (area: ReturnType<typeof visibleArea>, change: 'layout' | 'height' | 'pan') => void,
) {
  const view = window.visualViewport
  let width: number
  let previous: ReturnType<typeof visibleArea> | undefined
  function measure() {
    const area = visibleArea(window.innerHeight, view)
    const layout = width !== window.innerWidth
    const resized = previous?.height !== area.height
    if (!layout && !resized && previous?.top === area.top && previous.bottom === area.bottom) return
    width = window.innerWidth
    previous = area
    if (view && view.scale !== 1) update(area, 'pan')
    else update(area, layout ? 'layout' : resized ? 'height' : 'pan')
  }
  measure()
  window.addEventListener('resize', measure)
  view?.addEventListener('resize', measure)
  view?.addEventListener('scroll', measure)
  return () => {
    window.removeEventListener('resize', measure)
    view?.removeEventListener('resize', measure)
    view?.removeEventListener('scroll', measure)
  }
}
