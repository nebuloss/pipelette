import type { Account } from './account'

/**
 * The protocols whose servers an admin terminal opens a session on: those
 * that carry a terminal session (termclient.Protocols on the server, which
 * refuses the others). Proxies, small services and FTP carry none.
 */
export const TERMINAL_PROTOCOLS: readonly string[] = ['telnet', 'ssh', 'raw', 'hpvt']

/** Whether an admin terminal can open a session on a server of this protocol. */
export const opensTerminal = (proto: string) => TERMINAL_PROTOCOLS.includes(proto)

/** What the keys of an admin terminal do on a protocol, when it is worth saying; '' otherwise. */
export function terminalKeyHint(proto: string): string {
  if (proto === 'hpvt')
    return 'NS/VT: Ctrl-Y sends the break (MPE\'s BREAK, the shell\'s interrupt); Backspace sends BS, as an HP terminal. NS/VT carries no window size: the session is 80×24.'
  return ''
}

/** The choice that signs in nobody: the protocol asks, in the terminal. */
export const ASK = 'ask'

/**
 * How the admin terminal signs in on a server with accounts: as one of them,
 * already (the terminal's `account`), or asked at login as a client is. The
 * choice is an account id as a string, or ASK — what a Select holds and
 * localStorage keeps.
 */
export class TerminalLogin {
  constructor(readonly accounts: readonly Account[]) {}

  /** The accounts, then asking: as the selector lists them. */
  get options(): { value: string; label: string; hint?: string }[] {
    return [
      ...this.accounts.map((a) => ({
        value: String(a.id),
        label: a.name,
        // Signed in by the server, an account that cannot log in by itself
        // still opens: said, so it is not taken for a mistake.
        hint: a.view.can_log_in ? undefined : 'cannot log in by itself; signed in all the same',
      })),
      { value: ASK, label: 'Ask at login (no autologin)' },
    ]
  }

  /** The first account that can log in, else asking. */
  get fallback(): string {
    const a = this.accounts.find((x) => x.view.can_log_in)
    return a === undefined ? ASK : String(a.id)
  }

  /** The choice to use: the one made, while it still names an account here; else the fallback. */
  pick(chosen: string | null): string {
    if (chosen === ASK) return ASK
    if (chosen !== null && this.accounts.some((a) => String(a.id) === chosen)) return chosen
    return this.fallback
  }

  /** The account a choice signs in as; none for asking. */
  account(choice: string): Account | undefined {
    return this.accounts.find((a) => String(a.id) === choice)
  }

  /** The status line's words: "signed in as zoe", "asks at login". */
  describe(choice: string): string {
    const a = this.account(choice)
    return a === undefined ? 'asks at login' : `signed in as ${a.name}`
  }
}
