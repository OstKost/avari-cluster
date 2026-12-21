export type OutOfReleaseSectionId = 'cascades' | 'requests' | 'billing' | 'roles' | 'limits' | 'nodes' | 'trust';

export interface OutOfReleaseSection {
  id: OutOfReleaseSectionId;
  title: string;
  detail: string;
}

/**
 * Sections whose session mutations depend on adjacent contracts not present in
 * this slice: requests/roles (contracts/e06-v6, stream A) and billing
 * (contracts/e06-v7, Billing stream). They are marked as pending the merged
 * contract instead of showing an empty form as working data.
 */
export const OUT_OF_RELEASE_SECTIONS: OutOfReleaseSection[] = [
  {
    id: 'requests',
    title: 'Заявки',
    detail: 'Решение по заявкам (request:decide) входит в contracts/e06-v6 (поток A); в текущем срезе read /api/v1/requests остаётся пустой формой до merge v6.',
  },
  {
    id: 'billing',
    title: 'Биллинг',
    detail: 'Корректировка биллинга (billing:adjust) входит в contracts/e06-v7 (поток Billing); до merge v7 read /api/v1/billing остаётся пустой сводкой.',
  },
];

export const OUT_OF_RELEASE_SECTION_BY_ID: Partial<Record<string, OutOfReleaseSection>> = Object.fromEntries(
  OUT_OF_RELEASE_SECTIONS.map((item) => [item.id, item]),
);

export const READ_ONLY_SECTIONS = [
  {
    id: 'roles',
    title: 'Роли',
    detail: 'Матрица ролей и серверов доступна для чтения; назначение ролей (role:assign) входит в contracts/e06-v6 (поток A) и ожидает merge.',
  },
];

export const READ_ONLY_REASON = 'Доступен только просмотр: role:assign входит в contracts/e06-v6 (поток A) и появится после merge v6.';

export const OWNER_SCOPE_DECISION = 'Решение владельца: остальные admin-мутации входят в первый релиз (contracts/e06-v8 поверх v6/v7). membership, trust checkpoint, grants, узлы, каскады и лимиты реализованы в этом срезе; role:assign/request:decide (v6) и billing (v7) подключаются merge-ом смежных потоков.';

export const OUT_OF_RELEASE_MUTATIONS = ['role:assign', 'request:decide', 'billing:adjust'];
