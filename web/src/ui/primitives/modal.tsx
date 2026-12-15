import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useEscapeKey } from '../hooks'
import { IconButton } from './button'

/** Everything inside a dialog that can hold focus. */
const FOCUSABLE =
  'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])'

/**
 * The dialogs open now, innermost last: Escape closes only the innermost, so
 * a picker opened from a dialog closes alone.
 */
const openDialogs: object[] = []

/**
 * A modal dialog. `aria-modal` is a claim about behaviour, not an
 * implementation of it: without a name, a focus trap and focus restoration, a
 * screen reader announces an unnamed dialog and the keyboard walks straight out
 * of it into the page underneath, which is still being read out as though it
 * were reachable.
 *
 * `size` widens the panel for content that is genuinely wider than a
 * confirmation — an API key is 40-odd monospace characters and wrapping it
 * makes it harder to check what was copied. `sheet` is a panel along the
 * right edge, the window's height, for a list read beside the page it
 * leads to: the notification centre. `xl` is for a list beside the
 * details of the item highlighted in it (CatalogPicker).
 */
export function Modal({
  title,
  children,
  onClose,
  size = 'md',
  backdropCloses = true,
}: {
  title: string
  children: ReactNode
  onClose: () => void
  size?: 'md' | 'lg' | 'xl' | 'sheet'
  /**
   * False for a dialog whose content is lost once closed (a secret shown
   * once): a stray click beside it does not close it; its buttons and
   * Escape still do.
   */
  backdropCloses?: boolean
}) {
  const [token] = useState(() => ({}))
  useEffect(() => {
    openDialogs.push(token)
    return () => {
      const i = openDialogs.lastIndexOf(token)
      if (i >= 0) openDialogs.splice(i, 1)
    }
  }, [token])
  useEscapeKey(() => {
    if (openDialogs[openDialogs.length - 1] === token) onClose()
  })
  const sheet = size === 'sheet'
  const panel = useRef<HTMLDivElement>(null)
  const titleId = useId()

  useEffect(() => {
    const returnTo = document.activeElement as HTMLElement | null
    // Focus the panel rather than its first control: the operator should hear
    // the dialog's name before its buttons. A dialog that marks a control
    // data-autofocus gets that instead — a confirmation's Cancel, so a key
    // pressed by reflex does not destroy anything. The name is still read
    // out, because focus is entering the labelled dialog.
    const preferred = panel.current?.querySelector<HTMLElement>('[data-autofocus]')
    ;(preferred ?? panel.current)?.focus()
    return () => returnTo?.focus?.()
  }, [])

  const trap = (e: KeyboardEvent) => {
    if (e.key !== 'Tab' || panel.current === null) return
    const stops = Array.from(panel.current.querySelectorAll<HTMLElement>(FOCUSABLE))
    const first = stops[0]
    const last = stops[stops.length - 1]
    if (first === undefined || last === undefined) return
    const active = document.activeElement
    if (e.shiftKey && (active === first || active === panel.current)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && active === last) {
      e.preventDefault()
      first.focus()
    }
  }

  // Rendered into document.body rather than wherever it was written.
  //
  // `position: fixed` is only relative to the viewport while no ancestor
  // establishes a containing block, and a transform, a filter, or a
  // backdrop-filter anywhere above is enough to do that — at which point a
  // dialog written inside a panel is clipped by the panel instead of covering
  // the page. A portal makes that impossible to get wrong by accident: this is
  // on top of the UI because it is not inside it.
  return createPortal(
    <div
      className={`fixed inset-0 z-50 flex ${
        sheet ? 'justify-end' : 'items-center justify-center overflow-y-auto p-4'
      }`}
    >
      <div className="fixed inset-0 bg-black/50 backdrop-blur-sm" onClick={backdropCloses ? onClose : undefined} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        onKeyDown={trap}
        className={
          sheet
            ? 'animate-sheet-in relative flex h-full w-full max-w-md flex-col overflow-y-auto overscroll-contain rounded-l-md3-xl bg-surface-high p-6 shadow-xl outline-none'
            : `relative my-auto w-full min-w-0 ${
                size === 'xl' ? 'max-w-4xl' : size === 'lg' ? 'max-w-xl' : 'max-w-md'
              } rounded-md3-xl bg-surface-high p-6 shadow-xl outline-none`
        }
      >
        <div className="mb-4 flex items-start justify-between gap-4">
          <h2 id={titleId} className="min-w-0 text-xl leading-7 font-normal break-words text-on-surface">
            {title}
          </h2>
          <IconButton label="Close" onClick={onClose}>
            <path d="M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z" />
          </IconButton>
        </div>
        {/* Nothing a dialog holds can be wider than the dialog: every
            element is capped at its container's width and long words wrap,
            so a fixed-width field or an unbroken string cannot stick out
            of the panel, whichever dialog it is in. */}
        <div className="min-w-0 [overflow-wrap:anywhere] [&_*]:max-w-full">{children}</div>
      </div>
    </div>,
    document.body,
  )
}
