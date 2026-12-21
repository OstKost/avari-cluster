export type OutOfReleaseSectionId = 'cascades' | 'requests' | 'billing';

export interface OutOfReleaseSection {
  id: OutOfReleaseSectionId;
  title: string;
  detail: string;
}

/**
 * Sections hidden/disabled on real backend contracts/e06-v5: session
 * mutations are intentionally out of the first release (400 unsupported_action)
 * and read endpoints for these domains return empty forms without data source.
 */
export const OUT_OF_RELEASE_SECTIONS: OutOfReleaseSection[] = [
  {
    id: 'requests',
    title: 'Заявки',
    detail: 'Session-мутация request:decide вне первого релиза (400 unsupported_action); read /api/v1/requests возвращает пустую форму.',
  },
  {
    id: 'cascades',
    title: 'Каскады',
    detail: 'Session-мутация cascade:write вне первого релиза (400 unsupported_action); read /api/v1/cascades возвращает пустую форму.',
  },
  {
    id: 'billing',
    title: 'Биллинг',
    detail: 'Session-мутация billing:adjust и limit:write вне первого релиза (400 unsupported_action); read /api/v1/billing возвращает пустую сводку.',
  },
];

export const OUT_OF_RELEASE_SECTION_BY_ID: Partial<Record<string, OutOfReleaseSection>> = Object.fromEntries(
  OUT_OF_RELEASE_SECTIONS.map((item) => [item.id, item]),
);

export const READ_ONLY_SECTIONS = [
  {
    id: 'trust',
    title: 'Доступ и доверие',
    detail: 'Чтение membership/trust/grants по grant v5 доступно; изменения membership:write, trust:checkpoint, grant:issue/revoke вне первого релиза (400 unsupported_action).',
  },
  {
    id: 'roles',
    title: 'Роли',
    detail: 'Матрица ролей и серверов доступна только для чтения; role:assign вне первого релиза (400 unsupported_action).',
  },
  {
    id: 'nodes',
    title: 'Узлы',
    detail: 'Список узлов реестра доступен только для чтения; node:write вне первого релиза (400 unsupported_action).',
  },
];

export const READ_ONLY_REASON = 'Вне первого релиза: admin-мутация возвращает 400 unsupported_action; раздел доступен только для чтения.';

export const OUT_OF_RELEASE_MUTATIONS = [
  'membership:write',
  'trust:checkpoint',
  'grant:issue',
  'grant:revoke',
  'role:assign',
  'node:write',
  'cascade:write',
  'request:decide',
  'billing:adjust',
  'limit:write',
];
