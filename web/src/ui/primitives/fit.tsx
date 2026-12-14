import { createContext, useContext, useLayoutEffect, useState, type RefObject } from 'react'

/**
 * Screens whose page should not scroll (Monitor): a table there ends at the
 * window's bottom and scrolls inside. `bottom` is the room left under it:
 * the card's padding and the page's.
 */
export const FitContext = createContext<{ bottom: number } | null>(null)

/**
 * The height that takes el from where it starts on the page down to the
 * window's bottom, less `bottom`; undefined outside a FitContext. Read
 * again as the window or the page around it changes.
 */
export function useFitHeight(el: RefObject<HTMLElement | null>): number | undefined {
  const fit = useContext(FitContext)
  const [height, setHeight] = useState<number>()
  useLayoutEffect(() => {
    if (fit === null || el.current === null) return
    const node = el.current
    const measure = () => {
      const top = node.getBoundingClientRect().top + window.scrollY
      setHeight(Math.max(240, Math.floor(window.innerHeight - top - fit.bottom)))
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(document.body)
    window.addEventListener('resize', measure)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [fit, el])
  return fit === null ? undefined : height
}
