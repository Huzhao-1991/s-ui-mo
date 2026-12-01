import { describe, it, expect } from 'vitest'
import { isIpAddress, normalizeHost } from './naming'

// VLESS+Reality 的伪装域名不能是 IP（否则握手失败、客户端超时）。
// isIpAddress 决定「一键建站时是否要自动挑冷门域名」，这里锁住它的判定。
describe('isIpAddress', () => {
  it('recognises IPv4 (including out-of-range octets — still an IP shape)', () => {
    expect(isIpAddress('82.139.242.24')).toBe(true)
    expect(isIpAddress('127.0.0.1')).toBe(true)
    expect(isIpAddress('999.1.1.1')).toBe(true)
  })

  it('recognises IPv6', () => {
    expect(isIpAddress('::1')).toBe(true)
    expect(isIpAddress('2606:4700:4700::1111')).toBe(true)
  })

  it('accepts real hostnames used as Reality SNI', () => {
    expect(isIpAddress('computerhistory.org')).toBe(false)
    expect(isIpAddress('www.technik-museum.de')).toBe(false)
    expect(isIpAddress('www.apple.com')).toBe(false)
  })

  it('returns false for empty input', () => {
    expect(isIpAddress('')).toBe(false)
  })
})

// normalizeHost 会把误粘的 scheme/path 去掉，再交给 isIpAddress 判定。
describe('normalizeHost + isIpAddress', () => {
  it('strips scheme before deciding it is an IP', () => {
    expect(isIpAddress(normalizeHost('http://82.139.242.24/app/'))).toBe(true)
    expect(isIpAddress(normalizeHost('https://computerhistory.org/x'))).toBe(false)
  })
})
