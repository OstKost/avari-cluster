export type OutOfReleaseSectionId = 'cascades' | 'requests' | 'billing';

export interface OutOfReleaseSection {
  id: OutOfReleaseSectionId;
  title: string;
  detail: string;
}

/**
 * Full v6/v7/v8 are merged in this branch: registration/request:decide/
 * role:assign (backend v6), billing v7 and all admin mutations v8 are
 * implemented. No section is hidden as out-of-release; remaining legacy
 * matrix UI for roles stays read-only pending stream B UI update.
 */
export const OUT_OF_RELEASE_SECTIONS: OutOfReleaseSection[] = [];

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

export const OWNER_SCOPE_DECISION = 'Решение владельца: admin-мутации входят в первый релиз. Полный contracts/e06-v6 (регистрация, request:decide, role:assign) и contracts/e06-v7 (биллинг) смержены; contracts/e06-v8 (поток Admin: membership, trust checkpoint, grants, узлы, каскады, лимиты) реализован этим срезом и публикуется поверх v7.';

export const OUT_OF_RELEASE_MUTATIONS: string[] = [];

export const BILLING_ACTIONS_V7 = [
  'billing:read',
  'billing:review',
  'billing:adjust',
  'billing:configure',
  'self:balance:read',
  'self:billing:pay',
  'self:billing:snooze',
];
