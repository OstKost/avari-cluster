import { protocolDisplayName } from './protocol';

export type ClientKeyRoute = 'Direct' | 'Double Hop';

export interface GenerateClientKeyNameInput {
  userName: string;
  route: ClientKeyRoute;
  protocol: string;
  serverName: string;
  serverCountry?: string;
}

const CYRILLIC_TO_LATIN: Record<string, string> = {
  а: 'a', б: 'b', в: 'v', г: 'g', д: 'd', е: 'e', ё: 'e', ж: 'zh', з: 'z', и: 'i', й: 'y',
  к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ф: 'f',
  х: 'kh', ц: 'ts', ч: 'ch', ш: 'sh', щ: 'shch', ъ: '', ы: 'y', ь: '', э: 'e', ю: 'yu', я: 'ya',
};

function normalizeText(value: string | undefined): string {
  if (typeof value !== 'string') return '';
  let cleaned = '';
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0;
    cleaned += code < 0x20 || code === 0x7f ? ' ' : char;
  }
  return cleaned.replace(/\s+/g, ' ').trim();
}

function keyTypeLabel(route: string): string {
  return route === 'Double Hop' ? 'Каскад' : 'Прямой';
}

/**
 * Builds a readable Russian client key name after all creation choices.
 * Returns an empty string when any required choice is missing.
 */
export function generateClientKeyName(input: GenerateClientKeyNameInput): string {
  const userName = normalizeText(input?.userName);
  const route = normalizeText(input?.route);
  const protocolInput = normalizeText(input?.protocol);
  const serverName = normalizeText(input?.serverName);
  const serverCountry = normalizeText(input?.serverCountry);
  if (!userName || !route || !protocolInput || !serverName) return '';
  const protocol = normalizeText(protocolDisplayName(protocolInput));
  const server = serverCountry || serverName;
  if (!protocol || !server) return '';
  return [userName, keyTypeLabel(route), protocol, server].join(' · ');
}

/**
 * Sanitizes a key name into a portable Cyrillic-safe .conf filename.
 * Transliterates Cyrillic to Latin, replaces unsafe runs with dashes.
 */
export function clientKeyFileName(name: string): string {
  const normalized = normalizeText(name).toLowerCase();
  let latin = '';
  for (const char of normalized) latin += CYRILLIC_TO_LATIN[char] ?? char;
  const stem = latin
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 80)
    .replace(/-+$/g, '');
  return `${stem || 'avari-key'}.conf`;
}
