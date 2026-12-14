import { useEffect, useRef, useState } from 'react'
import { Button } from './button'

/**
 * Copy text, honestly (claudication's copyText): the clipboard exists only
 * in a secure context, and pipelette is often reached over plain HTTP. No
 * execCommand fallback, which can say it copied and have copied nothing:
 * false, and the caller leaves the value on screen to be taken by hand.
 */
export async function copyText(text: string): Promise<boolean> {
  if (!window.isSecureContext || navigator.clipboard === undefined) return false
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}

/** A Copy button: "Copied" for a moment after it worked, and says so when it could not. */
export function CopyButton({ value, label = 'Copy' }: { value: string; label?: string }) {
  const [state, setState] = useState<'' | 'copied' | 'failed'>('')
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const copy = async () => {
    const ok = await copyText(value)
    setState(ok ? 'copied' : 'failed')
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setState(''), ok ? 1500 : 4000)
  }
  return (
    <Button
      variant="text"
      size="sm"
      icon={state === 'copied' ? 'done' : 'copy'}
      onClick={() => void copy()}
      title={state === 'failed' ? 'No clipboard here (plain HTTP?): select the text and copy it by hand' : undefined}
    >
      {state === 'copied' ? 'Copied' : state === 'failed' ? 'Copy it by hand' : label}
    </Button>
  )
}
