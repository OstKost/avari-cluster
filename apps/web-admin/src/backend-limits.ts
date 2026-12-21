export type LimitedSectionId =
  | 'monitoring'
  | 'requests'
  | 'trust'
  | 'roles'
  | 'nodes'
  | 'cascades'
  | 'billing';

export interface BackendLimitation {
  id: LimitedSectionId | 'profile-block';
  title: string;
  detail: string;
}

/**
 * Sections/actions that remain unavailable on real backend contracts/e06-v4.
 * They are rendered as disabled with an explicit explanation instead of
 * showing empty/stub responses as if they were working data.
 */
export const BACKEND_LIMITATIONS: BackendLimitation[] = [
  {
    id: 'monitoring',
    title: 'Мониторинг',
    detail: 'Прокси Collector для GET /api/v1/monitoring/overview не реализован в contracts/e06-v4 (Node возвращает collector_available:false).',
  },
  {
    id: 'requests',
    title: 'Заявки',
    detail: 'Session-мутация request:decide и полная read-форма GET /api/v1/requests не реализованы в contracts/e06-v4.',
  },
  {
    id: 'trust',
    title: 'Доступ и доверие',
    detail: 'Session-мутации membership:write, trust:checkpoint, grant:issue/revoke и полные read-формы membership/grants не реализованы в contracts/e06-v4.',
  },
  {
    id: 'roles',
    title: 'Роли',
    detail: 'Session-мутация role:assign и полная read-форма GET /api/v1/roles не реализованы в contracts/e06-v4.',
  },
  {
    id: 'nodes',
    title: 'Узлы',
    detail: 'Session-мутация node:write и полная read-форма GET /api/v1/nodes не реализованы в contracts/e06-v4.',
  },
  {
    id: 'cascades',
    title: 'Каскады',
    detail: 'Session-мутация cascade:write и полная read-форма GET /api/v1/cascades не реализованы в contracts/e06-v4.',
  },
  {
    id: 'billing',
    title: 'Биллинг',
    detail: 'Полная read-форма GET /api/v1/billing и session-мутация billing:adjust не реализованы в contracts/e06-v4.',
  },
  {
    id: 'profile-block',
    title: 'Блокировка/разблокировка профиля',
    detail: 'Handler block/unblock не реализован в contracts/e06-v4: POST /api/v1/session/commands возвращает 400 unsupported_action.',
  },
];

export const BACKEND_LIMITATION_BY_SECTION: Partial<Record<string, BackendLimitation>> = Object.fromEntries(
  BACKEND_LIMITATIONS.filter((item): item is BackendLimitation & { id: LimitedSectionId } => item.id !== 'profile-block').map((item) => [item.id, item]),
);

export const BLOCK_UNBLOCK_LIMITATION = BACKEND_LIMITATIONS.find((item) => item.id === 'profile-block')!;
