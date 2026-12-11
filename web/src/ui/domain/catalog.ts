import type { CatalogKind, ExtensionInfo, Spec } from '../../api/client'

/** The registries a server or an account picks its extensions from. */
export const KIND = {
  protocol: 'protocol',
  transport: 'transport',
  backend: 'backend',
  terminal: 'terminal',
} as const

/** One registered extension, with what the screens ask of it. */
export class Extension {
  constructor(
    readonly kind: string,
    readonly info: ExtensionInfo,
  ) {}

  get name(): string {
    return this.info.name
  }

  get summary(): string {
    return this.info.summary
  }

  get specs(): Spec[] {
    return this.info.specs ?? []
  }

  get experimental(): boolean {
    return this.info.maturity === 'experimental'
  }

  get hasOptions(): boolean {
    return (this.info.options ?? []).length > 0
  }

  /** The documents it implements, as their ids: "RFC 854, RFC 855". */
  get specLine(): string {
    const ids = this.specs.map((s) => s.id)
    if (ids.length === 0) return this.info.reference ?? ''
    return ids.join(', ')
  }
}

/**
 * Everything built into this pipelette (GET /api/catalog): read once, since
 * it only changes with the binary.
 */
export class Catalog {
  private readonly byKind = new Map<string, Extension[]>()

  constructor(readonly kinds: CatalogKind[]) {
    for (const k of kinds) {
      this.byKind.set(
        k.kind,
        (k.extensions ?? []).map((e) => new Extension(k.kind, e)),
      )
    }
  }

  /** The kinds, in the server's order. */
  get kindNames(): string[] {
    return this.kinds.map((k) => k.kind)
  }

  kind(name: string): Extension[] {
    return this.byKind.get(name) ?? []
  }

  extension(kind: string, name: string): Extension | undefined {
    return this.kind(kind).find((e) => e.name === name)
  }

  /** The names registered under a kind: a choices_from field's choices. */
  names(kind: string): string[] {
    return this.kind(kind).map((e) => e.name)
  }

  get protocols(): Extension[] {
    return this.kind(KIND.protocol)
  }

  get transports(): Extension[] {
    return this.kind(KIND.transport)
  }

  get backends(): Extension[] {
    return this.kind(KIND.backend)
  }

  get terminals(): Extension[] {
    return this.kind(KIND.terminal)
  }
}
