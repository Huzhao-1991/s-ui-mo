import { beforeEach, describe, expect, it, vi } from 'vitest'

const state = vi.hoisted(() => ({
  clients: [
    { id: 1, name: 'u1' },
    { id: 2, name: 'u2' },
    { id: 3, name: 'u3' },
    { id: 4, name: 'u4' },
    { id: 5, name: 'u5' },
    { id: 6, name: 'u6' },
  ],
  subURI: 'https://panel.example/sub/',
}))

const get = vi.hoisted(() => vi.fn())

vi.mock('@/store/modules/data', () => ({ default: () => state }))
vi.mock('@/plugins/httputil', () => ({ default: { get } }))
vi.mock('notivue', () => ({ push: { error: vi.fn(), success: vi.fn() } }))
vi.mock('clipboard', () => ({ default: class Clipboard {} }))

async function loadComponent() {
  return (await import('./ExportLinks.vue')).default as any
}

function makeVm(clientIds: number[]) {
  return {
    clientIds,
    loading: false,
    tab: 'sub',
    format: 'plain',
    text: '',
    count: 0,
    subList: [] as Array<{ name: string, uri: string }>,
  }
}

describe('ExportLinks selected-client export', () => {
  beforeEach(() => {
    get.mockReset()
    get.mockImplementation(async (_url: string, params: { id: string }) => {
      const ids = params.id.split(',').map(Number)
      return {
        success: true,
        msg: '',
        obj: {
          clients: ids.map(id => ({
            id,
            links: [
              { type: 'local', uri: `vless://user-${id}` },
              { type: 'sub', uri: `https://panel.example/sub/u${id}` },
            ],
          })),
        },
      }
    })
  })

  it('declares the clientIds prop passed by Clients.vue', async () => {
    const component = await loadComponent()
    expect(component.props.clientIds).toBeDefined()
  })

  it('exports only the five selected users, not the whole table', async () => {
    const component = await loadComponent()
    const vm = makeVm([1, 2, 3, 4, 5])

    await component.methods.load.call(vm)

    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith('api/clients', { id: '1,2,3,4,5' })
    expect(vm.subList.map((s: { name: string }) => s.name)).toEqual(['u1', 'u2', 'u3', 'u4', 'u5'])
    expect(vm.count).toBe(5)
    expect(vm.text).toBe(['vless://user-1', 'vless://user-2', 'vless://user-3', 'vless://user-4', 'vless://user-5'].join('\n'))
    expect(vm.loading).toBe(false)
  })

  it('exports all users when nothing is selected', async () => {
    const component = await loadComponent()
    const vm = makeVm([])

    await component.methods.load.call(vm)

    expect(get).toHaveBeenCalledWith('api/clients', { id: '1,2,3,4,5,6' })
    expect(vm.subList).toHaveLength(6)
    expect(vm.count).toBe(6)
  })
})
