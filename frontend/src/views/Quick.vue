<template>
  <!-- ======================================================================
    一键搭建节点（Hysteria2 / Trojan / AnyTLS / VLESS+Reality）
    --------------------------------------------------------------------
    面板左侧菜单里的独立入口，做的事很单一：选协议、填几个字段，直接在本机
    生成 N 个入站 + 每个入站上的用户，然后把节点链接摊出来。

    与「中转管理」的区别：那边是「入口 + 住宅 socks5 落地」，要出站和路由规则；
    这边不碰出站，建出来的就是本机直出的普通节点 —— 适合
    「手上有一台 VPS，想赶紧开几个节点给客户端用」的场景。

    四种协议的共同点：都必须跑 TLS（hy2 是 QUIC 固有要求；trojan / anytls
    的客户端也按 TLS 语义连接，裸跑的链接客户端认不了），所以 TLS 字段共用，
    自签那份客户端侧带 insecure，链接里会自动出现 insecure=1。

    差异点：
      - hysteria2 跑 QUIC/UDP，TLS 两侧写死 alpn=h3；可选 salamander 混淆
      - trojan / anytls 跑 TCP/TLS，alpn 留空不写死；没有混淆的概念
      - anytls 入站自带 padding_scheme（sing-anytls 的默认流量整形）
      - vless+reality 跑 TCP，借用真实站点的 TLS 握手（无需自己的域名/证书），
        用 api/keypairs?k=reality 现场生成密钥对，参数对齐 rainbowgag/Reality-
        脚本（4 字节 shortId / chrome|firefox|safari 随机指纹 / sniff 规则），
        链接带 encryption=none&spx=%2F&headerType=none&flow=xtls-rprx-vision。
        唯一会写 config 的协议：加一条 sniff action 规则让按域名分流生效
        （sing-box 1.13+ 的 sniff 只能在 route 里配，入站字段已被移除）。

    后端不需要任何新接口，全部复用：
      - api/keypairs?k=tls&o=<SNI>   现场签自签证书（hy2/trojan/anytls）
      - api/keypairs?k=reality       现场生成 Reality 密钥对（vless）
      - api/realitySni?ip=<addr>     自动按 IP 归属国挑延迟最低的域名（四协议通用的手动按钮）
      - api/dnsCheck?domain=<域名>   服务器侧 DNS 解析自检（选完伪装域名后兜底验证，
                                     DNS 坏了当场报警，免得客户端超时才暴露）
      - api/save object=tls          保存证书 / Reality 配置
      - api/save object=inbounds     建入站
      - api/save object=clients      addbulk 一次建完一个入站上的全部用户
      - api/save object=config       set 写 sniff 规则（仅 vless，攒批一次写）
      - api/clients?id=…             取带 links 的完整客户端行（链接弹窗用）
      - util/genLink.go              链接生成（含 mo7 的 VLESS Reality 格式）

    端口：默认从 10000-60000 随机挑没被占用的；也可以指定起始端口顺序分配。
    ====================================================================== -->
  <RelayLinks
    :visible="links.visible"
    :inbound-tags="links.tags"
    :title="links.title"
    :heading="$t('quick.linksTitle', { proto: protoName })"
    :desc="$t('quick.linksDesc', { proto: protoName })"
    @close="links.visible = false"
  />

  <v-row>
    <!-- 左：创建表单 -->
    <v-col cols="12" md="5">
      <v-card rounded="xl" elevation="3" :title="$t('quick.formTitle')" :subtitle="$t('quick.formSubtitle')">
        <v-card-text>
          <v-row dense>
            <v-col cols="12">
              <v-btn-toggle v-model="form.protocol" mandatory color="primary" density="compact">
                <v-btn value="hysteria2" size="small">{{ $t('quick.protoHy2') }}</v-btn>
                <v-btn value="trojan" size="small">{{ $t('quick.protoTrojan') }}</v-btn>
                <v-btn value="anytls" size="small">{{ $t('quick.protoAnytls') }}</v-btn>
                <v-btn value="vless" size="small">{{ $t('quick.protoVless') }}</v-btn>
              </v-btn-toggle>
              <p style="font-size: 0.78rem; opacity: 0.75; margin-top: 6px;">
                {{ $t('quick.protoHint_' + form.protocol) }}
              </p>
            </v-col>
            <v-col cols="6">
              <v-text-field
                v-model.number="form.count"
                type="number"
                min="1"
                max="50"
                :label="$t('quick.count')"
                :hint="$t('quick.countHint')"
                persistent-hint
              />
            </v-col>
            <v-col cols="6">
              <v-text-field
                v-model.number="form.perNode"
                type="number"
                min="1"
                max="50"
                :label="$t('quick.perNode')"
                :hint="$t('quick.perNodeHint')"
                persistent-hint
              />
            </v-col>
            <v-col cols="12">
              <v-text-field
                v-model="form.prefix"
                :label="$t('quick.prefix')"
                :hint="$t('quick.prefixHint')"
                persistent-hint
                :placeholder="form.protocol"
              />
            </v-col>
            <v-col cols="12">
              <v-switch
                v-model="form.autoPort"
                :label="$t('quick.autoPort')"
                :hint="$t('quick.autoPortHint')"
                persistent-hint
                color="primary"
                density="compact"
                hide-details="auto"
              />
            </v-col>
            <v-col v-if="!form.autoPort" cols="12">
              <v-text-field
                v-model.number="form.startPort"
                type="number"
                min="1"
                max="65535"
                :label="$t('quick.startPort')"
                :hint="$t('quick.startPortHint')"
                persistent-hint
              />
            </v-col>
            <v-col cols="12">
              <v-text-field
                v-model="form.address"
                :label="$t('quick.address')"
                :hint="$t('quick.addressHint')"
                persistent-hint
                :placeholder="defaultHost"
              />
            </v-col>
            <v-col cols="12">
              <v-text-field
                v-model="form.sni"
                :label="$t('quick.sni')"
                :hint="$t('quick.sniHint')"
                persistent-hint
                :placeholder="defaultHost"
              />
              <!-- 自动按 IP 归属国挑延迟最低的域名（四协议通用：hy2/trojan/anytls 作自签证书 CN+客户端 SNI，vless 作 Reality 伪装域名） -->
              <div class="d-flex align-center flex-wrap" style="gap: 8px; margin-top: 6px;">
                <v-btn
                  size="x-small"
                  variant="tonal"
                  color="primary"
                  :loading="sniSearching"
                  @click="autoPickSni()"
                >{{ $t('quick.sniAuto') }}</v-btn>
                <span v-if="sniPicked" style="font-size: 0.75rem; color: #4caf50;">
                  {{ $t('quick.sniAutoDone', { sni: sniPicked.sni, country: sniPicked.country, ms: sniPicked.latencyMs }) }}
                </span>
              </div>
              <!-- 服务器解析不了伪装域名：Reality 握手必失败，客户端表现为超时。
                   当场给出修复指引，别让用户对着「URL 测试超时」排查半天 -->
              <v-alert
                v-if="dnsBroken"
                type="error"
                variant="tonal"
                density="compact"
                style="margin-top: 8px; font-size: 0.8rem;"
              >{{ $t('quick.dnsBrokenHint') }}</v-alert>
            </v-col>
            <v-col cols="12">
              <v-select
                v-model="form.tlsId"
                :items="tlsOptions"
                :label="$t('quick.tls')"
                :hint="$t('quick.tlsHint')"
                persistent-hint
              />
            </v-col>
            <v-col v-if="form.protocol === 'hysteria2'" cols="12">
              <v-switch
                v-model="form.obfs"
                :label="$t('quick.obfs')"
                :hint="$t('quick.obfsHint')"
                persistent-hint
                color="primary"
                density="compact"
                hide-details="auto"
              />
            </v-col>
          </v-row>

          <v-alert v-if="result" :type="result.ok ? 'success' : 'warning'" density="compact" variant="tonal" class="mt-4">
            {{ result.text }}
          </v-alert>
        </v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn
            color="primary"
            variant="tonal"
            prepend-icon="mdi-flash"
            :loading="loading"
            @click="create"
          >
            {{ $t('quick.create') }}
          </v-btn>
        </v-card-actions>
      </v-card>
    </v-col>

    <!-- 右：当前协议已有的节点，随时能再看链接 -->
    <v-col cols="12" md="7">
      <v-card rounded="xl" elevation="3" :title="$t('quick.existingTitle', { proto: protoName })" :subtitle="$t('quick.existingSubtitle', { proto: protoName })">
        <v-card-text>
          <div v-if="rows.length === 0" style="text-align: center; opacity: 0.6; padding: 28px;">
            {{ $t('quick.empty', { proto: protoName }) }}
          </div>
          <v-table v-else density="compact">
            <thead>
              <tr>
                <th>{{ $t('quick.colTag') }}</th>
                <th>{{ $t('quick.colPort') }}</th>
                <th>{{ $t('quick.colUsers') }}</th>
                <th>{{ $t('quick.colTls') }}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in rows" :key="r.id">
                <td>{{ r.tag }}</td>
                <td>{{ r.port }}</td>
                <td>{{ r.users }}</td>
                <td>{{ r.tls }}</td>
                <td style="text-align: end;">
                  <v-btn
                    size="small"
                    variant="text"
                    color="primary"
                    prepend-icon="mdi-link-variant"
                    @click="openLinks([r.tag], r.tag)"
                  >
                    {{ $t('quick.links') }}
                  </v-btn>
                </td>
              </tr>
            </tbody>
          </v-table>
        </v-card-text>
      </v-card>
    </v-col>
  </v-row>
</template>

<script lang="ts">
import Data from '@/store/modules/data'
import HttpUtils from '@/plugins/httputil'
import RandomUtil from '@/plugins/randomUtil'
import { i18n } from '@/locales'
import { push } from 'notivue'
import { InTypes, createInbound } from '@/types/inbounds'
import { createClient } from '@/types/clients'
import RelayLinks from '@/layouts/modals/RelayLinks.vue'
import { currentHost, isIpAddress, normalizeHost, safeName } from '@/plugins/naming'

// 端口随机范围，与「入站管理」页新建入站、「中转向导」用的是同一段。
const PORT_MIN = 10000
const PORT_MAX = 60000

// hy2 的 QUIC 只跑 h3，TLS 两侧都显式写上，省得依赖 sing-box 的默认值。
const HY2_ALPN = ['h3']

// Reality 的握手目标端口。脚本固定 443（借真实站点的 TLS 握手）。
const REALITY_DEST_PORT = 443
// 对齐 rainbowgag/Reality-：fingerprint 从 chrome/firefox/safari 随机挑。
const REALITY_FINGERPRINTS = ['chrome', 'firefox', 'safari']

// 四种协议的差异全部收在这张表里：
//   type   —— 入站工厂用的 InTypes 枚举
//   cred   —— 用户凭据写在 config 的哪个键下。hy2/trojan/anytls 都按 password
//             认证（name 同时是会话/统计标识，缺了流量统计会是空白）；
//             vless 走 uuid+flow（createClient 默认就带），不覆盖成 password。
//   suffix —— 自签 TLS 配置名的协议后缀
//   alpn   —— hy2 写死 h3；trojan / anytls 留空不写死
//   reality—— 是否走 Reality 密钥对（而非自签证书）
type ProtoKey = 'hysteria2' | 'trojan' | 'anytls' | 'vless'
const PROTOCOLS: Record<ProtoKey, {
  type: string, cred: string, suffix: string, alpn?: string[], reality?: boolean
}> = {
  hysteria2: { type: InTypes.Hysteria2, cred: 'hysteria2', suffix: 'hy2', alpn: HY2_ALPN },
  trojan:    { type: InTypes.Trojan,    cred: 'trojan',    suffix: 'trojan' },
  anytls:    { type: InTypes.AnyTls,    cred: 'anytls',    suffix: 'anytls' },
  vless:     { type: InTypes.VLESS,     cred: 'vless',     suffix: 'reality', reality: true },
}

export default {
  components: { RelayLinks },
  data() {
    return {
      loading: false,
      result: <any>null,
      form: {
        protocol: <ProtoKey>'hysteria2',
        count: 1,          // 建几个节点
        perNode: 1,        // 每个节点上几个用户
        prefix: 'hy2',     // tag / 用户名的前缀
        autoPort: true,    // true = 随机挑空闲端口；false = 从 startPort 顺序分配
        startPort: 20000,
        address: '',       // 写进入站 addrs，链接里就用它；留空回退到面板域名
        sni: '',           // 自签证书的域名，同时作为客户端 SNI
        tlsId: 0,          // 0 = 现场自签；>0 = 复用已有证书配置
        obfs: false,       // salamander 混淆（仅 hysteria2）
      },
      // 自动选域名（四协议通用）：加载态与结果展示
      sniSearching: false,
      sniPicked: <any>null,
      // 服务器 DNS 自检失败标记：true 时在 SNI 框下显示修复指引。
      // 服务器解析不了伪装域名 = Reality 握手必失败（failed to dial dest），
      // 客户端表现就是 URL 测试超时，提前报警省得用户对着超时排查半天。
      dnsBroken: false,
      links: {
        visible: false,
        tags: <string[]>[],
        title: '',
      },
    }
  },
  watch: {
    // 换协议时把前缀重置成对应默认值 —— 上次填的 hy2 前缀拖到 trojan 上只会困惑。
    'form.protocol'(v: ProtoKey) {
      this.form.prefix = v
      this.sniPicked = null
    },
  },
  computed: {
    proto(): (typeof PROTOCOLS)[ProtoKey] {
      return PROTOCOLS[this.form.protocol] || PROTOCOLS.hysteria2
    },
    protoName(): string {
      return i18n.global.t('quick.proto' + this.form.protocol.charAt(0).toUpperCase() + this.form.protocol.slice(1))
        || this.form.protocol
    },
    defaultHost(): string {
      return currentHost()
    },
    // TLS 下拉：vless+reality 列 Reality 密钥对配置 + 现场生成，
    // 其它协议列带服务端证书的配置 + 现场自签（两条链路互不串用）。
    tlsOptions(): { title: string, value: number }[] {
      const list = Data().tlsConfigs || []
      if (this.proto.reality) {
        const opts = list
          .filter((t: any) => t.server?.reality?.enabled)
          .map((t: any) => ({ title: t.name, value: t.id }))
        return [{ title: i18n.global.t('quick.tlsRealityAuto'), value: 0 }, ...opts]
      }
      const opts = list
        .filter((t: any) => t.server?.enabled && (
          (Array.isArray(t.server?.certificate) && t.server.certificate.length > 0) ||
          t.server?.certificate_path ||
          t.server?.certificate_provider
        ))
        .map((t: any) => ({ title: t.name, value: t.id }))
      return [{ title: i18n.global.t('quick.tlsSelfSigned'), value: 0 }, ...opts]
    },
    // 当前协议的已有入站列表：按端口排序，用户数从客户端表里数出来。
    rows(): { id: number, tag: string, port: number, users: number, tls: string }[] {
      const clients = Data().clients || []
      const type = this.proto.type
      return (Data().inbounds || [])
        .filter((i: any) => i.type === type)
        .map((i: any) => ({
          id: i.id,
          tag: i.tag,
          port: i.listen_port,
          users: clients.filter((c: any) => Array.isArray(c.inbounds) && c.inbounds.includes(i.id)).length,
          tls: i.tls_id > 0 ? i18n.global.t('enable') : i18n.global.t('disable'),
        }))
        .sort((a: any, b: any) => (a.port || 0) - (b.port || 0))
    },
  },
  methods: {
    openLinks(tags: string[], title: string) {
      this.links.tags = tags
      this.links.title = title
      this.links.visible = true
    },
    // -----------------------------------------------------------------
    // 端口分配。同一批里也不能重复，所以每个取完就记进集合。
    // 随机模式最多试 300×N 次；手动模式从起始端口往上找空位。
    // 返回的数组长度不足 count 就说明没有足够端口，调用方直接中止。
    // -----------------------------------------------------------------
    allocPorts(count: number): number[] {
      const used = new Set<number>(
        (Data().inbounds || [])
          .map((i: any) => i.listen_port)
          .filter((p: any) => Number.isInteger(p))
      )
      const ports: number[] = []
      if (this.form.autoPort) {
        for (let attempt = 0; attempt < 300 * count && ports.length < count; attempt++) {
          const port = RandomUtil.randomIntRange(PORT_MIN, PORT_MAX)
          if (used.has(port)) continue
          used.add(port)
          ports.push(port)
        }
        return ports
      }
      let port = Math.floor(this.form.startPort) || PORT_MIN
      while (ports.length < count && port <= 65535) {
        if (!used.has(port)) {
          used.add(port)
          ports.push(port)
        }
        port++
      }
      return ports
    },
    makeTagPicker(): (base: string) => string {
      const used = new Set<string>([
        ...(Data().outbounds || []).map((o: any) => o.tag),
        ...(Data().endpoints || []).map((e: any) => e.tag),
        ...(Data().inbounds || []).map((i: any) => i.tag),
      ])
      return (base: string) => {
        let tag = base
        let n = 1
        while (used.has(tag)) tag = base + '-' + (n++)
        used.add(tag)
        return tag
      }
    },
    // -----------------------------------------------------------------
    // 随机数、自动选域名、现场签 Reality 密钥对。
    // 自动选域名四协议通用（vless 建站时还会自动触发一次）；Reality 参数规范
    // 与中转向导一致（mo7 对齐 rainbowgag/Reality- 脚本）。
    // -----------------------------------------------------------------
    randomHex(n: number): string {
      const buf = new Uint8Array(n)
      window.crypto.getRandomValues(buf)
      return Array.from(buf).map((b: number) => ('0' + b.toString(16)).slice(-2)).join('')
    },
    // 按服务器公网 IP 的归属国测候选域名的 TCP 443 延迟，挑最低的填进伪装域名。
    // 浏览器测不了任意域名的 TCP 延迟（跨域），也拿不到服务器出口 IP，必须走后端
    // api/realitySni。不传 ip：归属国取服务器自己的公网 IP（传节点地址会被 CDN
    // 域名、访客 IP 之类误导成别国）。
    // manual=false 表示建站时自动调用（不弹失败提示，返回是否成功）；
    // manual=true 是用户点「自动选域名」按钮（成功/失败都弹提示）。
    // 后端所有候选都探测失败时返回 allFailed=true 并附带 DNS 诊断 —— 这种
    // 情况 sni 只是服务器所在国候选表的第一项（不是全球最低），自动建站时
    // 仍拿它兜底，但按失败返回并给出修复指引，不能当成功报喜。
    async autoPickSni(manual = true): Promise<boolean> {
      if (this.sniSearching) return false
      this.sniSearching = true
      this.sniPicked = null
      try {
        const res = await HttpUtils.get<any>('api/realitySni')
        if (res.success && res.obj?.sni) {
          const sni = String(res.obj.sni)
          const country = res.obj.country || '?'
          if (!res.obj.allFailed) {
            this.form.sni = sni
            this.sniPicked = {
              sni,
              country,
              latencyMs: res.obj.latencyMs ?? 0,
            }
            this.dnsBroken = false
            if (manual) {
              push.success({ message: i18n.global.t('quick.sniAutoDone', {
                sni: this.sniPicked.sni, country: this.sniPicked.country, ms: this.sniPicked.latencyMs }) })
            }
            return true
          }
          // allFailed：自动建站时把该国第一项填上兜底（至少是对应国家的域名），
          // 手动点按钮时不填，避免把连不上的域名悄悄写进表单。
          if (!manual) this.form.sni = sni
          if (res.obj.dnsOk === false) {
            this.dnsBroken = true
            if (manual) push.error({ message: i18n.global.t('quick.sniDnsFail') })
            return false
          }
          this.dnsBroken = false
          if (manual) push.error({ message: i18n.global.t('quick.sniAutoFail') })
          return false
        }
        this.dnsBroken = false
        if (manual) push.error({ message: i18n.global.t('quick.sniAutoFail') })
        return false
      } catch (e) {
        if (manual) push.error({ message: i18n.global.t('quick.sniAutoFail') })
        return false
      } finally {
        this.sniSearching = false
      }
    },
    // 服务器侧 DNS 兜底验证：伪装域名必须能被服务器自己解析（Reality 握手
    // 要 dial dest），解析不了当场报警。失败只警告不拦建站 —— 用户可以先
    // 把节点建出来，修好 DNS（如 systemctl enable --now systemd-resolved）后即用。
    async verifyServerDns(domain: string): Promise<boolean> {
      try {
        const res = await HttpUtils.get<any>('api/dnsCheck', { domain })
        const ok = !!(res.success && res.obj?.ok)
        this.dnsBroken = !ok
        return ok
      } catch (e) {
        // 接口异常不能误报成 DNS 坏了（老版本面板没有这个接口）
        return true
      }
    },
    // Reality 密钥对：选了已有配置就复用；否则现场生成一对。
    // 一批节点共用一份 —— 域名相同，签 N 份只会在 TLS 列表里堆垃圾。
    // 参数对齐脚本：short_id=['',4字节hex]、fingerprint=chrome|firefox|safari 随机。
    async ensureRealityTls(prefix: string): Promise<number> {
      if (this.form.tlsId > 0) return this.form.tlsId

      const msg = await HttpUtils.get<string[]>('api/keypairs', { k: 'reality' })
      if (!msg.success || !msg.obj) {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }
      let priv = ''
      let pub = ''
      msg.obj.forEach((line: string) => {
        if (line.startsWith('PrivateKey')) priv = line.substring(12).trim()
        if (line.startsWith('PublicKey')) pub = line.substring(11).trim()
      })
      if (priv == '' || pub == '') {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }

      // 伪装域名必须是真域名：填 IP（面板地址常是 IP）会让 Reality 握手失败、
      // 客户端表现为连接超时。空/纯 IP 时自动按服务器公网 IP 归属国挑延迟最小的。
      let dest = normalizeHost(this.form.sni)
      if (!dest || isIpAddress(dest)) {
        await this.autoPickSni(false)
        dest = normalizeHost(this.form.sni)
        if (!dest || isIpAddress(dest)) {
          // 后端连所在国候选表都没给出（接口异常等）：不再写死某个公共域名，
          // 宁可报错让用户重试，也不能绕过「按服务器归属国选域名」的规则。
          push.error({ message: i18n.global.t('quick.sniAutoFail') })
          return 0
        }
      }
      // 兜底验证：伪装域名必须能被服务器自己解析（握手要 dial dest）。
      // 服务器 DNS 坏（如 systemd-resolved 没起）时面板一切正常、客户端却
      // 必然超时 —— 这里当场报警给出修复指引，失败只警告不拦建站。
      await this.verifyServerDns(dest)
      const shortId = this.randomHex(4)
      const fingerprint = REALITY_FINGERPRINTS[RandomUtil.randomInt(REALITY_FINGERPRINTS.length)]
      const tlsName = prefix + '-reality-' + RandomUtil.randomLowerAndNum(4)
      const tls: any = {
        id: 0,
        name: tlsName,
        server: {
          enabled: true,
          // reality 服务端仍要报一个 SNI，就用伪装域名
          server_name: dest,
          reality: {
            enabled: true,
            handshake: { server: dest, server_port: REALITY_DEST_PORT },
            private_key: priv,
            short_id: ['', shortId],
          },
        },
        client: {
          reality: { enabled: true, public_key: pub },
          utls: <any>{ enabled: true, fingerprint },
        },
      }
      if (!await Data().save('tls', 'new', tls)) return 0
      const saved = (Data().tlsConfigs || []).find((t: any) => t.name == tlsName)
      if (!saved?.id) {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }
      return saved.id
    },
    // -----------------------------------------------------------------
    // TLS：选了已有配置就复用；否则现场签一张自签证书。
    // 一批节点共用同一份证书 —— 域名一样，签 N 份只会在 TLS 列表里堆垃圾。
    // 自签的客户端侧带 insecure: true，后端 LinkGenerator 会写成 insecure=1。
    // alpn 只给 hysteria2 写 h3（QUIC 只跑 h3）；trojan / anytls 留空，
    // 不写死免得跟客户端对不上。
    // -----------------------------------------------------------------
    async ensureTls(prefix: string): Promise<number> {
      if (this.form.tlsId > 0) return this.form.tlsId

      const sni = normalizeHost(this.form.sni) || currentHost() || 'www.bing.com'
      const msg = await HttpUtils.get<string[]>('api/keypairs', { k: 'tls', o: sni })
      if (!msg.success || !Array.isArray(msg.obj) || msg.obj.length == 0) {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }
      // 后端一次性给出「私钥 PEM + 证书 PEM」，按 BEGIN/END 标记切开。
      const key: string[] = []
      const cert: string[] = []
      let mode = ''
      msg.obj.forEach((line: string) => {
        if (line === '-----BEGIN PRIVATE KEY-----') { mode = 'key'; key.push(line) }
        else if (line === '-----END PRIVATE KEY-----') { key.push(line); mode = '' }
        else if (line === '-----BEGIN CERTIFICATE-----') { mode = 'cert'; cert.push(line) }
        else if (line === '-----END CERTIFICATE-----') { cert.push(line); mode = '' }
        else if (mode === 'key') key.push(line)
        else if (mode === 'cert') cert.push(line)
      })
      if (key.length == 0 || cert.length == 0) {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }

      const tlsName = prefix + '-' + this.proto.suffix + '-' + RandomUtil.randomLowerAndNum(4)
      const tls: any = {
        id: 0,
        name: tlsName,
        server: {
          enabled: true,
          server_name: sni,
          certificate: cert,
          key: key,
        },
        client: {
          // 自签证书只能靠 insecure 过，链接里会带 insecure=1
          insecure: true,
        },
      }
      if (this.proto.alpn) {
        tls.server.alpn = this.proto.alpn
        tls.client.alpn = this.proto.alpn
      }
      if (!await Data().save('tls', 'new', tls)) return 0
      const saved = (Data().tlsConfigs || []).find((t: any) => t.name == tlsName)
      if (!saved?.id) {
        push.error({ message: i18n.global.t('quick.noTls') })
        return 0
      }
      return saved.id
    },
    // -----------------------------------------------------------------
    // 一键创建：端口 → TLS → 逐个入站 → 每个入站的用户（addbulk）。
    // 用户凭据：hy2/trojan/anytls 按密码认证，写 config.<cred>={name,password}；
    // vless 走 uuid+flow（createClient 默认已带），只把 name 同步过去。
    // VLESS+Reality 额外攒 sniff 规则，最后一次性写 config（唯一会重启核心的 object）。
    // -----------------------------------------------------------------
    async create() {
      const count = Math.min(Math.max(Math.floor(this.form.count) || 1, 1), 50)
      const perNode = Math.min(Math.max(Math.floor(this.form.perNode) || 1, 1), 50)
      const protoKey: ProtoKey = this.form.protocol
      const proto = this.proto
      const prefix = safeName(this.form.prefix) || protoKey

      const ports = this.allocPorts(count)
      if (ports.length < count) {
        push.error({ message: i18n.global.t('quick.noPort') })
        return
      }

      this.loading = true
      this.result = null
      try {
        // vless+reality 走专属的 Reality 密钥对，其余三协议用自签证书
        const tlsId = proto.reality ? await this.ensureRealityTls(prefix) : await this.ensureTls(prefix)
        if (!tlsId) return

        const pickTag = this.makeTagPicker()
        const addr = normalizeHost(this.form.address)
        const takenNames = new Set<string>((Data().clients || []).map((c: any) => c.name))
        const tags: string[] = []
        const failed: string[] = []
        const sniffRules: any[] = []  // 仅 vless+reality：先嗅探再按域名分流
        let users = 0

        for (let i = 0; i < count; i++) {
          const base = count == 1 ? prefix : prefix + '-' + (i + 1)
          const tag = pickTag(base)
          const port = ports[i]

          // 1) 入站。addrs / out_json 是「入站管理」页新建时也会带的字段，
          //    缺了它们客户端链接就拼不出来。anytls 工厂自带 padding_scheme。
          const inbound: any = createInbound(proto.type, {
            id: 0, tag, listen: '::', listen_port: port, tls_id: tlsId,
          })
          if (protoKey === 'hysteria2' && this.form.obfs) {
            // 每个入站一把混淆密码，链接里会带 obfs=salamander&obfs-password=...
            inbound.obfs = { type: 'salamander', password: RandomUtil.randomSeq(16) }
          }
          inbound.addrs = addr ? [{ server: addr, server_port: port, remark: '' }] : []
          inbound.out_json = {}
          if (!await Data().save('inbounds', 'new', inbound)) {
            failed.push(base)
            continue
          }
          const savedInbound = (Data().inbounds || []).find((x: any) => x.tag == tag)
          if (!savedInbound?.id) {
            failed.push(base)
            continue
          }

          // VLESS+Reality：给这个入站攒一条 sniff action 规则。sing-box 1.13+
          // 移除了入站的 sniff 字段，只能走 route；每条规则只作用于本批入站。
          if (proto.reality) {
            sniffRules.push({ inbound: [tag], action: 'sniff', sniffer: ['http', 'tls', 'quic'] })
          }

          // 2) 用户。名字重复就加序号，不然 addbulk 会因重名整批失败。
          const clients: any[] = []
          for (let u = 0; u < perNode; u++) {
            let userName = perNode == 1 ? base : base + '-' + (u + 1)
            let seq = 1
            while (takenNames.has(userName)) userName = (perNode == 1 ? base : base + '-' + (u + 1)) + '-' + (seq++)
            takenNames.add(userName)

            const client: any = createClient({ name: userName, inbounds: [savedInbound.id] })
            const cfg = client.config || {}
            if (proto.reality) {
              // vless 客户端默认就带 uuid + flow=xtls-rprx-vision，这里只同步 name
              cfg.vless = { ...(cfg.vless || {}), name: userName }
            } else {
              cfg[proto.cred] = { name: userName, password: RandomUtil.randomSeq(16) }
            }
            client.config = cfg
            clients.push(client)
          }
          // addbulk：一个节点的用户整批一次提交，别一个个存。
          if (!await Data().save('clients', 'addbulk', clients)) {
            failed.push(base)
            continue
          }

          users += clients.length
          tags.push(tag)
        }

        if (tags.length === 0) {
          this.result = { ok: false, text: i18n.global.t('quick.fail', { list: failed.join(', ') }) }
          push.error({ message: this.result.text })
          return
        }

        // VLESS+Reality：把本批的 sniff 规则攒到一起写 config（只重启一次核心）。
        // 追加在已有规则后面，不动用户原有配置；sniff 排最前，先嗅探再路由。
        if (sniffRules.length > 0) {
          const config = JSON.parse(JSON.stringify(Data().config || {}))
          if (!config.route) config.route = {}
          if (!Array.isArray(config.route.rules)) config.route.rules = []
          config.route.rules.push(...sniffRules)
          if (!await Data().save('config', 'set', config)) {
            push.error({ message: i18n.global.t('quick.sniffFail') })
          }
        }

        const done = i18n.global.t('quick.created', { n: tags.length, users, proto: this.protoName })
        this.result = failed.length == 0
          ? { ok: true, text: done }
          : { ok: false, text: done + ' / ' + i18n.global.t('quick.fail', { list: failed.join(', ') }) }
        push.success({ title: i18n.global.t('success'), message: done })

        // 3) 建完直接把链接摊出来（复制 / 二维码 / Base64 整包）。
        this.openLinks(tags, prefix)
      } catch (e: any) {
        push.error({ message: i18n.global.t('error.invalidData') + ': ' + (e?.toString() ?? '') })
      } finally {
        this.loading = false
      }
    },
  },
}
</script>
