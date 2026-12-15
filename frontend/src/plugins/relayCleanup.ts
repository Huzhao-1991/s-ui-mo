// 中转删除时的「专属资源」判定。
//
// 中转向导有两种形态，删中转时必须区分，否则会误删别的节点正在用的东西：
//   - attach（接入已有入站）：入站/用户是控制面板里现成的，中转只借用来接流量。
//     删中转时这些入站/用户要保留，只清 route 规则 + 落地出站。
//   - provision（自动建站）：向导成套新建 <base>-in 入站 + <base>-out 出站 +
//     <base> / <base>-N 用户。这套资源是这个中转专用的，删中转要一并清掉，
//     否则「入站管理」「用户管理」里会留下没人用的垃圾。
//
// 判定只信命名配套关系（<base>-in 与 <base>-out 同源）+ 独占引用：
// 宁可漏删（留垃圾），不可误删（弄坏别的节点）。

interface RelayCard {
  outbound: string
  inbounds: string[]
  users: string[]
}

interface InboundLike {
  id?: number
  tag: string
}

interface ClientLike {
  id?: number
  name: string
  inbounds: number[]
}

// provision 建站给落地出站打的 tag 形如 <base>-out。
// 只有这个形状才可能配套专属入站；attach 的 tag 形形色色，一律判为非专属。
export function relayBaseOf(outTag: string): string | null {
  if (typeof outTag !== 'string' || !outTag.endsWith('-out')) return null
  const base = outTag.slice(0, -4)
  return base.length > 0 ? base : null
}

// 用户名是否属于 base：build 向导里 perNode==1 时用户名就是 base，
// perNode>1 时是 <base>-1 / <base>-2 ……（见 RelayWizard.createBulk）。
export function isProvisionUser(name: string, base: string): boolean {
  if (name === base) return true
  if (!name.startsWith(base + '-')) return false
  const tail = name.slice(base.length + 1)
  return /^\d+$/.test(tail)
}

// 找出某个中转「专属」的入口入站 tag。
// 条件：出站是 <base>-out 形态；入站 tag 恰好是 <base>-in。
// 这里不检查别的规则是否也引用这个入站——同一个 <base>-in 只会被建它的那个中转用，
// 而 attach 中转借用的入站名字不会是 <base>-in（除非用户手动撞名，极小概率）。
export function ownedInboundTags(r: RelayCard, allInbounds: InboundLike[]): string[] {
  const base = relayBaseOf(r.outbound)
  if (!base) return []
  const ownedTag = base + '-in'
  // 必须真的存在于入站表里（卡片上的 tag 可能来自历史残留规则）
  return allInbounds.some((i) => i.tag === ownedTag) ? [ownedTag] : []
}

// 找出某个中转「专属」的用户 id。
// 条件：用户名形如 <base> / <base>-N；且该用户只挂在专属入站上
// （若用户还挂在别的入站，说明它在别处也有用，删了会出事，保守跳过）。
export function ownedClientIds(
  r: RelayCard,
  allInbounds: InboundLike[],
  allClients: ClientLike[]
): number[] {
  const base = relayBaseOf(r.outbound)
  if (!base) return []
  const owned = ownedInboundTags(r, allInbounds)
  if (owned.length === 0) return []

  const ownedInboundTagsSet = new Set(owned)
  const ownedIds = new Set<number | undefined>(
    allInbounds.filter((i) => ownedInboundTagsSet.has(i.tag)).map((i) => i.id)
  )

  const ids: number[] = []
  for (const c of allClients) {
    // 未落库（无 id）的用户无法按 id 删除，跳过
    if (typeof c.id !== 'number') continue
    if (!isProvisionUser(c.name, base)) continue
    const bound = Array.isArray(c.inbounds) ? c.inbounds : []
    if (bound.length === 0) continue
    // 全部入站都必须落在专属集合里；但凡有一个外部入站，就当作共享用户保留
    if (!bound.every((id) => ownedIds.has(id))) continue
    ids.push(c.id)
  }
  return ids
}

// 一次性算出一组中转要清理的专属入站 tag 与用户 id（去重）。
// 供「全部删除」使用：先收集再按序删除，避免边删边算导致数据漂移。
export function collectOwnedResources(
  relays: RelayCard[],
  allInbounds: InboundLike[],
  allClients: ClientLike[]
): { inboundTags: string[]; clientIds: number[] } {
  const inboundTags = new Set<string>()
  const clientIds = new Set<number>()
  for (const r of relays) {
    for (const t of ownedInboundTags(r, allInbounds)) inboundTags.add(t)
    for (const id of ownedClientIds(r, allInbounds, allClients)) clientIds.add(id)
  }
  return { inboundTags: [...inboundTags], clientIds: [...clientIds] }
}
