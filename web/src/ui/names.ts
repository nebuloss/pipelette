import { useEffect, useState } from 'react'
import type { ItemKind } from './route'

/**
 * The names of servers and accounts, by id, for the navigation (as
 * claudication's names.ts). The path holds an id; the trail and the Back
 * button should say the name. The page that loads an item already has it, so
 * it says the name here and the shell reads it.
 */
const names = new Map<string, string>()
const EVENT = 'pipelette:names'

/** Remember what a server or an account is called. */
export function nameItem(kind: ItemKind, id: string, name: string) {
  const key = `${kind}/${id}`
  if (names.get(key) === name) return
  names.set(key, name)
  window.dispatchEvent(new Event(EVENT))
}

/** A server's or an account's name; its id until it is known. */
export function nameOf(kind: ItemKind, id: string): string {
  return names.get(`${kind}/${id}`) ?? `#${id}`
}

/** Re-render when a name becomes known. */
export function useNames(): number {
  const [version, setVersion] = useState(0)
  useEffect(() => {
    const bump = () => setVersion((v) => v + 1)
    window.addEventListener(EVENT, bump)
    return () => window.removeEventListener(EVENT, bump)
  }, [])
  return version
}
