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
    detail: 'Backend полного contracts/e06-v6 уже поддерживает role:assign (назначение роли аккаунту через accounts[] с версией); UI назначения ролей обновляется потоком B. До этого старый матричный редактор остаётся read-only и не отправляет role:assign.',
  },
];

export const READ_ONLY_REASON = 'Доступен только просмотр: backend v6 role:assign смержен, UI назначения ролей обновляется потоком B. Старый матричный редактор не отправляется как role:assign.';

export const OWNER_SCOPE_DECISION = 'Решение владельца: остальные admin-мутации входят в первый релиз (contracts/e06-v8 поверх v6/v7). membership, trust checkpoint, grants, узлы, каскады и лимиты реализованы в этом срезе; request:decide/регистрация/role:assign (полный v6) смержены; billing (v7) подключается merge-ом смежного потока. UI заявок обновлён, UI назначения ролей обновляет поток B.';

export const OUT_OF_RELEASE_MUTATIONS = ['billing:adjust'];
