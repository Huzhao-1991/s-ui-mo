import { describe, it, expect } from 'vitest'
import {
  relayBaseOf,
  isProvisionUser,
  ownedInboundTags,
  ownedClientIds,
  collectOwnedResources,
} from './relayCleanup'

const inbounds = [
  { id: 1, tag: 'anytls-De01' },      // attach 借用的老入站
  { id: 2, tag: 'shop-in' },          // provision 专属入站
  { id: 3, tag: 'shop2-in' },         // 另一个 provision 专属入站
  { id: 4, tag: 'vless' },            // 普通入站
]

const clients = [
  { id: 10, name: 'De001', inbounds: [1] },        // attach 借用的用户
  { id: 20, name: 'shop', inbounds: [2] },         // provision 单用户
  { id: 21, name: 'shop-1', inbounds: [2] },       // provision 多用户之一
  { id: 22, name: 'shop-2', inbounds: [2] },       // provision 多用户之二
  { id: 30, name: 'shop2', inbounds: [3, 4] },     // 用户还挂在外部入站 -> 共享, 不删
  { id: 40, name: 'guest', inbounds: [2] },        // 名字不属于 base -> 不删
]

describe('relayBaseOf', () => {
  it('extracts base only from <base>-out tags', () => {
    expect(relayBaseOf('shop-out')).toBe('shop')
    expect(relayBaseOf('relay1-out')).toBe('relay1')
  })
  it('rejects attach tags and malformed out tags', () => {
    expect(relayBaseOf('anytls-De01')).toBeNull()
    expect(relayBaseOf('relay-zuboa9')).toBeNull()
    expect(relayBaseOf('-out')).toBeNull()
    expect(relayBaseOf('shop')).toBeNull()
  })
})

describe('isProvisionUser', () => {
  it('matches base and <base>-N', () => {
    expect(isProvisionUser('shop', 'shop')).toBe(true)
    expect(isProvisionUser('shop-1', 'shop')).toBe(true)
    expect(isProvisionUser('shop-12', 'shop')).toBe(true)
  })
  it('rejects other names and non-numeric suffixes', () => {
    expect(isProvisionUser('shop-vip', 'shop')).toBe(false)
    expect(isProvisionUser('shop2', 'shop')).toBe(false)
    expect(isProvisionUser('De001', 'shop')).toBe(false)
  })
})

describe('ownedInboundTags', () => {
  it('finds the paired <base>-in for a provision outbound', () => {
    const r = { outbound: 'shop-out', inbounds: ['shop-in'], users: ['shop'] }
    expect(ownedInboundTags(r, inbounds)).toEqual(['shop-in'])
  })
  it('returns nothing for attach relays', () => {
    const r = { outbound: 'relay-zuboa9', inbounds: ['anytls-De01'], users: ['De001'] }
    expect(ownedInboundTags(r, inbounds)).toEqual([])
  })
  it('ignores <base>-in that does not exist in the inbound table', () => {
    const r = { outbound: 'ghost-out', inbounds: ['ghost-in'], users: [] }
    expect(ownedInboundTags(r, inbounds)).toEqual([])
  })
})

describe('ownedClientIds', () => {
  it('returns only provision users bound solely to the owned inbound', () => {
    const r = { outbound: 'shop-out', inbounds: ['shop-in'], users: ['shop', 'shop-1', 'shop-2'] }
    expect(ownedClientIds(r, inbounds, clients)).toEqual([20, 21, 22])
  })
  it('excludes users also bound to an external inbound', () => {
    const r = { outbound: 'shop2-out', inbounds: ['shop2-in'], users: ['shop2'] }
    // shop2 (id 30) is also on inbound 4 (vless) -> shared, must be kept
    expect(ownedClientIds(r, inbounds, clients)).toEqual([])
  })
  it('returns nothing for attach relays', () => {
    const r = { outbound: 'relay-zuboa9', inbounds: ['anytls-De01'], users: ['De001'] }
    expect(ownedClientIds(r, inbounds, clients)).toEqual([])
  })
})

describe('collectOwnedResources', () => {
  it('deduplicates across multiple provision relays', () => {
    const relays = [
      { outbound: 'shop-out', inbounds: ['shop-in'], users: ['shop'] },
      { outbound: 'shop-out', inbounds: ['shop-in'], users: ['shop'] }, // duplicate card
      { outbound: 'relay-zuboa9', inbounds: ['anytls-De01'], users: ['De001'] }, // attach
    ]
    const res = collectOwnedResources(relays, inbounds, clients)
    expect(res.inboundTags).toEqual(['shop-in'])
    expect(res.clientIds).toEqual([20, 21, 22])
  })
  it('returns empty for attach-only relays', () => {
    const relays = [
      { outbound: 'relay-zuboa9', inbounds: ['anytls-De01'], users: ['De001'] },
    ]
    const res = collectOwnedResources(relays, inbounds, clients)
    expect(res.inboundTags).toEqual([])
    expect(res.clientIds).toEqual([])
  })
})
