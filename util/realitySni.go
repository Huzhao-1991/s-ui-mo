package util

// realitySni.go —— VLESS+Reality 的「按 IP 归属国自动挑伪装域名」。
//
// 移植自 rainbowgag/Reality- 的 reality.sh：脚本在 VPS 上 curl 测各候选域名
// TCP 443 的 time_connect，挑延迟最低的当 SNI。SUI 这边把同样的逻辑放到
// 后端（浏览器有跨域限制，测不了任意域名的 TCP 延迟）。
//
// 与脚本保持一致的三件事：
//   1. 候选域名表按国家/地区分组（含 www 变体）
//   2. 测的是纯 TCP connect 时间，不是完整 TLS 握手
//   3. serverNames = [SNI, www.SNI]（或反过来）
//
// 查询 IP 归属国走几个公开接口，逐个带超时；全部失败就退回通用候选表
// （sony.com / inet.ws，与 reality.sh 的 OTHER 分支一致），绝不因为查不到国家就报错建不了站。

import (
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// RealitySniResult 是 api/realitySni 返回给前端的对象。
type RealitySniResult struct {
	Sni       string   `json:"sni"`
	ServerNames []string `json:"serverNames"`
	Country   string   `json:"country"`
	LatencyMs int64    `json:"latencyMs"`
	Detail    []SniProbe `json:"detail"`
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

var httpClientSni = &http.Client{Timeout: 4 * time.Second}

// detectCountry 依次问几个公开 IP 库，取第一个成功的两位国家码。
// 失败一律返回 "OTHER"，让调用方用通用候选表。
func detectCountry(ip string) string {
	if ip == "" {
		return "OTHER"
	}
	// 只接受裸 IP / hostname，避免把 scheme 拼进 URL。
	ip = strings.TrimSpace(ip)
	if i := strings.Index(ip, "://"); i >= 0 {
		ip = ip[i+3:]
	}
	if i := strings.IndexAny(ip, "/:"); i > 0 {
		ip = ip[:i]
	}
	if ip == "" {
		return "OTHER"
	}

	for _, tpl := range sniCountryURLs {
		resp, err := httpClientSni.Get(fmtSni(tpl, ip))
		if err != nil {
			continue
		}
		var raw map[string]interface{}
		decodeErr := json.NewDecoder(resp.Body).Decode(&raw)
		resp.Body.Close()
		if decodeErr != nil {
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
// 查归属国 -> 取候选表 -> 逐个测 TCP 443 -> 选延迟最低的。
// 候选全部不可达时退回第一项（与脚本 select_default_sni 的兜底一致）。
func SelectRealitySni(ip string) *RealitySniResult {
	country := detectCountry(ip)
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
			ms, ok := probeTcpLatency(d)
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
