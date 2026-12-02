export type GroupBillingMode = 'plan' | 'wallet'
export type GroupBillingRules = Record<string, GroupBillingMode>

// Keep the map sparse: absence preserves the existing plan billing behavior.
export function filterGroupBillingRules(
  groups: string[],
  rules: GroupBillingRules = {}
): GroupBillingRules {
  return Object.fromEntries(
    groups.flatMap((group) =>
      Object.hasOwn(rules, group) ? [[group, rules[group]]] : []
    )
  )
}

export function changeSubscriptionGroups(
  previous: string[],
  next: string[],
  rules: GroupBillingRules = {}
): GroupBillingRules {
  return Object.fromEntries(
    next.flatMap((group) => {
      if (!previous.includes(group)) return [[group, 'wallet']]
      if (Object.hasOwn(rules, group)) return [[group, rules[group]]]
      return []
    })
  )
}
