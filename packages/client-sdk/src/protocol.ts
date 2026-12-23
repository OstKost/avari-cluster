/** Canonical runtime protocol IDs accepted by avari-runtime adapters. */
export type RuntimeProtocol = 'awg' | 'hy2' | 'mieru' | 'vless';

const ALIASES: Record<string, RuntimeProtocol> = {
  mieru: 'mieru',
  'hysteria 2': 'hy2',
  hysteria2: 'hy2',
  'hysteria-2': 'hy2',
  hy2: 'hy2',
  amneziawg: 'awg',
  'amnezia wg': 'awg',
  'amnezia-wg': 'awg',
  awg: 'awg',
  'vless + reality': 'vless',
  'vless+reality': 'vless',
  'vless reality': 'vless',
  'vless-reality': 'vless',
  reality: 'vless',
  vless: 'vless',
};

/** Runtime protocols currently enabled for new profiles and node metadata. */
export const ENABLED_RUNTIME_PROTOCOLS = ['awg', 'hy2', 'mieru'] as const;
export type EnabledRuntimeProtocol = (typeof ENABLED_RUNTIME_PROTOCOLS)[number];

/** Protocol choices shown by client forms. VLESS is disabled everywhere. */
export const PROTOCOL_CHOICES = ['AmneziaWG', 'Hysteria 2', 'Mieru'] as const;

/** Maps display names and aliases to the canonical runtime protocol ID. */
export function canonicalProtocol(input: string): string {
  const normalized = input.trim().toLowerCase().replace(/\s+/g, ' ');
  return ALIASES[normalized] ?? input.trim();
}

/** Returns true only for protocols currently allowed in new mutations. */
export function isProtocolEnabled(input: string): boolean {
  return (ENABLED_RUNTIME_PROTOCOLS as readonly string[]).includes(canonicalProtocol(input));
}

/** Normalizes a list of protocol aliases, preserving unknown values as-is. */
export function canonicalProtocols(input: readonly string[]): string[] {
  return input.map(canonicalProtocol);
}

/** Returns a human-readable display label for a runtime protocol ID or alias. */
export function protocolDisplayName(input: string): string {
  switch (canonicalProtocol(input)) {
    case 'awg':
      return 'AmneziaWG';
    case 'hy2':
      return 'Hysteria 2';
    case 'mieru':
      return 'Mieru';
    case 'vless':
      return 'VLESS + REALITY';
    default:
      return input;
  }
}
