import { useState } from 'react'
import { api, messageOf } from '../../api/client'
import ThemeToggle from './theme-toggle'
import { AppTitle, Button, Card, ErrorBanner, Field, Note, Stack, VersionTag } from '../primitives'

/**
 * Signing in (claudication's sign-in screen, without its first-run setup:
 * pipelette's admin password is set in pipelette.yaml).
 */
export default function SignIn({ version = '', onSignedIn }: { version?: string; onSignedIn: () => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (password === '') {
      setError('Enter the admin password.')
      return
    }
    setBusy(true)
    setError('')
    try {
      await api.session.signIn(password)
      onSignedIn()
    } catch (err) {
      setError(messageOf(err))
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-dvh flex-col">
      {/* The admin header's shape, so signing in and being signed in are one
          product: the mark and name, and on the right the theme. */}
      <header className="mx-auto flex w-full max-w-[110rem] items-center justify-between gap-4 px-4 pt-4 sm:px-6">
        <AppTitle version={version !== '' ? <VersionTag>{version}</VersionTag> : undefined} />
        <ThemeToggle />
      </header>

      <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-4 px-4 py-10">
        <Card>
          <h2 className="mb-1 text-2xl leading-8 font-normal text-on-surface">Sign in</h2>
          <p className="mb-6 text-sm text-on-surface">To manage the servers and their accounts.</p>

          <form onSubmit={submit}>
            <Stack>
              <Field
                label="Password"
                type="password"
                value={password}
                onChange={setPassword}
                autoFocus
                autoComplete="current-password"
              />
              <ErrorBanner error={error} />
              <Button type="submit" busy={busy}>
                {busy ? 'Signing in…' : 'Sign in'}
              </Button>
            </Stack>
          </form>

          <Note className="mt-6">
            The password is <code className="font-medium">admin.password</code> in pipelette.yaml, as{' '}
            <code className="font-medium">pipelette hash-password</code> printed it. Changing it there takes a
            restart.
          </Note>
        </Card>
      </main>
    </div>
  )
}
