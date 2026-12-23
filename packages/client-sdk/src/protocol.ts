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

/** Maps display names and aliases to the canonical runtime protocol ID. */
export function canonicalProtocol(input: string): string {
  const normalized = input.trim().toLowerCase().replace(/\s+/g, ' ');
  return ALIASES[normalized] ?? input.trim();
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
