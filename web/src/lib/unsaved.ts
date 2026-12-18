import { useEffect } from 'react'

/**
 * Unsaved edits (a screen or page being edited, a new screen being typed): an environment switch remounts the page and
 * would throw them away, so the shell asks first. Pure apart from the hook, so the tests use it as is.
 */
const open = new Set<symbol>()

/** Marks an unsaved edit until the returned function is called. */
export function track(): () => void {
  const token = Symbol('unsaved')
  open.add(token)
  return () => { open.delete(token) }
}

/** Keeps an unsaved edit marked while `dirty` holds (and the component is mounted). */
export function useUnsaved(dirty: boolean) {
  useEffect(() => (dirty ? track() : undefined), [dirty])
}

export const LEAVE_QUESTION = 'Kaydedilmemiş değişiklikler var; ortam değiştirilirse kaybolacak. Yine de ortam değiştirilsin mi?'

/** True when nothing is unsaved, or the viewer agrees to lose it. */
export const mayLeave = (ask: (question: string) => boolean = (question) => window.confirm(question)) => !open.size || ask(LEAVE_QUESTION)
