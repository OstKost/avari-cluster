export type OutOfReleaseSectionId = 'cascades' | 'requests' | 'billing';

export interface OutOfReleaseSection {
  id: OutOfReleaseSectionId;
  title: string;
  detail: string;
}

/**
 * Full v6/v7/v8 contracts are published and client UI is integrated:
 * registration/request:decide/role:assign (v6), billing (v7),
 * admin mutations and limits (v8). No sections are hidden as out-of-release.
 */
export const OUT_OF_RELEASE_SECTIONS: OutOfReleaseSection[] = [];

export const OUT_OF_RELEASE_SECTION_BY_ID: Partial<Record<string, OutOfReleaseSection>> = Object.fromEntries(
  OUT_OF_RELEASE_SECTIONS.map((item) => [item.id, item]),
);

export const READ_ONLY_SECTIONS: OutOfReleaseSection[] = [];

export const READ_ONLY_REASON = 'Раздел доступен в опубликованном контракте; ограничения прав определяются grant и ролью.';

export const OWNER_SCOPE_DECISION = 'Решения владельца 21–22.12.2026: первый релиз включает полный contracts/e06-v6 (регистрация Web ЛК, одобрение заявок, role:assign user ↔ web-admin), contracts/e06-v7 (биллинг/оплата в ЛК и Web Admin) и contracts/e06-v8 (admin-мутации: membership, trust checkpoint, grants, узлы, каскады, лимиты).';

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
