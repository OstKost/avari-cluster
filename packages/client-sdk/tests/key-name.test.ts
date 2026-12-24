import { describe, expect, it } from 'vitest';
import { clientKeyFileName, generateClientKeyName } from '../src';

describe('generateClientKeyName', () => {
  it('builds a readable Russian name for direct keys with a country', () => {
    expect(generateClientKeyName({
      userName: 'Алексей',
      route: 'Direct',
      protocol: 'AmneziaWG',
      serverName: 'Exit B',
      serverCountry: 'Финляндия',
    })).toBe('Алексей · Прямой · AmneziaWG · Финляндия');
  });

  it('labels Double Hop as Каскад and maps protocol aliases', () => {
    expect(generateClientKeyName({
      userName: 'Мария',
      route: 'Double Hop',
      protocol: 'hy2',
      serverName: 'Exit C',
      serverCountry: 'Германия',
    })).toBe('Мария · Каскад · Hysteria 2 · Германия');
    expect(generateClientKeyName({
      userName: 'Илья',
      route: 'Direct',
      protocol: 'mieru',
      serverName: 'Exit D',
      serverCountry: 'Нидерланды',
    })).toBe('Илья · Прямой · Mieru · Нидерланды');
  });

  it('falls back to the server name when country is missing or blank', () => {
    expect(generateClientKeyName({
      userName: '  Анна   Петрова ',
      route: 'Direct',
      protocol: 'AmneziaWG',
      serverName: '  Exit   D  ',
    })).toBe('Анна Петрова · Прямой · AmneziaWG · Exit D');
    expect(generateClientKeyName({
      userName: 'Анна',
      route: 'Double Hop',
      protocol: 'Mieru',
      serverName: 'Exit D',
      serverCountry: '   ',
    })).toBe('Анна · Каскад · Mieru · Exit D');
  });

  it('returns an empty string when a required choice is missing', () => {
    const base = {
      userName: 'Алексей',
      route: 'Direct' as const,
      protocol: 'AmneziaWG',
      serverName: 'Exit B',
      serverCountry: 'Финляндия',
    };
    expect(generateClientKeyName({ ...base, userName: '' })).toBe('');
    expect(generateClientKeyName({ ...base, userName: '   ' })).toBe('');
    expect(generateClientKeyName({ ...base, route: '' as 'Direct' })).toBe('');
    expect(generateClientKeyName({ ...base, protocol: '  ' })).toBe('');
    expect(generateClientKeyName({ ...base, serverName: '' })).toBe('');
    expect(generateClientKeyName({ ...base, serverName: ' ', serverCountry: 'Финляндия' })).toBe('');
  });

  it('is deterministic and normalizes whitespace/control characters', () => {
    const input = {
      userName: 'Алексей\n',
      route: 'Double Hop' as const,
      protocol: ' Hysteria   2 ',
      serverName: 'Exit B',
      serverCountry: 'Финляндия',
    };
    const first = generateClientKeyName(input);
    expect(first).toBe('Алексей · Каскад · Hysteria 2 · Финляндия');
    expect(generateClientKeyName(input)).toBe(first);
  });
});

describe('clientKeyFileName', () => {
  it('sanitizes Cyrillic and mixed names into portable .conf filenames', () => {
    expect(clientKeyFileName('Алексей · Прямой · AmneziaWG · Финляндия'))
      .toBe('aleksey-pryamoy-amneziawg-finlyandiya.conf');
    expect(clientKeyFileName('  Каскад / Hysteria 2  ')).toBe('kaskad-hysteria-2.conf');
  });

  it('strips path separators and falls back for empty names', () => {
    expect(clientKeyFileName('../../etc/passwd')).toBe('etc-passwd.conf');
    expect(clientKeyFileName('')).toBe('avari-key.conf');
    expect(clientKeyFileName('   ---   ')).toBe('avari-key.conf');
  });
});
