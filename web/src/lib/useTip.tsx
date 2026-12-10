import { useCallback, useState, type FocusEvent, type MouseEvent, type ReactNode } from 'react'

type TipState = { x: number; y: number; content: ReactNode } | null

/**
 * One floating tooltip per chart, following the pointer; `focus` shows it above
 * an element that got keyboard focus, so a value can be read without a mouse.
 */
export function useTip() {
  const [tip, setTip] = useState<TipState>(null)
  const show = useCallback((event: MouseEvent, content: ReactNode) => setTip({ x: event.clientX, y: event.clientY, content }), [])
  const focus = useCallback((event: FocusEvent<Element>, content: ReactNode) => {
    const box = event.currentTarget.getBoundingClientRect()
    setTip({ x: box.left + box.width / 2, y: box.top, content })
  }, [])
  const hide = useCallback(() => setTip(null), [])
  const node = tip ? <div className="tip" role="tooltip" style={{ left: tip.x, top: tip.y }}>{tip.content}</div> : null
  /** Hover and focus handlers that show `content` and hide it again. */
  const on = (content: ReactNode) => ({
    onMouseMove: (event: MouseEvent) => show(event, content), onMouseLeave: hide,
    onFocus: (event: FocusEvent<Element>) => focus(event, content), onBlur: hide,
  })
  return { show, focus, hide, on, node }
}
