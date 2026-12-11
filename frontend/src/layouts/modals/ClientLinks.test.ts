import { beforeEach, describe, expect, it, vi } from 'vitest'

const get = vi.hoisted(() => vi.fn())
const pushError = vi.hoisted(() => vi.fn())
vi.mock('@/plugins/httputil', () => ({ default: { get } }))
vi.mock('notivue', () => ({ push: { error: pushError, success: vi.fn() } }))
vi.mock('clipboard', () => ({ default: class Clipboard {} }))

async function loadComponent() {
  return (await import('./ClientLinks.vue')).default as any
}

function makeVm(clientIds: number[]) {
  return {
    clientIds,
    loading: false,
    groups: [] as Array<{ name: string, links: string[] }>,
    isNodeLink: (link: any) => /^(vless|vmess|trojan|hysteria2|anytls|ss|tuic):\/\//i.test(link?.uri ?? '') && link?.type === 'local',
  }
}

describe('ClientLinks selected-client export', () => {
  beforeEach(() => {
    get.mockReset()
    pushError.mockReset()
    get.mockResolvedValue({
      success: true,
      msg: '',
      obj: {
        clients: [1, 2, 3, 4, 5].map(id => ({
          id,
          name: `u${id}`,
          links: [
            { type: 'local', uri: `hysteria2://user-${id}` },
            { type: 'local', uri: `trojan://user-${id}` },
            { type: 'local', uri: `socks5://landing-${id}` },
            { type: 'sub', uri: `https://panel.example/sub/u${id}` },
            { type: 'external', uri: `vless://external-${id}` },
          ],
        })),
      },
    })
  })

  it('requests only the selected users and keeps their order', async () => {
    const component = await loadComponent()
    const vm = makeVm([5, 3, 1])
    await component.methods.load.call(vm)
    expect(get).toHaveBeenCalledWith('api/clients', { id: '5,3,1' })
    expect(vm.groups.map((g: any) => g.name)).toEqual(['u5', 'u3', 'u1'])
    expect(vm.loading).toBe(false)
  })

  it('exports non-vless node protocols but excludes socks, subscriptions and external links', async () => {
    const component = await loadComponent()
    const vm = makeVm([1, 2, 3, 4, 5])
    await component.methods.load.call(vm)
    expect(vm.groups).toHaveLength(5)
    expect(vm.groups[0].links).toEqual(['hysteria2://user-1', 'trojan://user-1'])
  })

  it('resets loading and reports request failures', async () => {
    get.mockResolvedValue({ success: false, msg: 'boom', obj: null })
    const component = await loadComponent()
    const vm = makeVm([1])
    await component.methods.load.call(vm)
    expect(vm.loading).toBe(false)
    expect(pushError).toHaveBeenCalledOnce()
  })

  it('does not request anything when no user is selected', async () => {
    const component = await loadComponent()
    const vm = makeVm([])
    await component.methods.load.call(vm)
    expect(get).not.toHaveBeenCalled()
    expect(vm.loading).toBe(false)
  })
})
