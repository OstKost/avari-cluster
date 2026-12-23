export function noGrant(actions: string | string[]): string {
  const action = Array.isArray(actions) ? actions[0] : actions;
  return `Недостаточно прав для действия ${action}.`;
}
