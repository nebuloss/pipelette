/**
 * What each extension kind is for, and when a switch takes effect, as the
 * Settings pages say it. A kind not listed is said by its name alone.
 */
export const KIND_ABOUT: Record<string, string> = {
  protocol: 'What a server speaks: its type.',
  backend: 'What a session gets once signed in: the host or tool it emulates.',
  terminal: 'The terminals the test screens know how to draw for.',
  'telnet option': 'The options the telnet server negotiates.',
  'telnet block mode': 'The IBM block-mode terminals the telnet server recognises (3270, 5250) and serves their own screens.',
  'shell command': 'The commands of the emulated shell.',
  'test screen': 'The screens of the test menu.',
}

/**
 * The kinds whose switch stops servers: a server is made of one of each,
 * and one turned off cannot run. The others apply to the next session.
 */
export const STOPS_SERVERS: readonly string[] = ['protocol', 'backend']
