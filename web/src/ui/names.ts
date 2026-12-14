import { useEffect, useState } from 'react'
import type { ItemFacts, ItemKind } from './route'

/**
 * The names of servers, by id, for the navigation (as
 * claudication's names.ts). The path holds an id; the trail and the Back
 * button should say the name. The page that loads an item already has it, so
 * it says the name here and the shell reads it.
 */
const names = new Map<string, string>()
const facts = new Map<string, { facts: ItemFacts; key: string }>()
const EVENT = 'pipelette:names'

/** Remember what a server is called. */
export function nameItem(kind: ItemKind, id: string, name: string) {
  const key = `${kind}/${id}`
  if (names.get(key) === name) return
  names.set(key, name)
  window.dispatchEvent(new Event(EVENT))
}

/** A server's name; its id until it is known. */
export function nameOf(kind: ItemKind, id: string): string {
  return names.get(`${kind}/${id}`) ?? `#${id}`
}

/**
 * Remember what the rail says of a server beside its name: its state, its
 * address, the pages it has not got. Told again on every read; only a change
 * re-renders the shell.
 */
export function describeItem(kind: ItemKind, id: string, f: ItemFacts) {
  const at = `${kind}/${id}`
  const key = JSON.stringify(f)
  if (facts.get(at)?.key === key) return
  facts.set(at, { facts: f, key })
  window.dispatchEvent(new Event(EVENT))
}

/** What the page that loaded a server said of it; nothing until then. */
export function factsOf(kind: ItemKind, id: string): ItemFacts | undefined {
  return facts.get(`${kind}/${id}`)?.facts
}

/** Re-render when a name or a server's facts become known. */
export function useNames(): number {
  const [version, setVersion] = useState(0)
  useEffect(() => {
    const bump = () => setVersion((v) => v + 1)
    window.addEventListener(EVENT, bump)
    return () => window.removeEventListener(EVENT, bump)
  }, [])
  return version
}
