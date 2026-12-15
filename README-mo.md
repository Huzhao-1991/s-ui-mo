# S-UI 1.6.10 魔改版

基于 [alireza0/s-ui](https://github.com/alireza0/s-ui) **v1.6.10**（当前上游最新）的二次开发版本。

这个仓库从 1.6.3 起步，历经 1.6.5 基线（`1.6.5-mo1` → `1.6.5-mo13`），现整体平移到 1.6.10 基线，
版本串跟着上游走：`1.6.10-mo1` 起的后缀计数从头开始。换基线时把 mo 全部魔改重放到完整的
上游 1.6.10 源码上，一次性吸收上游 v1.6.6 → v1.6.10 的所有改进（详见 §2.13）。

上游版权归原作者，本项目遵循 GPL-3.0。

---

## 1. 和魔改版的关系：为什么没有照搬

原魔改版基于 **v1.4.2**，而 1.6.5 中间隔了 1.5.0 → 1.6.5 共十二个版本（下表是当初迁到 1.6.5 时的比对；1.6.10 沿用同样的判断）。逐文件比对后，
**它 README 里主打的几项功能，上游早已并入，而且实现更好**，所以没有搬：

| 魔改版声称的功能 | 1.6.5 现状 | 本次处置 |
|---|---|---|
| 阶段1：协议模板（一键建 VLESS+Reality 等） | `core/protocol/` 已内置，且比魔改版**多** `snell`、`shadowsocks` | 不搬 |
| `core/inbound_users.go` 客户端批量处理 | 已内置 | 不搬 |
| Reject SSL handshake for unknown SNI | 已内置，且额外支持**证书热重载**（`certReloader`） | 不搬 |
| hashed panel password | 已内置且更完整：`subtle.ConstantTimeCompare` + `BurnPasswordCheck` 防用户名枚举 | 不搬 |
| 用 `X-Forwarded-For` 取客户端 IP | 1.6.5 改用 `c.ClientIP()`，走 gin 受信代理白名单，伪造头无效 | 不搬 |

真正还差、需要自己动手的是下面这些。

---

## 2. 本次新增/移植的功能

### 2.1 全自动安装（`SUI_AUTO=1`）

```bash
SUI_AUTO=1 bash <(curl -Ls https://raw.githubusercontent.com/<你的仓库>/main/install.sh)
```

- 全程零交互。新机器上**随机生成**管理员账号、密码、面板路径、订阅路径，装完打印一次。
- **已装过的机器走「保留现有设置」分支**，不动账号与路径。这条规则是自更新功能的地基：
  Web 点一下升级也是以 `SUI_AUTO=1` 重跑 install.sh，如果这里重新生成账号，点一下就把自己锁在面板外。
- 端口被占用时自动顺延（默认从 2095/2096 起找空闲端口），不再出现「装完起不来且没有原因」。
- 可用环境变量覆盖：`SUI_PORT` `SUI_PATH` `SUI_SUB_PORT` `SUI_SUB_PATH` `SUI_USER` `SUI_PASSWORD`。

### 2.2 面板自更新（Web 一键升级）

设置页点按钮 → 后端查 GitHub 最新 release → 下载 `install.sh` → **脱离面板进程**执行 → 装完重启面板。

- `service/panel.go`：`GetUpdateInfo` / `StartUpdate` / `downloadPanelUpdater` / `fetchLatestPanelVersion`。
- 关键点是**让更新进程活过面板自己**：优先用 `systemd-run` 起独立 unit；拿不到 systemd（容器等）退回 `setsid` 脱离进程组。否则脚本装到一半，父进程被杀，留下装了一半的树。
- 下载的脚本有 2MB 上限，避免异常响应把磁盘写满。
- 版本比较按「三段主版本号 → 后缀等级 → 后缀序号」来做，**能正确处理 `mo9` 与 `mo10`**（纯字符串比较会判反）。
- 仓库地址不写死：构建期 `-ldflags -X .../config.PanelRepo=owner/repo`，或运行期环境变量 `SUI_PANEL_REPO` 覆盖。

### 2.3 服务器列表 + 中转（多节点集中管理）

新增一张 `servers` 表和一组接口，让一个面板能直接管理**其它 s-ui 实例**，不用二次登录。

- 列表页 `/servers`：增删改查、在线探测（显示往返延迟 / `unreachable` / `bad token`）。
- 点「管理」→ 前端开始给所有请求带 `X-Remote-Server` 头 → 后端把请求转发到目标实例的 **APIv2**（用该条目里存的 Token 鉴权）。
- 于是整个面板 UI（入站、客户端、路由、TLS…）都在编辑那台远端机器。
- 侧边栏标题下方会显示「当前正在管理 XXX」，列表页顶部有「返回本机面板」，**切错不会不知道**。
- 选择持久化在 localStorage，刷新页面不会悄悄退回本机。
- 删除条目时可勾选「同时删除该服务器上的全部入站」（默认关闭，破坏性操作）。

哪些动作**永远在本机执行、绝不转发**：服务器列表本身、登录/登出、Token 管理、改密码、在线探测。
否则远端就能通过代理改掉本机的凭据。

### 2.4 安装 / 卸载修复

- 新增 `install.sh purge`：只依赖 root，**不依赖任何已安装文件**，把 `/usr/local/s-ui`、`/etc/s-ui`、`/usr/bin/s-ui` 和服务定义全部清掉。
- `s-ui uninstall` / 菜单卸载项**不再先检查「是否已安装」**：装到一半失败时状态本就是「未安装」，那道检查会变成死锁 —— 残留清不掉、重装也进不去。
- `uninstall` 保留 `/etc/s-ui`（数据库），`purge` 才删。上游 README 里手写的卸载命令删错了对象（删的是 `sing-box.service`，且没删 `/etc/s-ui`），照做只会留一地残留。
- 菜单新增第 21 项 Purge。

### 2.5 若干修复

- `s-ui token` 新子命令：为第一个管理员打印 APIv2 Token（默认复用已有 Token，`-new` 强制新建）。配置多节点时用来取 Token。Token 走 stdout、错误走 stderr，脚本里可 `TOKEN=$(s-ui token)` 直接接。
  - **用完之后要重启一次面板**才会生效：这个子命令是另起一个进程直接写数据库的，而运行中的面板只在启动时加载一次 Token 表（面板界面里「添加 Token」按钮会就地重载，所以走界面的那条路不需要重启）。实测确认过这一点，别把它当成 Token 没配对。
- `util/shadowsocks.go`：补上 `2022-blake3-aes-256-gcm`、`2022-blake3-chacha20-poly1305` 的两个 32 字节密钥方法映射 —— 缺失时生成的链接会用 16 字节密钥。

---

### 2.6 中转管理（入站流量经落地节点转发）

新增独立页面 `/relay`（侧边栏「中转管理」，紧挨入站管理），把任意入站的出口流量整个改道到一台落地节点。
这是参考魔改版最核心的功能，本次按其行为完整移植并加了成倍的注释。

- **数据模型**：不新增表。「一个中转」= 一个落地出站 + 一条 `{inbound:[...], action:'route', outbound:tag}` 路由规则，
  页面从 `config.route.rules` + `outbounds` 里实时推导展示，与出站/路由页永远一致。
- **添加向导**：粘贴落地节点分享链接（`vless:// vmess:// trojan:// ss:// hysteria2:// tuic:// …`），
  SOCKS5 另支持 `IP:端口:用户:密码` 裸写法（前端直接解析）；其余协议走 `api/linkConvert` 转换。
  自动分配不冲突的出站 tag，保存出站与路由规则后立即 `api/checkOutbound` 探测落地连通性。
- **批量自动建站**（向导顶部开关的「自动建站」模式）：一次粘贴**多行**落地链接，每行一条，
  逐条生成一整套 —— 入站（vless + reality，端口在 10000-60000 里自动挑一个没被占用的）、
  用户（自动生成 uuid 并绑到该入站上）、落地出站（从链接解析出来的 socks 节点）、
  以及一条把它们串起来的 `{inbound:[新入站], auth_user:[新用户], action:'route', outbound:新出站}`。
  N 行链接就是 N 个入站、N×每节点用户数 个用户、N 个出站和同样数量的规则，
  不必再回「入站管理」「用户管理」页逐个补。
  链接自带 `#备注` 时用它命名（`备注-in` / `备注` / `备注-out`），否则用「名称前缀 + 序号」。
  Reality 配置可以复用已有的一份，也可以让向导现场生成一对密钥（伪装域名默认 `www.apple.com`）。
  两个刻意的顺序：**全部链接先解析完再动手建**（任何一行解析失败就一条都不建，
  不留半成品），**规则攒到最后一次性写**（`config` 是唯一会重启核心的 object，
  所以 N 个节点也只重启一次）。部分失败会列出失败的名字，成功的照常生效。
- **入口默认全不选**：路由规则会把选中入站的出口整个改道，默认全选会把现有所有节点一次性推到落地 IP 后面
  （「我原来的节点全变成中转的 IP 了」就是这么做出来的），所以必须手动挑。
- **删除** = 先删路由规则、再删落地出站（顺序不能反，否则规则会短暂指向不存在的出站）；支持全部删除。
- 每张中转卡片可单独测速、可出示**入口入站上客户端的二维码**（中转对用户透明，用户连的还是入口节点）。
- **建中转 = 在路由列表里生成「入站 + 用户 + 出站」三者关联的规则**。
  向导里选完入口入站后会列出这些入站上的现有用户（默认全选），**每个选中的用户生成一条**
  `{inbound:[入口入站], auth_user:[用户名], action:'route', outbound:落地}` 规则。
  `auth_user` 是 sing-box 原生的「按用户匹配」，所以在「路由列表」页看得见、也改得动 ——
  不再是一条只有 `inbound` 和 `outbound`、看不出用户维度的黑盒规则。
  规则里的 `inbound` 写**全部**入口入站：用户只能在自己绑定的入站上认证，多写的永远匹配不上，
  但以后把用户挂到另一个入口入站时规则不用跟着改。
  一个用户都不选则退回旧形态 `{inbound, action:'route', outbound}`（整条入站转发），保证中转能用。
- **中转卡片自带用户管理**（`layouts/modals/RelayUsers.vue`）：一张卡聚合一个落地的全部规则
  （按 `outbound` 分组，不再是一条规则一张卡）。卡片显示名单内用户数；入口入站上挂着、
  却不在名单里的用户用**黄色数字**单独标出 —— 按用户分流后这些人的流量不会走这个落地，
  这是「入站页直接加用户」最容易踩的坑，必须让人看见。
  用户弹窗里每个客户端一行「走此中转」开关，开关直接增/删该用户的 `auth_user` 规则
  （一次 config 保存，触发核心重启）；在这里新增的用户会**自动纳入**名单。
- **「整条入站」与「按用户」两种形态都认、可一键互转**：
  带名单的规则只放名单内的用户过去；不带 `auth_user` 的规则（旧版形态）整个入站都走。
  卡片上存在后者时会显示「整条入站」标记和 `mdi-account-convert` 按钮，
  点一下就把它展开成「现有用户每人一条」，插回原位置。
  旧版建的中转不会被自动改动 —— 页面照常识别和显示，转不转由操作员决定。
- 新增用户时入口入站会**预先勾好**（`Client.vue` 的 `presetInbounds`），省掉「建完再回去改入站」。
  入口入站上还没有用户时点二维码，以前是静默无反应，现在会说明原因并直接把用户管理打开。
- **已知取舍**（按用户分流是显式选择的语义）：名单是白名单，名单外走默认出站（直连）。
  所以在「入站管理」页直接给入口入站加用户，它不会自动走中转 —— 卡片上的黄色数字会提醒。
  另外，在「用户管理」页改名会让旧规则里的用户名失效（变成一条永远匹配不上的规则），
  在中转卡片上重新打开开关即可补一条新的；改名前先把开关关掉最干净。
- 附带「导出链接」弹窗：所有客户端的订阅 URL / 全部分享链接（明文或 Base64 整包），直接粘进 v2rayN 批量导入。

### 2.7 用户管理页勾选批量导出 / 批量删除

批量自动建站（2.6）一次能建出 N 个节点，建完之后最常做的事就是把这批链接
整个拿走分发。以前只能逐个点二维码，或者去中转页的「导出链接」里拿**全部**
客户端的**全部**协议再自己挑。

现在「用户管理」页（`/clients`）工具栏上就一个「导出 vless 链接」按钮，
**在用户管理里挑人，不需要绕到中转管理**：

- 表格里**勾了用户** → 按钮变成「导出选中 N 个用户的 vless 链接」，
  旁边多出「删除选中的 N 个用户」和一个「取消选择」
- **一行没勾** → 仍是「导出全部 vless 链接」，整批一次拿走（此时不显示删除按钮，
  避免出现一个「一键清空全部用户」的入口）
- **选中导出修复（mo12）**：中转页的 `ExportLinks.vue` 曾忽略 `clientIds`，mo12 已修复。
- **用户管理导出修复（mo13）**：用户管理实际使用的是 `ClientLinks.vue`，不是 mo12 修改的
  `ExportLinks.vue`。旧组件还只导出 `vless://`，Hysteria2 / Trojan / AnyTLS 节点会被全部
  过滤成空。mo13 改为导出所有本机入站生成的支持协议节点链接（仍排除 socks、订阅和外部
  链接），保留勾选顺序，并补请求失败提示与 `finally` 复位；新增 4 条针对真实组件的回归测试。

**批量删除**走二次确认：弹窗里列全被选中的用户名再让你按一次「是」，
删完只弹一条汇总通知（成功几个、失败几个，失败的话列出名字）。
后端 `api/save` 的 `clients/del` 一次只收一个 id，所以是逐条发的；
这里直接调 `HttpUtils.post` 而不走 `Data().save`，就是为了不刷 N 条成功通知。
删除是**软失败**——某一个失败（比如还挂在某个入站上）不会中断后面几个。

弹窗里**按用户分块**：一块一个用户，块头是用户名 + 条数 + 「复制该用户」，
块内一行一条链接、每行右侧可单独复制；底部「复制全部」把所有块拼成一整段
（一行一条，可直接粘进客户端的「从剪贴板导入批量URL」）。
分块是因为一堆纯链接看不出哪条是谁的，挑人给链接时只能靠猜。

两条筛选都不靠猜：

1. **`type === 'local'`**：后端 `updateLinksWithFixedInbounds` 给「本机入站生成的链接」
   打的标记（同一处写入的 `remark` 是入站 tag）。用户自己添加的外部链接、订阅都不是
   local —— 导出它们等于把别人的凭据发出去。
2. **`uri` 以 `vless://` 开头**：自动建站生成的入口入站本来就是 vless + reality，
   而 reality 体现在 URI 的 `security=reality` 参数上、不在协议名里，所以按前缀筛
   vless，而不是去找并不存在的 `reality://`。落地的 socks 链接本来就不是 vless，
   顺带被排除。

弹窗只给明文，不做 Base64 整包、也不摆二维码：这一步的用途就是「复制走」，
多一种格式就多一次点错的机会。

### 2.8 入站管理改为列表 + 入站用户批量删除

「入站管理」页（`Inbounds.vue`）原来是卡片网格，现在改成和「用户管理」页一致的
`v-data-table`：一行一个入站，列依次是 tag / 类型 / 地址 / 端口 / TLS / 客户端数 /
在线 / 操作。卡片上的四个操作（编辑、删除、克隆、流量统计）原样挪进操作列，
图标与 tooltip 不变。

信息密度是换掉卡片的主要原因：卡片一张占 1/6 屏宽，入站一多要翻好几屏才能比对，
而且每张卡内部都要把「地址 / 端口 / TLS / 客户端」这些标签重复写一遍。

**批量删除入站**：表格左侧勾选 → 工具栏出现「删除选中的 N 个入站」→ 二次确认
（列出全部待删 tag）→ 逐条发 `api/save object=inbounds action=del`。
后端一次只收一个 tag，所以只能循环；这里直接调 `HttpUtils.post` 而不是
`Data().save`，避免删 N 个刷 N 条成功通知，改成最后统一弹一条汇总。

**入站用户管理**：操作列新增 `mdi-account-multiple` 按钮，点开是该入站下挂的
客户端表格（`layouts/modals/InboundUsers.vue`），格式同样与「用户管理」页一致，
支持逐行编辑 / 二维码 / 删除，也可以勾选多行批量删除。

两处删除的语义要分清：

- **删入站** —— 只删这个入站条目。
- **删入站里的用户** —— 彻底删除客户端记录（`object=clients action=del`），
  它在**所有**入站上的绑定一起消失。只想换入口、保留账号的话，去「用户管理」
  页改它的入站绑定，不要在这里删。

列表来源只看绑定关系（`client.inbounds` 含本入站 id），与路由规则无关。
后端保存 clients 时会把凭据写回绑定的入站（`UpdateInboundsUsers`），所以这张表
既是「谁能从这个入站连进来」，也是 sing-box 配置里 `users` 的真相。

### 2.9 主页信息卡默认全部开启

主页（`Home.vue` → `components/Main.vue`）原来一进来只有 logo：信息卡要自己点
工具栏的「信息卡」按钮，在里面一个个开。现在改成**默认 11 张全开**（4 个仪表 +
5 个图表 + 2 个信息块），不需要任何操作。

选择仍然记在 `localStorage` 的 `reloadItems` 里，关掉的卡片下次进来还是关着的。
这里把两种「空」分开了：

- **键不存在** = 从没设置过 → 全部开启
- **键是空字符串** = 用户主动全关了 → 尊重，一张都不开

所以清空选择写的是 `setItem("reloadItems", "")` 而不是 `removeItem` —— 后者会
让下次刷新把刚关掉的卡片全部复活。弹窗标题栏另加了「全部 / 清空」两个按钮，
一键切换，不用逐张点。

顺带修掉两个上游留下的取值问题：

1. **请求段名映射错了**。原来用 `tile.split('-')[1]` 推断 `api/status` 的 `r` 参数，
   `hp-net`（网络数据包）切出来的是 `p`，后端根本不认，这张卡开了也一直是空的。
   改成显式的 `sectionOf()` 映射（`h-net` 和 `hp-net` 都映射到 `net`）。
2. **轮询结果整体覆盖会丢数据**。`tilesData.value = data.obj` 是整体替换，而响应里
   只有本次请求的那些段；`sys` 只请求一次，于是下一轮就把 `sys` 抹掉，再下一轮
   发现没有又去请求，来回抖。改成合并 `{ ...tilesData.value, ...data.obj }`。

### 2.10 中转批量导入 socks5 住宅 IP，一键搭 Hysteria2 / AnyTLS 入口

向导的「自动建站」原来只出一种入口：`vless + reality`。做住宅 IP 中转时这个组合不好用 ——
住宅代理方给的是**一堆 socks5 账号**，而 reality 只能伪装成某个 TLS 站点，
配一堆节点要手工挑端口、写 SNI、生成密钥。这一版加了协议切换：

**入口协议三选一**：`VLESS + Reality`（原有）/ `Hysteria2 + 住宅 IP` /
`AnyTLS + 住宅 IP`（mo4 新增）。
选 hy2 或 anytls 后，粘贴框从「落地链接」变成「住宅 socks5 列表」，每行一条，
**一个节点 = 一个入口入站**。两种 socks 模式共用同一套交互（粘贴/预览/地址/SNI/证书），
差异只在协议本身：

- **Hysteria2**：QUIC/UDP，抗丢包、弱网下表现好；可选 **salamander 混淆**
  （端口跳跃之外的又一层伪装）。
- **AnyTLS**：普通 TCP/TLS，链路形态和 vless+tls 相近，胜在协议层自带
  **padding 流量整形**（入站工厂默认带 `padding_scheme`），对「TLS-in-TLS 检测」
  的针对性更强；不用放行 UDP，落地环境只通 TCP 也能用。

- **socks5 收四种写法**（末尾都可带 `#备注`，备注会当成节点名）：
  `socks5://user:pass@host:port` · `user:pass@host:port` · `host:port:user:pass` · `host:port`。
  端口校验、IPv6 方括号、用户名密码 URL 解码都做了；密码里带冒号也不会被切断
  （`host:port:user:pass` 这类裸写法里，第三个冒号之后的整段都算密码）。
- **逐行解析预览**：粘贴后立刻在下方列出每一行解析出来的 `host:port / 账号`，
  写错的行**当场标红**，不等到建到第 8 条才发现第 9 行拼错。点创建时仍然先全量解析一遍，
  任何一行不合格就一条都不建。
- **每行生成一整套**：`1 个入口入站 + N 个用户 + 1 个 socks 出站 + N 条 auth_user 路由规则`
  （N 是「每节点用户数」）。端口从 10000-60000 里挑没被占用的，tag 是 `备注-in` / `备注-out`。
- **socks 模式共有的三个字段**：
  - **节点地址**（可选）：写进入站的 `addrs`，客户端链接里就用它；留空则由后端回退到
    请求的 `Host`（面板域名），所以从内网 IP 打开面板时最好填上公网域名。
  - **SNI / 证书域名**：同时进证书的 CN/SAN 和服务端 `server_name`，决定链接里的 `sni`。
  - **salamander 混淆**（仅 hy2，可选）：勾上后**每个入站一把随机密码**，链接里自动带
    `obfs=salamander&obfs-password=…`，一个节点泄露不影响其它节点。anytls 没有这个概念，
    开关只在 hy2 下显示。
- **TLS 自动就绪**：两种 socks 模式都必须跑 TLS，没有「裸协议」这个选项。选了「复用已有证书」
  就用那份，否则现场调 `api/keypairs?k=tls&o=<SNI>` 签一张自签证书。
  **alpn 只给 hy2 显式写 `h3`**（服务端与客户端两侧都写死，QUIC 只跑 h3，不依赖 sing-box
  的默认值）；**anytls 的 alpn 留空**——它跑普通 TCP/TLS，写死反而容易跟客户端对不上。
  自签那份的客户端配置带 `insecure: true`，后端 `util/genLink.go` 会据此在链接里写
  `insecure=1`，否则客户端拿自签证书去校链必然失败。
- **用户凭据**：hy2 写 `config.hysteria2 = { name, password }`（hy2 认 `password` 不认 uuid）；
  anytls 写 `config.anytls = { name, password }`（sing-anytls 同样按密码认证）。
  后端 `fetchUsers` 的 json_extract 白名单本来就含这两个字段，直接生效；
  `name` 同时是 sing-box 侧的会话/统计标识，缺了它流量统计会是空白。
  链接格式：hy2 是 `hysteria2://密码@host:port?…`，anytls 是
  `anytls://密码@host:port?security=tls&insecure=1&sni=…`。
- **用户改走 `clients/addbulk`**：同一个节点的 N 个用户一次保存，省掉 N 次保存往返与重复的
  链接重建。入站与用户的增删都是**热加载**（核心运行时直接 `AddInbound` / 加用户），
  不重启核心；整批里只有最后写一次 `config` 会重启。
- **建完直接摊链接**：向导向上抛 `created` 事件，中转页关掉向导并打开新的**节点链接弹窗**
  （`layouts/modals/RelayLinks.vue`）：按用户分组列出 `hysteria2://…` / `anytls://…`，
  每条可单条复制、展开二维码，也能明文或 Base64 整包复制。链接**由后端 `util/genLink.go`
  生成**，不是前端拼的，参数与「导出链接」弹窗、订阅输出完全一致。
  中转页每张卡片也多了个「节点链接」按钮随时再看。
- **只收 socks5**：socks 模式（hy2/anytls）下不再走后端 `linkConvert` 兜底 —— 把一条 vless 链接
  悄悄做成 socks 落地，比直接报错更难查。

部署要点：hy2 跑在 **UDP/QUIC** 上，防火墙与安全组要放行入口端口的 **UDP**（只放 TCP 会连不上，
且症状是「TCP 端口通、客户端一直握手超时」）；anytls 走普通 TCP，放行 TCP 即可。
自签证书的链接带 `insecure=1`；如果节点地址填的是真实域名、证书也用真证书
（选「复用已有证书」），客户端可以不开 insecure。

### 2.11 左侧菜单「一键节点」：Hysteria2 / Trojan / AnyTLS / VLESS+Reality，不建中转直接开

中转那一套适合「入口 + 住宅 IP 落地」，但如果只是手上有一台 VPS、想赶紧开几个
节点给客户端用，走中转向导要先粘 socks5、再建出站和路由，反而绕。这一版在
左侧菜单（「入站管理」下面）放了一个独立页面 **一键节点**，只做一件事：

> 选协议、填几个字段 → 在本机生成 N 个入站 + 每个入站上的用户 → 直接把
> 节点链接摊出来。

- **协议四选一**：`Hysteria2`（QUIC/UDP，自带混淆与暴力提速）/ `Trojan`
  （经典 TLS 代理，走 TCP）/ `AnyTLS`（TCP/TLS + padding 流量整形）/
  `VLESS+Reality`（TCP，借用真实站点 TLS 握手伪装，无需自己的域名证书，
  参数对齐 rainbowgag/Reality- 脚本）。换协议时名称前缀自动跟着换成
  `hy2` / `trojan` / `anytls` / `vless`。
- **TLS 都强制**：hy2 是 QUIC 的固有要求；trojan / anytls 的客户端按 TLS 语义连接，
  裸跑的链接客户端认不了（后端链接生成在无 TLS 时不会带 `security=tls`）；
  vless 走专属的 Reality 密钥对。字段：节点数量（1-50）、每节点用户数（1-50）、
  名称前缀、端口（随机 / 指定起始端口）、节点地址、伪装域名 / SNI、TLS 证书
  （现场自签 / 复用已有；vless 是现场生成 Reality 密钥对 / 复用已有）；
  salamander 混淆只在 hysteria2 下显示。
- **VLESS+Reality 对齐脚本规范**（与 §2.12 中转那套一致）：伪装域名框下有「自动选域名」
  按钮（按本机 IP 归属国测候选站点 TCP 443 延迟挑最低的）；`short_id=['',4字节hex]`、
  客户端指纹 chrome/firefox/safari 随机；链接带 `encryption=none&spx=%2F&headerType=none&
  flow=xtls-rprx-vision`。唯一会写 `config` 的协议——加一条 sniff action 规则让按域名
  分流生效（sing-box 1.13+ 移除了入站的 sniff 字段，只能走 route），攒批一次写、只重启一次核心。
- **建站自动选域名（mo9 修复超时）**：SNI 留空或是 IP 时，点「一键创建」会**自动**走
  `api/realitySni` 从冷门域名表里挑 ping 最小的填入伪装域名与 handshake 服务器，不需要
  手动点按钮；兜底绝不再把面板地址（IP）当伪装域名——Realitiy 伪装域名填 IP 会导致握手
  失败、客户端超时（这是 mo8 用户实测超时的根因）。存量 SNI 是 IP 的旧节点需删掉重建。
- **四协议统一「自动选域名」按钮（mo10）**：伪装域名 / SNI 框下的「自动选域名」按钮
  不再只给 VLESS+Reality 显示，Hysteria2 / Trojan / AnyTLS 同样有——点一下即按本机 IP
  归属国从冷门域名表测 TCP 443 延迟挑最低的填入。对 hy2/trojan/anytls 该域名作自签证书
  CN/SAN + 客户端 SNI；对 vless 仍作 Reality 握手伪装域名（且建站时仍自动触发一次）。
- **服务器 DNS 自检（mo11）**：Reality 握手时服务端要解析伪装域名（`dial dest`），有些
  VPS 镜像 `systemd-resolved` 被禁用但 `/etc/resolv.conf` 仍指向 127.0.0.53——面板一切
  正常、客户端必然超时（38.84.202.97 实测踩过）。本版三层防护：① 新增后端
  `api/dnsCheck?domain=` 接口，服务器侧带超时做域名解析自检；② `api/realitySni` 所有
  候选 TCP 443 探测都失败时**不再假成功**，返回 `allFailed` + `dnsOk`/`dnsError`（区分
  「服务器 DNS 坏」与「出口 443 不通」），前端遇 DNS 坏不再把兜底域名当成功填进表单；
  ③ 一键节点与中转向导**建站前对最终伪装域名做服务器侧解析兜底验证**，解析不了当场在
  表单下弹红色警示条并给出修复指引（`systemctl enable --now systemd-resolved` 或写公共
  DNS 到 resolv.conf），失败只警告不拦建站，修好 DNS 后无需重启面板立即生效。真机验证：
  把 resolv.conf 改成 127.0.0.53 完整复刻故障场景，`dnsCheck` 返回 ok=false 带根因、
  `realitySni` 返回 allFailed=true/dnsOk=false，告警链路正确触发；恢复后一切正常。
- **alpn 差异**：只给 hysteria2 两侧写死 `alpn=h3`（QUIC 只跑 h3）；
  trojan / anytls / vless 留空不写死，免得跟客户端对不上。
- **用户凭据**：hy2 / trojan / anytls 按密码认证，`config.<协议>` 写 `{name, password}`；
  vless 走 `config.vless = {name, uuid, flow}`，uuid 与 flow 用 `createClient` 默认值
  （`flow=xtls-rprx-vision`）。`name` 同时是 sing-box 侧的会话/统计标识。
- **命名**：入站 tag 用 `前缀` 或 `前缀-序号`（`hy2` → `hy2` / `hy2-1`、`hy2-2`…），
  用户名在每节点多用户时再加 `-序号`；与现有 tag / 用户名冲突会自动补 `-1`、`-2`。
- **端口**：默认从 10000-60000 挑没被占用的；关掉「随机分配」后从指定端口往后顺延，
  跳过已占用的。凑不够数量会直接报错，不会建一半。
- **TLS**：一批节点**共用一份**证书（域名相同，签 N 份只会在 TLS 列表里堆垃圾）。
  自签那份客户端带 `insecure`，链接里自动出现 `insecure=1`；有真证书就选
  「复用已有配置」，链接里就不会有 insecure。
- **不碰出站**：这里建的节点就是本机直出，适合独立开号；要落地转发请走「中转管理」。
  路由规则只有 VLESS+Reality 会写一条 sniff（仅用于让按域名分流生效，不改流量走向）。
- **建完直接看链接**：复用中转的「节点链接」弹窗，按用户分组，可单条复制 / 二维码 /
  明文或 Base64 整包复制；页面右侧还列着**当前协议已有的全部节点**（tag / 端口 /
  用户数 / TLS 是否启用），随时点「链接」重看。
- **重启核心**：入站与用户的增删都是热加载（核心运行时 `AddInbound` / 加用户），
  hy2 / trojan / anytls 建 N 个节点也不重启；VLESS+Reality 因要写 sniff 路由规则，
  会在最后一次性写 `config` 触发**一次**核心重启。

### 2.12 中转 VLESS+Reality 对齐 rainbowgag/Reality- 脚本规范

中转「自动建站」里的 `VLESS + Reality` 入口，参数规范对齐
[rainbowgag/Reality-](https://github.com/rainbowgag/Reality-/tree/master)
的 Xray 一键脚本（协议互通，配置字段按 sing-box 落地）：

- **SNI 自动选域名**：Reality 伪装域名框下方新增「自动选域名」按钮。点一下，后端
  `api/realitySni` 查本机 IP 归属国，从脚本那张候选小众域名表（美/英/德/日/韩/法/
  新/马/台/港 + 通用兜底）里并发测各自 **TCP 443 connect 延迟**（与脚本 `curl
  -w '%{time_connect}'` 同口径），挑最低的填进伪装域名，并显示「国家 + 延迟」。
  浏览器测不了任意域名的 TCP 延迟（跨域），所以放在后端；查不到归属国就退回
  `lightnode.com / inet.ws`，绝不因为查不到国家就建不了站。
- **shortId 对齐**：`short_id` 从原来一次生成 24 个改为 `['', <4字节hex>]`
  （对应脚本 `shortIds=["", $(openssl rand -hex 4)]`）；链接生成固定挑**非空**
  那个 sid，不再随机到空串——脚本链接里 sid 就是非空值。
- **指纹随机化**：客户端 `utls.fingerprint` 从写死 `chrome` 改为 `chrome /
  firefox / safari` 三选一随机，与脚本一致。
- **流量嗅探**：对应脚本 `sniffing.destOverride: http/tls/quic`，让按域名分流的
  路由规则对 Reality 入口同样生效。注意 sing-box **1.13+ 已移除入站的 `sniff`
  字段**（真机验证：塞进入站会被核心拒绝、配置重载失败），唯一合法方式是加一条
  **route 规则** `{inbound: [该入口 tag], action: 'sniff', sniffer: [http, tls, quic]}`，
  且必须排在同批 route 规则之前（先嗅探出域名再按域名分流）。向导自动把这条规则
  随入站一起写入，只作用于本次新建的 Reality 入口，不动已有规则。
- **链接格式对齐**：VLESS+Reality 分享链接补上脚本约定的
  `encryption=none&spx=%2F&headerType=none`，并修了一个既有问题——裸 TCP
  （sing-box 叫 `raw`）的入站链接此前丢了 `flow=xtls-rprx-vision`，现在 `raw`
  与 `tcp` 都认，Vision 流控正常写进链接。
- **sing-box 不兼容项跳过**：脚本的 `serverNames=[SNI,www.SNI]` 是 Xray 专有字段，
  sing-box 靠 `handshake.server` 单域名转发，没有对应项，未强行塞入配置。

> 提示：脚本里开 BBR 是系统级操作（`sysctl` 改内核参数），面板不代做；如需 BBR
> 请自行在 VPS 上执行 `reality.sh` 的 `enable_bbr` 等价步骤。


### 2.13 换基线到上游 v1.6.10（1.6.10-mo1）

原本本项目基于上游 1.6.5。1.6.10-mo1 把基线整体换到上游 **v1.6.10**，
以完整上游源码为底，重放全部 mo 魔改（一键节点 / 中转 / 服务器列表 / DNS 自检 /
批量导出等），同时一次性吸收上游 v1.6.6 → v1.6.10 的改进：

- **内核升级**：sing-box 1.14.3 → **1.14.7**，Go → **1.27.4**；期间上游合入大量
  QUIC 会话泄漏、流量统计批量写、订阅兼容性（Happ / Clash UA 自适应、XHTTP、ECH、
  Gecko 混淆、AnyTLS Padding）与安全加固（面板安全头、安装脚本校验和 fail-closed、DTLS/压缩库安全更新）。
- **入站启用/禁用开关**（上游 v1.6.8）：入站表格新增"启用"列，禁用态半透明。
  已与 mo 的入站表格（批量删除 / 用户管理入口）融合。
- **备份恢复增强 / 设置页只存改动字段 / IP 作 SNI / 带方括号 IPv6**（v1.6.10）。

取舍：
- **保留 mo 自更新**（`api/updatePanel` + `api/updateInfo`，指向本仓库），删除上游 v1.6.7 起自带的
  `api/update` + `UpdateService`（指向官方 alireza0 仓库），避免用户误点升级把魔改覆盖成官方版。
  两者原有的 `isNewerVersion` 重复定义冲突随之消失。
- 上游新增的 `api/hysteria-realm`、面板内"检查更新"入口（前端 `Update.vue`）随更新系统一并移除。

合并方式：完整上游 v1.6.10 为新基线 + 重放 mo13 补丁。补丁在干净上游上重出，
`patch --dry-run` 零冲突；前端 162 单测、后端 build/vet、vue-tsc 全部通过。

### 2.14 1.6.10-mo2 修复

- **一键升级 checksum_unusable**：上游 1.6.10 `build-release.sh` 的 `sha256sum ./*.tar.gz`
  生成的条目带 `./` 前缀（`*./s-ui-linux-amd64.tar.gz`），与 install.sh 的 fail-closed 校验
  （只认 `name` / `*name`）不匹配导致升级中止。已改为 `sha256sum *.tar.gz`，并修正 mo1 Release
  的 SHA256SUMS 附件。
- **中转管理只保留自动建站**：移除 `attach`（接入已有入站）模式，创建中转一律新建专属的
  `<base>-in` 入站、`<base>`/`<base>-N` 用户、`<base>-out` 出站；不允许借用现有入站/用户。
  删除单个/全部中转时按 `relayCleanup.ts` 判定专属资源并级联清理（规则→用户→入站→出站），
  历史遗留的 attach 中转不误删入站/用户。修复 1.14.7 下悬空 route 引用导致核心起不来的问题。
- **VLESS+Reality 自动选域名严格对齐 rainbowgag/Reality-**：候选域名表逐字核对（11 组 47 个，
  与 reality.sh `get_sni_candidates` 完全一致）；修正 OTHER 兜底域名为 `sony.com`、`inet.ws`；
  IP 归属国检测补齐 4 个接口（ipinfo → ipapi.co → ipwho.is → ip-api.com）。
- 质量：前端 vue-tsc 零错误、174 单测全过（新增 relayCleanup 12 条）；后端 util 单测通过；
  补丁在干净上游零冲突。

### 2.15 1.6.10-mo3 修复

- **启动核心时自动跳过悬空 route 引用**：生成配置的最后一步（`service/route_sanitize.go`，
  `GetConfig` 内调用）检查 `route.rules` 与 `route.final` 指向的 outbound/endpoint（端点）标签是否真的存在，
  不存在的引用（例如出站被删后残留的 `{"action":"route","outbound":"relay-xxxx"}`）在交给 sing-box
  前被剔除并打一条 `WARNING route: skipped rules referencing missing outbound: route.rules[N] -> tag`，
  核心不再因为一条死规则长期停在 cooldown。只影响送给核心的配置，库里那条规则原样保留：
  在面板路由页仍能看到、可手工删除，日后同名出站再建也会重新生效。
  - 判定范围与删除守卫 `checkRouteReferences` 一致：仅 `action` 为 `""`/`route`/`bypass` 的顶层规则，
    逻辑规则的子规则不参与；端点标签（wireguard/openvpn 等）与出站标签同等有效。
  - `route.final` 指向不存在的标签同样会卡死启动，一并剔除（交给 sing-box 用默认 final）。
  - 无悬空引用时 route 字节级原样透传；读不懂的 route 不动，交给 sing-box 自己判断。
- **cooldown 日志文案**：`start core cooldown 15ns seconds` 改为 `start core cooldown 15 seconds`
  （`time.Duration` 除以 `time.Second` 直接打印会显示成纳秒数）。
- 质量：新增 `service/route_sanitize_test.go` 11 条单测（悬空规则/全部悬空/final/非路由 action/
  端点标签/逻辑规则子规则/健康配置原样透传/不可读 route 等），补丁在干净上游零冲突。

### 2.16 1.6.10-mo4 修复

- **VLESS+Reality 伪装域名严格按「服务器公网 IP 的归属国」挑选**：此前 `api/realitySni` 用的是
  调用方传进来的 IP（前端传节点地址栏内容）或 `getRemoteIp(c)`（访问面板的浏览器 / 反向代理 IP），
  留空时归属国落到 `OTHER`，实际只在通用兜底表（`sony.com` / `inet.ws`）里挑，可能选出与服务器
  所在地无关的域名。现在：
  - 后端自己发现服务器的出口 IP（`api.ipify.org` → `ipinfo.io/ip` → `ifconfig.me/ip` →
    `ipapi.co/ip/`，只认公网 IPv4，过滤内网/回环/链路本地/CGNAT 100.64/10，缓存 10 分钟），
    再按原顺序（ipinfo → ipapi.co → ipwho.is → ip-api.com）查归属国；
  - **只在该国候选表里**测 TCP 443 延迟取最低，`detail` 也只列该国候选；国家不在表里（如 CH）才走
    `OTHER` 兜底表，绝不把别国域名混进来；
  - 前端两处自动选域名（`Quick.vue`、`RelayWizard.vue`）不再传 `ip`；快速建站失败时的兜底域名从写死的
    `computerhistory.org`（美国）改为后端返回的该国第一候选；`ip` 参数保留为显式覆盖（传公网 IP 或
    可解析域名才生效，空/内网地址回落到服务器出口 IP）；结果新增 `ip` 字段便于核对判定依据；
  - 真机（82.139.242.24，DE）实测：不传 ip → `country=DE`、`ip=82.139.242.24`，只在 5 个德国候选里
    探测并选中 `www.technik-museum.de`（7ms）；传 `127.0.0.1` 同样回落到服务器 IP。
- 质量：`util/realitySni_test.go` 重写为 8 组离线单测（出口 IP 发现与缓存、垃圾/内网响应过滤、
  targetIP 规则、四个接口的国家码字段解析、只探测本国候选且「他国更快也不选」、显式 IP 覆盖、
  未知国走 OTHER、全部失败兜底本国第一项），全部通过；前端 174 单测与 vue-tsc 通过。

### 2.17 1.6.10-mo5 修复

- **中转向导默认 SNI 不再是写死的 `www.apple.com`**：`RelayWizard.vue` 表单默认值/重置值之前是
  `www.apple.com`，用户在向导里不点「自动选域名」直接建站，生成的 VLESS+Reality 中转链接就带
  `sni=www.apple.com`（完全不看服务器归属国，也违反候选表）。现在：
  - 表单默认 `dest` 为空，打开向导（且协议为 vless）时立即调用 `api/realitySni`，按服务器公网 IP
    归属国在该国候选表里测 TCP 443 延迟，挑最低者填入；并发调用复用同一个在途 Promise；
  - 建站前 `ensureRealityTls` 发现 `dest` 为空或 IP 时再自动挑一次（兜底），仍拿不到该国候选就
    报错中止，**不再有写死的公共域名兜底**；
  - `Quick.vue` 同款兜底 `www.apple.com` 一并移除：全部候选探测失败时后端已返回服务器所在国候选表
    第一项，自动建站直接用它，接口真的异常则报错中止；
  - 候选表仍与 rainbowgag/Reality- 截图逐字一致（US/GB/DE/JP/KR/FR/SG/MY/TW/HK + OTHER).
- 质量：前端 vue-tsc 零错误、174 单测全过、npm run build 成功（bundle `46e7af5d193bbf8f.js`），
  前端产物内 `www.apple.com` 出现次数为 0；补丁在干净上游 v1.6.10 上零冲突。

## 3. 相对原魔改版实现上的改进



移植时没有逐行照抄，下面这些是刻意改掉的：

1. **版本比较支持任意后缀**，不再只认识 `-qs`；且 `mo9`/`mo10` 不再判反。
2. **更新源可配置**，不写死某个账号的仓库。
3. **中转地址做校验**：只允许 `http`/`https`，缺 scheme 自动补，非法输入给出可读错误而不是一个 `http.NewRequest` 的晦涩报错。
4. **远端条目没填 Token 时直接报错**，而不是带着空 Token 发一个必然 401 的请求。
5. **切换节点时重置 `lastLoad`**：那个时间戳只对被请求的那台机器有意义，拿本机的时间戳去问远端「有什么变化」会拿到空增量、界面一片空白。
6. **当前节点持久化到 localStorage**，并在侧边栏显示；原实现刷新页面就静默回到本机。
7. **删除正在管理的节点时自动解除选中**，否则后续请求会一直被转发到一个已经不存在的条目上。
8. **`servers` 不走 `api/load` 轮询**：`api/load` 会被转发到远端，而「列表里有哪些面板」是本机的属性，跟着轮询会被远端的表覆盖。

---

## 4. 构建

需要 **Go 1.26.7+** 与 **Node 22+**，并且**必须在一台 Linux 机器上编译** —— 原因见 4.2。

```bash
# 1) 前端
cd frontend && npm install && npm run build && cd ..
rm -rf web/html/* && mkdir -p web/html && cp -r frontend/dist/* web/html/

# 2) 后端（一条命令编出整张矩阵里装得上编译器的目标）
PANEL_REPO=owner/repo ./build-release.sh

# 只编一个目标
PANEL_REPO=owner/repo ./build-release.sh linux/amd64

# 全静态：自带 libc，任意发行版都能跑（amd64 用 musl-gcc）
CC_NATIVE=musl-gcc SUI_STATIC=1 ./build-release.sh linux/amd64
```

产物在 `dist/`：`s-ui-linux-<arch>.tar.gz` + `SHA256SUMS` + `install.sh`。

### 4.1 CGO 是硬要求

`gorm.io/driver/sqlite` 底层是 `mattn/go-sqlite3`，**是 cgo 绑定**。
用 `CGO_ENABLED=0` 编出来的是一个 stub：体积正常、编译零报错、`-v` 也能打印版本，
但**第一次启动就死**：

```
InitDB: Binary was compiled with 'CGO_ENABLED=0', go-sqlite3 requires cgo to work. This is a stub
```

所以 `build-release.sh` 强制 `CGO_ENABLED=1`，并且**目标平台没有 C 编译器时明确跳过并提示**，
而不是产出一个看着像正常包、丢到服务器上才发现起不来的二进制。

交叉编译需要的包（Debian 12 / Ubuntu）：

```bash
apt-get install -y gcc musl-tools \
    gcc-aarch64-linux-gnu gcc-arm-linux-gnueabihf \
    libc6-dev-arm64-cross libc6-dev-armhf-cross
```

最后两个是**关键**。在 Debian 里它们是交叉 gcc 的 `Recommends`，用 `--no-install-recommends`
装不会带上；缺了之后交叉 gcc 会**静默回退到宿主的 `/usr/include`**，报一串
`bits/wordsize.h: No such file or directory` —— 看起来像编译器坏了，实际上只是少了两行包。

### 4.2 为什么一般要在 Linux 上编

`with_purego`（运行时 dlopen cronet 而不是链接期）确实省掉了上游 CI 里那套 Chromium/cronet 工具链，
但**它省的是 cronet，不是 cgo**。SQLite 这一条路仍然要真实的目标平台 C 编译器和目标 libc 头文件，
所以 Windows / macOS 上想出可用的 Linux 包，得先解决交叉 C 编译器这一关。

本机（Windows）的做法是用 **`zig cc -target x86_64-linux-musl`** 充当交叉 C 编译器，
mo3 起的交付都是这么编出来的（见 4.3）。这条路一开始并没走通：zig 的进程被本机的
安全软件在进程级拦掉过，把它加进白名单之后才可用。**所以「不可行」的从来不是
zig 方案本身，而是那台机器上的安全策略** —— 换到别的 Windows 机器上大概率还要
再处理一次。也正因如此，交付只出 `linux/amd64` 一份，脚本本身仍以 Linux 为主场。

上游官方 CI 走的是 Bootlin musl sysroot，产出的是各类 arch 的**全静态 musl** 二进制；
`build-release.sh` 在 amd64 上用 `musl-gcc` 得到同等效果，ARM 目标则用 Debian 交叉 gcc + `-static`
（静态 glibc：能跑，但 DNS/NSS 走的是编进 libc 的那一套，不如 musl 干净）。
想完全对齐上游，push 一个 tag，`.github/workflows/release.yml` 会用 Bootlin 工具链照旧产出。

### 4.3 本次构建与验证记录

本次（`1.6.5-mo13`）在 Windows 本机交叉编译，纯前端修复，后端重出：

| 项目 | 结果 |
|---|---|
| 工具链 | **Go 1.27.2**（上游 1.6.5 的 `go.mod` 要求，1.6.3 只要求 1.26.7，低版本直接拒绝编译）+ zig 0.14.1（`zig cc -target x86_64-linux-musl`），`CGO_ENABLED=1` |
| 链接 | `-linkmode external -extldflags '-static -s'`，产出全静态 ELF |
| 前端 | TypeScript 6.0.3 / vuetify 4.2.6 / vite 8.3.4；`vue-tsc --noEmit` 类型检查**零错误**，`npm run build` 通过，产物 `ce74c59bedb0b10d.js`（2 175 696 B）+ `d8278a37ffc43d8e.css`（772 141 B）已嵌入 `web/html` |
| 单测 | 前端 `vitest` **144 passed**（8 个文件，新增 4 条用户管理导出回归测试）；后端 `go build` / `go vet` / `go test ./util/` 全过 |
| amd64 | `s-ui-linux-amd64.tar.gz` **35 298 691 B**（内含 `sui` **100 006 728 B**），sha256 `ef1d0b90ee8856b89705cb3c8c0bc143552905104169c1ccdf967cbe26998640`；ELF 64 位 x86-64 全静态已 strip（无 `.symtab` / `.debug_*`，无动态解释器路径，`libc.so` 无引用），包内二进制确认含 `1.6.5-mo13` |
| 回归验证 | 新增 `ClientLinks.test.ts` 4 条用例：只请求选中 ID 且保持顺序；Hysteria2/Trojan 可导出但 socks/订阅/外部链接被排除；失败时提示并复位 loading；未勾选不发请求 |

相对 `1.6.5-mo12`，本次修正真实用户管理组件 `ClientLinks.vue`：mo12 修改的是中转页
使用的 `ExportLinks.vue`，对用户管理无效。旧 `ClientLinks.vue` 还只导出 VLESS，其他协议
必然显示为空。本版支持 VLESS/VMess/Trojan/Hysteria2/AnyTLS/SS/TUIC，仍仅导出本机
入站链接。新增 1 个测试文件（4 条用例），前端单测 140 → 144。

比 1.6.3 基线（102 457 288 B）略大，主要是构建环境差异（上游 1.6.5 的变化 + 本版改动）。

早前的 `mo1` / `mo2` 在 Debian 12 / 1 核 / 973 MB 内存 VPS 上用 musl-gcc 构建并做过更完整的功能验证，
其中后续版本仍然复用的结论：

| 项目 | 结果 |
|---|---|
| 服务 | `s-ui.service` = enabled + active，监听 `*:2095`（面板）与 `*:2096`（订阅） |
| 中转 | 双实例实测：A 自身 `webPort=2095`，带 `X-Remote-Server` 请求返回 **B 的 `webPort=12096`**；`servers` 列表仍由 A 本地提供（守卫生效） |
| 重装 | 再跑一次 `install.sh` 走「保留现有设置」分支，账号/路径不变、服务正常重启 |
| 中转页 | `/relay` 登录后 200；向导全链路实测：建落地出站 → config 追加路由规则落库 → `checkOutbound` 探测 → 按页面同路径删除且无残留 |

**每次交付只出 `linux/amd64` 一份包**（外加 `install.sh` 与 `SHA256SUMS`）。ARM 目标用同一条
`./build-release.sh` 命令即可产出（见 4.1 的交叉编译依赖清单），只是没有纳入交付。

构建过程本身也踩了两个只有小机器才会遇到的坑，记录在此以免复现：
- **磁盘**：Go 构建缓存会长到 1.4 GB 量级，加上模块缓存后 4.9 GB 的盘会被写满，表现为
  `mkdir ... no space left on device`。把交换分区从磁盘换到 **zram**（压缩内存交换，不占盘）
  是最划算的一步。
- **内存**：上面那台机器只有 973 MB 内存且是 1 核，靠 `GOMAXPROCS=1` + `GOGC=50` 让编译器
  更早回收即可完成链接；全程 swap 用量不到 20 MB，瓶颈始终是磁盘而不是内存。

---

## 5. 安装 / 升级 / 卸载

```bash
# 全自动安装（推荐）
SUI_AUTO=1 bash <(curl -Ls https://raw.githubusercontent.com/<你的仓库>/main/install.sh)

# 交互式安装
bash <(curl -Ls https://raw.githubusercontent.com/<你的仓库>/main/install.sh)

# 卸载：删程序与服务，保留数据库
s-ui uninstall
# 彻底清除：数据库一起删
s-ui purge        # 或 install.sh purge
```

装完 `s-ui` 打开管理菜单（启停/重启、改设置、改账号、SSL、BBR、Purge…）。

---

## 6. 仓库地址（已配置）

安装脚本、菜单脚本、自更新都从「本仓库」取自己的安装包和更新脚本。

**本仓库已经指向 `Huzhao-1991/s-ui-mo`**，`install.sh` / `s-ui.sh` / `config/config.go` /
`build-release.sh` / `Dockerfile` 的默认值都是它，开箱可用。

要换到别的仓库（比如你 fork 走了），跑一次：

```bash
./setrepo.sh yourname/s-ui-mo
```

它会把这 5 个文件里的默认值一起改写 —— 注意 `build-release.sh` 和 `Dockerfile` 也在内，
因为它们会用 `-X .../config.PanelRepo=` 把仓库名注入二进制；漏掉它们的话，
改完 `config/config.go` 也会在构建时被重新覆盖回旧值。

也可以完全不改源码，用环境变量临时覆盖：

```bash
SUI_REPO=yourname/s-ui-mo   bash install.sh     # 安装/升级源
SUI_PANEL_REPO=yourname/s-ui-mo systemctl restart s-ui   # 自更新检查源
```

CI 发布时会自动用 `-X .../config.PanelRepo=${{ github.repository }}` 把真实仓库写进二进制，
并从 tag 戳版本号到 `config/version`。

---

## 7. 本仓库的结构与打包方式

这个仓库是**内置前端的自包含 fork**，布局和上游有意不同：

| | 上游 `alireza0/s-ui` | 本仓库 |
|---|---|---|
| 前端 | 独立仓库 `s-ui-frontend`，主仓库用 `git submodule` 引用 | **前端源码直接内置**，`.gitmodules` 已删除 |
| `frontend/` | 被 `.gitignore` 忽略（CI 另外拉取） | 随仓库分发，克隆即可看到全部前端改动 |
| `web/html/` | 被忽略（构建时生成） | 已提交（前端已构建并嵌入，`go build` 开箱即用） |
| 与上游的差异 | — | `patches/backend.patch` + `patches/frontend.patch` |

目录大致长这样：

```
.
├── api/ cmd/ config/ core/ database/ service/ util/ ...     Go 后端
├── frontend/src/          前端源码（含 Relay.vue / RelayWizard.vue / ExportLinks.vue 等改动）
├── web/html/              前端构建产物，被 go:embed 打进二进制
├── patches/               相对上游 1.6.10 的完整 diff
├── install.sh             一键安装脚本
├── build-release.sh       跨平台交叉编译 + 打包
└── README-mo.md           本文档
```

只编后端（`web/html` 已就位，不需要 Node）：

```bash
. ./build-tags.sh
CGO_ENABLED=1 go build -tags "$(tags_for docker)" \
  -ldflags "$(ldflags_for docker)" -o sui .
```

改过前端之后要同步一次嵌入目录：

```bash
cd frontend && npm install && npm run build && cd ..
rm -rf web/html && mkdir -p web/html && cp -r frontend/dist/* web/html/
```

`patches/` 只覆盖**代码改动**；`.gitignore`、`.gitmodules` 这类打包元数据的差异不在补丁里。

---

## 8. 已知限制

- **naive 出站**：本机交叉编译用的是 `with_purego` 配置，运行时需要 `libcronet.so` 才能用 naive（与本仓库 Dockerfile 的 docker profile 一致）。不涉及 naive 的部署无影响。
- **翻译**：`server` 组文案有英文 / 简体中文 / 繁体中文三份；`relay`（中转管理）与 `exportLinks`
  （导出链接）两组只有**英文与简体中文**。缺的段靠 i18n 的 `fallbackLocale: 'en'` 回退成英文
  （界面照常可用，不会出现空白），波斯语、越南语、俄语三份则只保留上游原有文案。
- **自更新仅支持 Linux**：Windows 构建下点按钮会返回明确错误。
- **Docker 镜像 CI 已改为手动**：上游 `.github/workflows/docker.yml` 会在推 tag 时自动跑，
  但它推的是**上游自己的命名空间**（Docker Hub `alireza7/s-ui`、`ghcr.io/alireza0/s-ui`）。
  本仓库没有对应的 Docker Hub secret，登录必失败，于是每个 tag 旁边都挂一条失败的 CI。
  要用就手动触发，并先把 `images:` 改成自己的命名空间。
- **官方 CI 的产物与本地手工构建不是同一套工具链**：CI 用 Bootlin musl sysroot（全静态 musl），
  本机 amd64 用 `musl-gcc`（等价），ARM 目标用 Debian 交叉 gcc + `-static`（静态 glibc）。
  两者都能跑，但 ARM 那两份的 DNS/NSS 走静态 glibc 的内置实现，不如 musl 干净；要更干净就直接用 CI 产出。

---

## 9. 改动清单

后端：

| 文件 | 说明 |
|---|---|
| `database/model/server.go` | 新增：Server 模型（name/url/token/remark） |
| `service/serverlist.go` | 新增：ServerListService（GetAll/GetById/Save） |
| `database/schema.go` | 注册 `servers` 表 → 自动迁移 + 纳入备份 |
| `service/config.go` | ConfigService 接入 ServerListService；Save 分发 `servers`；mo3：`GetConfig` 末尾调用 `sanitizeRouteReferences` 并打 WARNING，cooldown 日志文案 `15 seconds` 修正 |
| `service/route_sanitize.go` | 新增（mo3）：启动核心前剔除 `route.rules` / `route.final` 里指向不存在 outbound/endpoint 的悬空引用（判据与 `route_refs.go` 一致），只改送给核心的配置、不动库里存的 route；配套 `service/route_sanitize_test.go` 11 条单测 |

| `api/remote.go` | 新增：中转中间件、转发、地址校验、在线探测 |
| `api/apiService.go` | 接入 ServerListService；`servers` 局部刷新；updateInfo/updatePanel |
| `api/apiHandler.go` | 注册中转中间件与新路由 |
| `service/panel.go` | 面板自更新全套 |
| `service/user.go` | `GetOrCreateToken` |
| `cmd/token.go` / `cmd/cmd.go` | `s-ui token` 子命令 |
| `util/shadowsocks.go` | SS-2022 32 字节密钥方法 |
| `util/realitySni.go` | 新增：Reality SNI 自动选择——按服务器公网 IP 归属国取候选域名表，并发测 TCP 443 延迟，挑最低的；`api/realitySni` 的实现。mo11：全部候选探测失败时不再假成功，返回 `allFailed` + `dnsOk`/`dnsError` DNS 诊断。mo4：自行发现服务器出口 IP（四接口 + 公网 IPv4 校验 + 10 分钟缓存），只探该国候选，结果带 `ip` |
| `util/dnsCheck.go` | 新增（mo11）：`CheckServerDns` 服务器侧带超时域名解析自检；`api/dnsCheck?domain=` 的实现 |
| `util/genLink.go` | VLESS 链接补 `encryption=none/spx/headerType=none`；short_id 优先挑非空值；裸 TCP（`raw`）入站也写 `flow=xtls-rprx-vision` |
| `api/apiHandler.go` / `api/apiService.go` | 注册 `api/realitySni`（GET，参数 ip 可选）；mo11 注册 `api/dnsCheck`（GET，参数 domain）。mo4：`GetRealitySni` 不再用 `getRemoteIp(c)` 兜底，ip 仅作显式覆盖，留空即按服务器出口 IP 判国 |
| `config/config.go` | `PanelRepo` / `GetPanelRepo` |
| `config/version` | `1.6.10-mo5` |

前端：

| 文件 | 说明 |
|---|---|
| `src/layouts/default/Drawer.vue` | 菜单项 + 当前管理对象提示（新增「一键节点」入口） |
| `src/layouts/modals/Client.vue` | 新增 `presetInbounds`：从别处新增用户时预勾入站 |
| `src/layouts/modals/ExportLinks.vue` | 新增：导出订阅 URL / 分享链接弹窗。mo12：声明并使用 `clientIds`，勾选用户时订阅与分享链接只导出选中项，未勾选才导出全部 |
| `src/layouts/modals/ClientLinks.vue` | 用户管理实际调用的节点导出弹窗。mo13：从只导出 VLESS 改为支持 VLESS/VMess/Trojan/Hysteria2/AnyTLS/SS/TUIC，排除 socks/订阅/外部链接，按勾选顺序导出并补失败提示；新增 4 条回归测试 |
| `src/layouts/modals/RelayUsers.vue` | 新增：中转用户管理（列表 / 增删改 / 启用 / 二维码） |
| `src/layouts/modals/RelayLinks.vue` | 新增：中转节点链接弹窗（按用户列出 hy2 等链接 / 复制 / 二维码 / Base64） |
| `src/layouts/modals/RelayWizard.vue` | 新增：添加中转向导。mo5：默认 SNI 不再写死 `www.apple.com`，打开向导即按服务器公网 IP 归属国候选表测延迟自动选择，dest 为空/IP 建站前兜底、拿不到候选则中止。两种模式：接入已有入站 / 批量自动建站（每行链接生成入站+用户+出站+规则）；自动建站支持 `vless+reality`、`hysteria2+住宅IP`、`anytls+住宅IP` 三种入口协议（socks5 列表与地址/SNI/证书字段 hy2 与 anytls 共用，混淆仅 hy2）。VLESS+Reality 新增「自动选域名」按钮（`api/realitySni`）；Reality 参数对齐 rainbowgag/Reality- 脚本（4字节 shortId / 随机指纹 / sniffing）。mo11：allFailed/DNS 坏识别 + `verifyServerDns` 建站前兜底验证 + DNS 坏红色警示条 |
| `src/layouts/modals/Server.vue` | 新增：服务器增改弹窗 |
| `src/locales/{en,zhcn,zhtw}.ts` | 新增文案（三份的覆盖范围见 §8） |
| `src/plugins/api.ts` | 每个请求注入 `X-Remote-Server` |
| `src/plugins/remote.ts` | 新增：当前被管理面板的 id（含持久化） |
| `src/router/index.ts` | `/servers`、`/relay`、`/quick` 路由；启动时拉一次列表 |
| `src/store/modules/data.ts` | servers / currentServer / loadServers / switchServer |
| `src/types/servers.ts` | 新增：Server 类型 |
| `src/views/Relay.vue` | 新增：中转管理页（每张卡片带测速 / 用户管理 / 节点链接） |
| `src/views/Quick.vue` | 新增：一键节点页（hysteria2 / trojan / anytls / vless+reality 四选一，批量建本机入站 + 用户，摊链接；右侧列当前协议已有节点）。VLESS+Reality 复用 api/keypairs?k=reality 现场签密钥对、api/realitySni 自动选域名，参数对齐 rainbowgag/Reality-（4字节 shortId / 随机指纹 / sniff route 规则），凭据用 createClient 默认 uuid+flow。mo9：SNI 空/IP 自动选域名、兜底不再退回面板 IP；mo10：自动选域名按钮四协议通用；mo11：allFailed/DNS 坏识别 + `verifyServerDns` 建站前兜底验证 + DNS 坏红色警示条 |
| `src/plugins/naming.ts` | 新增：safeName / currentHost / normalizeHost / remarkOf（中转向导与一键节点共用） |
| `src/views/Servers.vue` | 新增：服务器列表页 |
| `src/views/Settings.vue` | 版本检查 + 一键升级按钮 |

脚本 / CI：

| 文件 | 说明 |
|---|---|
| `install.sh` | `SUI_AUTO` 全自动、`purge`/`uninstall`、`SUI_REPO`、端口避让 |
| `s-ui.sh` | `SUI_REPO`、卸载保留数据库、`purge`、`token`、菜单第 21 项 |
| `setrepo.sh` | 新增：一键替换仓库占位符 |
| `build-release.sh` | 新增：跨平台交叉编译 + 打包 + SHA256SUMS |
| `.github/workflows/release.yml` | 改为**仅手动触发**；构建时注入 PanelRepo、按 tag 戳版本号 |
| `.github/workflows/docker.yml` | 改为**仅手动触发**（上游是推 tag 就跑，且推的是上游命名空间，见 §8） |
| `Dockerfile` | `ARG PANEL_REPO` |

`patches/backend.patch`、`patches/frontend.patch` 是相对上游的完整 diff，便于逐行审阅。
