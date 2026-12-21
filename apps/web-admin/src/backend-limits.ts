export type OutOfReleaseSectionId = 'cascades' | 'billing';

export interface OutOfReleaseSection {
  id: OutOfReleaseSectionId;
  title: string;
  detail: string;
}

/**
 * Sections hidden/disabled pending layered contracts (v7 Billing, v8 Admin):
 * in contracts/e06-v6 their backend mutations still return 400
 * unsupported_action and reads return empty placeholder forms.
 */
export const OUT_OF_RELEASE_SECTIONS: OutOfReleaseSection[] = [
  {
    id: 'cascades',
    title: 'Каскады',
    detail: 'В contracts/e06-v6 session-мутация cascade:write ещё возвращает 400 unsupported_action; раздел откроется после contracts/e06-v8 (поток Admin).',
  },
  {
    id: 'billing',
    title: 'Биллинг',
    detail: 'Billing/оплата выделены отдельному потоку Billing (contracts/e06-v7); в contracts/e06-v6 сохранена только совместимая заглушка /api/v1/billing.',
  },
];

export const OUT_OF_RELEASE_SECTION_BY_ID: Partial<Record<string, OutOfReleaseSection>> = Object.fromEntries(
  OUT_OF_RELEASE_SECTIONS.map((item) => [item.id, item]),
);

export const READ_ONLY_SECTIONS = [
  {
    id: 'trust',
    title: 'Доступ и доверие',
    detail: 'Чтение membership/trust/grants доступно; изменения membership:write, trust:checkpoint, grant:issue/revoke ждут contracts/e06-v8 (поток Admin), в v6 возвращают 400 unsupported_action.',
  },
  {
    id: 'nodes',
    title: 'Узлы',
    detail: 'Список узлов реестра доступен только для чтения; node:write ждёт contracts/e06-v8 (поток Admin), в v6 возвращает 400 unsupported_action.',
  },
];

export const READ_ONLY_REASON = 'Недоступно в contracts/e06-v6: admin-мутации ждут contracts/e06-v8 (поток Admin) и возвращают 400 unsupported_action; раздел доступен только для чтения.';

export const OWNER_SCOPE_DECISION = 'Решением владельца 22.12.2026 scope первого релиза возвращается слоями: contracts/e06-v6 — самостоятельная регистрация, одобрение заявок и назначение ролей (user ↔ web-admin); contracts/e06-v7 — Billing/оплата (поток Billing); contracts/e06-v8 — остальные admin-мутации (поток Admin).';

export const OUT_OF_RELEASE_MUTATIONS = [
  'membership:write',
  'trust:checkpoint',
  'grant:issue',
  'grant:revoke',
  'node:write',
  'cascade:write',
  'billing:adjust',
  'limit:write',
];
