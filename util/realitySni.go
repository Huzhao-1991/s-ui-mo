package util

// realitySni.go —— VLESS+Reality 的「按服务器公网 IP 归属国自动挑伪装域名」。
//
// 移植自 rainbowgag/Reality- 的 reality.sh：脚本先查本机出口 IP 的归属国家，
// 只在该国家的候选表里 curl 测各域名 TCP 443 的 time_connect，挑延迟最低的
// 当默认 SNI；归属国不在表里才退回通用表。SUI 这边把同样的逻辑放到后端
// （浏览器有跨域限制，也拿不到服务器出口 IP）。
//
// 与脚本保持一致的四件事：
//   1. 归属国取的是**服务器自己的公网 IP**，不是访问面板的浏览器 IP，
//      也不是节点地址栏里填的域名（那可能是 CDN 域名，与服务器无关）
//   2. 候选域名表按国家/地区分组（含 www 变体），只测命中那一国的
//   3. 测的是纯 TCP connect 时间，不是完整 TLS 握手
//   4. serverNames = [SNI, www.SNI]（或反过来）
//
// 查询 IP 归属国走几个公开接口，逐个带超时；全部失败就退回通用候选表
// （sony.com / inet.ws，与 reality.sh 的 OTHER 分支一致），绝不因为查不到国家就报错建不了站。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// RealitySniResult 是 api/realitySni 返回给前端的对象。
type RealitySniResult struct {
	Sni         string     `json:"sni"`
	ServerNames []string   `json:"serverNames"`
	Country     string     `json:"country"`
	IP          string     `json:"ip,omitempty"` // 判国家用的 IP（服务器公网 IP 或其解析结果）
	LatencyMs   int64      `json:"latencyMs"`
	Detail      []SniProbe `json:"detail"`
	// AllFailed=true 表示所有候选域名的 TCP 443 探测都失败了 —— 此时 sni
	// 只是候选表第一项的兜底值，直接拿去当 Reality 伪装域名握手必失败。
	// 前端必须把它当失败处理，而不是当成功结果填进表单。
	AllFailed bool `json:"allFailed"`
	// DnsOk / DnsError 是 AllFailed 时的附带诊断：服务器自己能否解析候选域名。
	// DnsOk=false 几乎总是 systemd-resolved 没起、resolv.conf 指向无人监听的
	// 127.0.0.53 这类系统 DNS 故障（38.84.202.97 实测踩过），前端据此给出
	// 修复指引，而不是让用户对着「客户端超时」一头雾水。
	DnsOk    bool   `json:"dnsOk"`
	DnsError string `json:"dnsError,omitempty"`
}

// SniProbe 记录单个候选域名的探测结果，前端可展开看为什么选了它。
type SniProbe struct {
	Domain    string `json:"domain"`
	LatencyMs int64  `json:"latencyMs"`
	Ok        bool   `json:"ok"`
}

// sniCandidates 与 reality.sh 的 get_sni_candidates 完全相同。
var sniCandidates = map[string][]string{
	"US": {"computerhistory.org", "www.exploratorium.edu", "www.cmog.org", "www.thehenryford.org", "www.museumofplay.org", "www.montereybayaquarium.org"},
	"GB": {"www.railwaymuseum.org.uk", "www.scienceandmediamuseum.org.uk", "www.wealddown.co.uk", "www.rmg.co.uk", "www.nationaltrust.org.uk"},
	"DE": {"www.technik-museum.de", "www.phaeno.de", "www.dasa-dortmund.de", "www.museumfuernaturkunde.berlin", "www.senckenberg.de"},
	"JP": {"www.kobe-oukoku.com", "kyotomm.jp", "www.tepia.jp", "www.kaiyukan.com", "www.ghibli-museum.jp"},
	"KR": {"www.sciencecenter.go.kr", "www.samsung.com"},
	"FR": {"www.cite-espace.com", "www.musee-marine.fr", "museedesconfluences.fr"},
	"SG": {"www.science.edu.sg", "www.peranakanmuseum.nhb.gov.sg", "www.nationalgallery.sg", "www.gardensbythebay.com.sg"},
	"MY": {"iamm.org.my", "www.royalselangor.com", "museumvolunteersjmm.com", "www.gamudaland.com.my"},
	"TW": {"beitoumuseum.org.tw", "www.huashan1914.com", "www.opentix.life", "www.nmtl.gov.tw", "www.ntm.gov.tw", "www.ntmofa.gov.tw", "www.nmp.gov.tw"},
	"HK": {"www.kfbg.org", "hk.science.museum", "www.hkmemory.hk", "www.mplus.org.hk"},
	// 与 reality.sh 的 get_sni_candidates 的 *) 分支逐字一致。
	"OTHER": {"sony.com", "inet.ws"},
}

// 与 reality.sh 的 get_country_code 顺序一致：ipinfo -> ipapi.co -> ipwho.is -> ip-api.com。
var sniCountryURLs = []string{
	"https://ipinfo.io/%s/json",
	"https://ipapi.co/%s/json/",
	"https://ipwho.is/%s",
	"http://ip-api.com/json/%s?fields=status,countryCode",
}

// sniPublicIPURLs 回答「这台机器自己的公网 IP 是多少」，按顺序尝试，都回纯文本。
// 只认公网 IPv4（与脚本 curl -4 取出口 IP 一致）：面板所在机器常有内网地址，
// ipinfo 等接口也可能给出 IPv6；归属国要按实际出站的那张网卡算。
var sniPublicIPURLs = []string{
	"https://api.ipify.org",
	"https://ipinfo.io/ip",
	"https://ifconfig.me/ip",
	"https://ipapi.co/ip/",
}

var httpClientSni = &http.Client{Timeout: 4 * time.Second}

// sniFetchText 是给所有 IP 查询接口用的 GET，单独拎成变量是为了单测能替换。
// 只读前 4KB：这些接口的响应都很小，防止异常响应把内存吃满。
var sniFetchText = func(url string) (string, error) {
	resp, err := httpClientSni.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// sniProbeTCP 测单个候选域名，单独拎成变量是为了单测能替换。
var sniProbeTCP = probeTcpLatency

var (
	sniIPMu       sync.Mutex
	sniIPCached   string
	sniIPCacheAt  time.Time
	sniIPCacheTTL = 10 * time.Minute
)

// isPublicIP 判断是不是可以在公网上路由的单播地址。内网、回环、链路本地、
// 组播和运营商级 NAT（100.64.0.0/10，云主机的虚拟网卡常见）都不算 ——
// 拿这些地址去问归属国只会得到垃圾答案。
func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1]&0xc0 == 64 {
			return false
		}
	}
	return true
}

// serverPublicIP 问外部服务要本机出口 IP，结果缓存 sniIPCacheTTL。
// 全部接口都不通时返回空串（调用方退回 OTHER 候选表），绝不阻塞建站。
func serverPublicIP() string {
	sniIPMu.Lock()
	defer sniIPMu.Unlock()
	if sniIPCached != "" && time.Since(sniIPCacheAt) < sniIPCacheTTL {
		return sniIPCached
	}
	for _, url := range sniPublicIPURLs {
		text, err := sniFetchText(url)
		if err != nil {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(text))
		if !isPublicIP(ip) {
			continue
		}
		sniIPCached = ip.String()
		sniIPCacheAt = time.Now()
		return sniIPCached
	}
	return ""
}

// hostOf 从「可能带 scheme / 端口 / 路径 / 方括号」的输入里取出主机部分。
func hostOf(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(s, "[]")
}

// targetIP 决定用哪个 IP 判归属国：
//   - 调用方给的是公网 IP（含 IPv6）→ 用它，便于显式指定多 IP 机器上的某一出口；
//   - 给的是域名 → 解析出第一个公网 IP；
//   - 空、内网地址、解析失败 → 用本机出口 IP（服务器公网 IP）。
//
// 服务器公网 IP 的解析结果同样缓存（与 serverPublicIP 共用 TTL）。
func targetIP(raw string) string {
	host := hostOf(raw)
	if host == "" {
		return serverPublicIP()
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPublicIP(ip) {
			return ip.String()
		}
		return serverPublicIP()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host); err == nil {
		for _, ip := range ips {
			if isPublicIP(ip) {
				return ip.String()
			}
		}
	}
	return serverPublicIP()
}

// detectCountry 依次问几个公开 IP 库，取第一个成功的两位国家码。
// 失败一律返回 "OTHER"，让调用方用通用候选表。
func detectCountry(ip string) string {
	ip = hostOf(ip)
	if ip == "" {
		return "OTHER"
	}
	for _, tpl := range sniCountryURLs {
		text, err := sniFetchText(fmtSni(tpl, ip))
		if err != nil {
			continue
		}
		var raw map[string]interface{}
		if json.Unmarshal([]byte(text), &raw) != nil {
			continue
		}
		// ipinfo.io -> country；ipapi.co/ipwho.is -> country_code；ip-api.com -> countryCode
		for _, key := range []string{"country", "country_code", "countryCode"} {
			if v, ok := raw[key].(string); ok {
				cc := strings.ToUpper(strings.TrimSpace(v))
				if len(cc) == 2 {
					return cc
				}
			}
		}
	}
	return "OTHER"
}

// fmtSni 是 fmt.Sprintf 的小封装，单独拎出来是为了让 detectCountry 保持短。
func fmtSni(tpl, ip string) string {
	return strings.Replace(tpl, "%s", ip, 1)
}

// probeTcpLatency 测到 domain:443 的纯 TCP connect 时间（毫秒）。
// 失败返回 0, false。超时 3 秒，跟脚本 curl 的 --max-time 4 接近。
func probeTcpLatency(domain string) (int64, bool) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(domain, "443"), 3*time.Second)
	if err != nil {
		return 0, false
	}
	conn.Close()
	ms := time.Since(start).Milliseconds()
	if ms <= 0 {
		ms = 1
	}
	return ms, true
}

// makeServerNames 与 reality.sh 的 make_server_names 一致：
// SNI 不是 www. 开头就补一对，是 www. 开头就去掉 www. 补一对。
func makeServerNames(sni string) []string {
	if !strings.HasPrefix(sni, "www.") {
		return []string{sni, "www." + sni}
	}
	return []string{sni, strings.TrimPrefix(sni, "www.")}
}

// SelectRealitySni 是 api/realitySni 的核心：
// 定服务器公网 IP -> 查归属国 -> 只取该国的候选表 -> 逐个测 TCP 443 -> 选延迟最低的。
// 候选全部不可达时退回该国候选表第一项（与脚本 select_default_sni 的兜底一致）。
//
// ip 参数只是可选覆盖（传公网 IP 或可解析的域名时生效）；留空即用服务器
// 自己的出口 IP —— 面板前端不传它，保证按服务器归属地选，而不是按访问者。
func SelectRealitySni(ip string) *RealitySniResult {
	target := targetIP(ip)
	country := detectCountry(target)
	candidates := sniCandidates[country]
	if len(candidates) == 0 {
		country = "OTHER"
		candidates = sniCandidates["OTHER"]
	}

	type probe struct {
		domain string
		ms     int64
		ok     bool
		order  int
	}
	results := make([]probe, len(candidates))
	done := make(chan int, len(candidates))
	for i, domain := range candidates {
		results[i] = probe{domain: domain, order: i}
		go func(idx int, d string) {
			ms, ok := sniProbeTCP(d)
			results[idx].ms, results[idx].ok = ms, ok
			done <- idx
		}(i, domain)
	}
	for range candidates {
		<-done
	}

	// 按「可达优先、延迟升序、原顺序兜底」排序。
	sort.Slice(results, func(i, j int) bool {
		if results[i].ok != results[j].ok {
			return results[i].ok
		}
		if results[i].ms != results[j].ms {
			return results[i].ms < results[j].ms
		}
		return results[i].order < results[j].order
	})

	best := results[0]
	detail := make([]SniProbe, 0, len(results))
	for _, r := range results {
		detail = append(detail, SniProbe{Domain: r.domain, LatencyMs: r.ms, Ok: r.ok})
	}

	result := &RealitySniResult{
		Sni:         best.domain,
		ServerNames: makeServerNames(best.domain),
		Country:     country,
		IP:          target,
		LatencyMs:   best.ms,
		Detail:      detail,
	}
	// 探测成功本身就意味着 DNS 解析 + TCP 连接都通了，DnsOk 报 true。
	if best.ok {
		result.DnsOk = true
	}

	// 所有候选都探测失败时，sni 没有意义，还得告诉前端为什么失败。
	// 单独做一次 DNS 解析诊断区分两种情况：
	//   DNS 也解析不了 -> 服务器系统 DNS 坏了（sing-box Reality 握手同样会
	//     failed to dial dest，客户端表现就是超时），DnsOk=false；
	//   DNS 正常但 TCP 443 不通 -> 出口被封/防火墙问题，DnsOk=true。
	if !best.ok {
		result.AllFailed = true
		if _, err := CheckServerDns(best.domain); err != nil {
			result.DnsOk = false
			result.DnsError = err.Error()
		} else {
			result.DnsOk = true
		}
	}
	return result
}
