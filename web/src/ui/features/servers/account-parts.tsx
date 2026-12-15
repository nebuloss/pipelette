import type { AccountFormInfo } from '../../../api/client'
import type { Account } from '../../domain/account'
import { KIND, type Catalog } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { Chip, Muted } from '../../primitives'
import type { EmulationPlace } from '../emulation'

/** How an account signs in, as one chip: "password", "no password", "SSH key", "password or SSH key". */
export function SignInChip({ account: a }: { account: Account }) {
  const s = a.signIn
  return <Chip tone={s.tone}>{s.label}</Chip>
}

/**
 * What an account's name is on this server's protocol: its label, its rules
 * and an example, under the name field.
 */
export function NameHelp({ form }: { form: AccountFormInfo }) {
  const help = form.name.help ?? ''
  const example = form.name.example ?? ''
  if (help === '' && example === '') return null
  return (
    <Muted size="xs">
      {help}
      {example !== '' ? `${help !== '' ? ' ' : ''}For example ${example}.` : ''}
    </Muted>
  )
}

/**
 * What having no password means for an account, plainly: the protocol's
 * words, or, for an account with SSH keys, that only a key signs it in.
 */
export function noPasswordMeans(form: AccountFormInfo, keys: number): string {
  if (keys > 0) return 'No password: only its SSH keys sign it in.'
  return form.password.none
}

/**
 * An account's place: '' is the default backend, its '' terminal type the
 * server's; an account never forces one.
 */
export function accountPlace(server: Server, catalog: Catalog): EmulationPlace {
  return {
    proto: server.view.proto,
    none: {
      label: `Default (${catalog.emulationTitle('').toLowerCase()})`,
      hint: 'what a session that names nothing else gets',
    },
    termNone: {
      label: `The server's (${server.view.term})`,
      hint: 'the server\'s, unless the client says it is another',
      value: server.view.term,
    },
    termChoice: {
      none: "The server's",
      noneHint: 'Whatever the server gives its sessions.',
      some: 'A specific type',
      someHint:
        catalog.extension(KIND.protocol, server.view.proto)?.reportsTerm === false
          ? "This account's sessions get the type chosen here."
          : "For this account's sessions whose client does not say which terminal it is.",
    },
  }
}

/** Under an account's terminal type: that the server's is forced, when it is. */
export function accountTermNote(server: Server): string | undefined {
  return server.view.term_force === true ? `This server forces ${server.view.term} for every session.` : undefined
}
