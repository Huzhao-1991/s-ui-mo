package util

import (
	"errors"
	"net"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// stubSni 把出网的两处（问 IP/归属国、TCP 探测）换成内存桩，并清掉出口 IP 缓存。
// 真机验证过的逻辑放在单测里跑，不能依赖测试机能不能连外网。
func stubSni(t *testing.T, fetch func(string) (string, error), probe func(string) (int64, bool)) {
	t.Helper()
	oldFetch, oldProbe := sniFetchText, sniProbeTCP
	if fetch != nil {
		sniFetchText = fetch
	}
	if probe != nil {
		sniProbeTCP = probe
	}
	clearSniIPCache()
	t.Cleanup(func() {
		sniFetchText, sniProbeTCP = oldFetch, oldProbe
		clearSniIPCache()
	})
}

func clearSniIPCache() {
	sniIPMu.Lock()
	sniIPCached, sniIPCacheAt = "", time.Time{}
	sniIPMu.Unlock()
}

// makeServerNames 必须与 reality.sh 的 make_server_names 完全一致：
// 非 www 域名补一对 www，www 域名补一对去 www。
func TestMakeServerNames(t *testing.T) {
	cases := []struct {
		sni  string
		want []string
	}{
		{"computerhistory.org", []string{"computerhistory.org", "www.computerhistory.org"}},
		{"www.railwaymuseum.org.uk", []string{"www.railwaymuseum.org.uk", "railwaymuseum.org.uk"}},
		{"www.samsung.com", []string{"www.samsung.com", "samsung.com"}},
	}
	for _, c := range cases {
		got := makeServerNames(c.sni)
		if len(got) != 2 || got[0] != c.want[0] || got[1] != c.want[1] {
			t.Errorf("makeServerNames(%q) = %v, want %v", c.sni, got, c.want)
		}
	}
}

// 候选表要覆盖脚本里的全部国家，且每个国家至少两个候选域名。
func TestSniCandidatesCoverage(t *testing.T) {
	for _, cc := range []string{"US", "GB", "DE", "JP", "KR", "FR", "SG", "MY", "TW", "HK", "OTHER"} {
		list, ok := sniCandidates[cc]
		if !ok || len(list) < 2 {
			t.Errorf("country %s missing or too few candidates: %v", cc, list)
		}
	}
	// 脚本的兜底两个域名必须在 OTHER 里。
	found := map[string]bool{}
	for _, d := range sniCandidates["OTHER"] {
		found[d] = true
	}
	if !found["sony.com"] || !found["inet.ws"] {
		t.Errorf("OTHER candidates missing script defaults: %v", sniCandidates["OTHER"])
	}
}

func TestIsPublicIP(t *testing.T) {
	cases := map[string]bool{
		"82.139.242.24":    true,
		"1.1.1.1":          true,
		"2a12:6e40::1":     true,
		"10.0.0.1":         false,
		"172.16.5.4":       false,
		"192.168.1.5":      false,
		"127.0.0.1":        false,
		"169.254.1.1":      false,
		"100.64.0.1":       false, // CGNAT，云主机内网常见
		"100.127.255.1":    false,
		"100.128.0.1":      true, // 出了 100.64/10 就是公网
		"0.0.0.0":          false,
		"fe80::1":          false,
		"::1":              false,
		"not-an-ip-at-all": false,
	}
	for raw, want := range cases {
		got := isPublicIP(net.ParseIP(raw))
		if got != want {
			t.Errorf("isPublicIP(%q) = %v, want %v", raw, got, want)
		}
	}
}

// 出口 IP 的发现：跳过出错/垃圾/内网响应的接口，取第一个合法公网 IP，并缓存。
func TestServerPublicIPSkipsBadAnswers(t *testing.T) {
	calls := 0
	stubSni(t, func(url string) (string, error) {
		calls++
		switch {
		case strings.Contains(url, "ipify"):
			return "", errors.New("timeout")
		case strings.Contains(url, "ipinfo"):
			return "<html>rate limited</html>", nil
		case strings.Contains(url, "ifconfig"):
			return "10.0.0.7\n", nil // 内网地址，不能拿去查归属国
		default:
			return " 82.139.242.24 \n", nil
		}
	}, nil)

	if got := serverPublicIP(); got != "82.139.242.24" {
		t.Fatalf("serverPublicIP() = %q, want 82.139.242.24", got)
	}
	if calls != 4 {
		t.Errorf("expected the first three endpoints to be tried, got %d calls", calls)
	}
	// 第二次走缓存，不再问网络
	if got := serverPublicIP(); got != "82.139.242.24" {
		t.Fatalf("cached serverPublicIP() = %q", got)
	}
	if calls != 4 {
		t.Errorf("cache miss: %d calls", calls)
	}
}

func TestServerPublicIPAllBad(t *testing.T) {
	stubSni(t, func(url string) (string, error) {
		return "127.0.0.1", nil
	}, nil)
	if got := serverPublicIP(); got != "" {
		t.Fatalf("serverPublicIP() = %q, want empty", got)
	}
}

// 判归属国用的 IP：显式公网 IP 优先；空/内网/带 scheme 端口时按服务器出口 IP。
func TestTargetIP(t *testing.T) {
	fetch := func(url string) (string, error) {
		if strings.Contains(url, "ipify") {
			return "82.139.242.24", nil
		}
		return "", errors.New("blocked")
	}
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"explicit ipv4", "82.139.242.24", "82.139.242.24"},
		{"explicit ipv6", "2a12:6e40::1", "2a12:6e40::1"},
		{"scheme and port", "http://82.139.242.24:16888/app/", "82.139.242.24"},
		{"space padded", "  82.139.242.24  ", "82.139.242.24"},
		{"private falls back to server ip", "192.168.1.5", "82.139.242.24"},
		{"loopback falls back to server ip", "127.0.0.1", "82.139.242.24"},
		{"empty uses server ip", "", "82.139.242.24"},
		{"hostname resolving to loopback falls back", "localhost", "82.139.242.24"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearSniIPCache()
			stubSni(t, fetch, nil)
			if got := targetIP(c.raw); got != c.want {
				t.Errorf("targetIP(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}

// 归属国查询与脚本的四个接口、字段名一一对应，前一个失败/无国家码就试下一个。
func TestDetectCountry(t *testing.T) {
	const ip = "82.139.242.24"
	t.Run("ipinfo country", func(t *testing.T) {
		stubSni(t, func(url string) (string, error) {
			if strings.Contains(url, "ipinfo.io/82.139.242.24/json") {
				return `{"ip":"82.139.242.24","city":"Berlin","country":"DE"}`, nil
			}
			return "", errors.New("should not be reached")
		}, nil)
		if got := detectCountry(ip); got != "DE" {
			t.Fatalf("detectCountry = %q, want DE", got)
		}
	})
	t.Run("falls through to ipapi.co", func(t *testing.T) {
		stubSni(t, func(url string) (string, error) {
			switch {
			case strings.Contains(url, "ipinfo.io"):
				return `{"bogon":true}`, nil
			case strings.Contains(url, "ipapi.co"):
				return `{"country_code":"de"}`, nil
			default:
				return "", errors.New("should not be reached")
			}
		}, nil)
		if got := detectCountry(ip); got != "DE" {
			t.Fatalf("detectCountry = %q, want DE", got)
		}
	})
	t.Run("ipwho.is country_code", func(t *testing.T) {
		stubSni(t, func(url string) (string, error) {
			if strings.Contains(url, "ipwho.is") {
				return `{"success":true,"country_code":"DE"}`, nil
			}
			return "not json", nil
		}, nil)
		if got := detectCountry(ip); got != "DE" {
			t.Fatalf("detectCountry = %q, want DE", got)
		}
	})
	t.Run("ip-api countryCode", func(t *testing.T) {
		stubSni(t, func(url string) (string, error) {
			if strings.Contains(url, "ip-api.com") {
				return `{"status":"success","countryCode":"DE"}`, nil
			}
			return "", errors.New("blocked")
		}, nil)
		if got := detectCountry(ip); got != "DE" {
			t.Fatalf("detectCountry = %q, want DE", got)
		}
	})
	t.Run("all fail is OTHER", func(t *testing.T) {
		stubSni(t, func(url string) (string, error) { return "", errors.New("offline") }, nil)
		if got := detectCountry(ip); got != "OTHER" {
			t.Fatalf("detectCountry = %q, want OTHER", got)
		}
	})
}

// 核心要求：只在该国候选表里挑延迟最低的。
// 这里把别的国家（US）的域名故意设成延迟最低，确认它不会被选中 ——
// 请求不带 ip 时也一样，归属国来自服务器出口 IP。
func TestSelectRealitySniStaysInsideServerCountry(t *testing.T) {
	var probed []string
	stubSni(t, func(url string) (string, error) {
		switch {
		case strings.Contains(url, "ipify"), strings.Contains(url, "ipinfo.io/ip"),
			strings.Contains(url, "ifconfig.me"), strings.Contains(url, "ipapi.co/ip"):
			return "82.139.242.24", nil
		case strings.Contains(url, "ipinfo.io/82.139.242.24"):
			return `{"country":"DE"}`, nil
		default:
			return "", errors.New("unexpected url " + url)
		}
	}, func(domain string) (int64, bool) {
		probed = append(probed, domain)
		if domain == "computerhistory.org" {
			return 1, true // US 最快也不该被考虑
		}
		// 德国表里让 senckenberg 最快
		if domain == "www.senckenberg.de" {
			return 9, true
		}
		return 30, true
	})

	res := SelectRealitySni("")
	if res.Country != "DE" {
		t.Fatalf("country = %q, want DE (server public IP's country)", res.Country)
	}
	if res.IP != "82.139.242.24" {
		t.Errorf("ip = %q, want server public ip", res.IP)
	}
	if res.Sni != "www.senckenberg.de" {
		t.Fatalf("sni = %q, want www.senckenberg.de", res.Sni)
	}
	if res.LatencyMs != 9 {
		t.Errorf("latency = %d, want 9", res.LatencyMs)
	}

	// 探测过的域名必须恰好是 DE 那一组，不含任何别国域名。
	want := append([]string(nil), sniCandidates["DE"]...)
	got := append([]string(nil), probed...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("probed %v, want exactly the DE list %v", got, want)
	}
	if len(res.Detail) != len(sniCandidates["DE"]) {
		t.Errorf("detail must list only the DE candidates, got %v", res.Detail)
	}
	if !res.DnsOk || res.AllFailed {
		t.Errorf("unexpected flags: %+v", res)
	}
	if len(res.ServerNames) != 2 || res.ServerNames[0] != res.Sni {
		t.Errorf("serverNames not derived from chosen sni: %+v", res.ServerNames)
	}
}

// 显式传了公网 IP（多 IP 机器/脚本调用）时按它判，不混用服务器出口 IP。
func TestSelectRealitySniHonoursExplicitPublicIP(t *testing.T) {
	stubSni(t, func(url string) (string, error) {
		switch {
		case strings.Contains(url, "ipinfo.io/1.2.3.4"):
			return `{"country":"JP"}`, nil
		case strings.Contains(url, "ipify") || strings.Contains(url, "ipinfo.io/ip"):
			return "82.139.242.24", nil
		default:
			return "", errors.New("unexpected " + url)
		}
	}, func(domain string) (int64, bool) { return 12, true })

	res := SelectRealitySni("1.2.3.4")
	if res.Country != "JP" || res.IP != "1.2.3.4" {
		t.Fatalf("got country=%q ip=%q, want JP / 1.2.3.4", res.Country, res.IP)
	}
	for _, p := range res.Detail {
		if !contains(sniCandidates["JP"], p.Domain) {
			t.Errorf("non-JP domain leaked into detail: %+v", res.Detail)
		}
	}
	// 全同延迟时按候选表原顺序取第一项
	if res.Sni != sniCandidates["JP"][0] {
		t.Errorf("tie must keep script order: got %q want %q", res.Sni, sniCandidates["JP"][0])
	}
}

// 归属国不在表里（脚本没收录的国家）走 OTHER 通用表，而不是把别国域名混进来。
func TestSelectRealitySniUnknownCountryUsesOther(t *testing.T) {
	stubSni(t, func(url string) (string, error) {
		switch {
		case strings.Contains(url, "ipinfo.io/91.132.0.1"):
			return `{"country":"CH"}`, nil
		default:
			return "", errors.New("unexpected " + url)
		}
	}, func(domain string) (int64, bool) { return 7, true })

	res := SelectRealitySni("91.132.0.1")
	if res.Country != "OTHER" || res.Sni != "sony.com" {
		t.Fatalf("got country=%q sni=%q, want OTHER / sony.com", res.Country, res.Sni)
	}
	if len(res.Detail) != len(sniCandidates["OTHER"]) {
		t.Errorf("detail = %+v", res.Detail)
	}
}

// 所有候选都不可达：仍然返回该国候选表的第一项做兜底，并标记 AllFailed。
func TestSelectRealitySniAllFailedKeepsCountryFirst(t *testing.T) {
	stubSni(t, func(url string) (string, error) {
		switch {
		case strings.Contains(url, "ipinfo.io/82.139.242.24"):
			return `{"country":"DE"}`, nil
		case strings.Contains(url, "ipify"), strings.Contains(url, "ipinfo.io/ip"):
			return "82.139.242.24", nil
		default:
			return "", errors.New("blocked")
		}
	}, func(domain string) (int64, bool) { return 0, false })

	res := SelectRealitySni("")
	if !res.AllFailed {
		t.Fatal("expected allFailed")
	}
	if res.Sni != sniCandidates["DE"][0] {
		t.Errorf("fallback sni = %q, want first DE candidate %q", res.Sni, sniCandidates["DE"][0])
	}
	if !res.DnsOk {
		// CheckServerDns 在本机解析不了 senckenberg 时会是 false，这里只确认字段被填了
		t.Logf("dns diagnostic: ok=%v err=%q", res.DnsOk, res.DnsError)
	}
}

func TestSelectRealitySniOfflineFallsBackToOtherWithoutPanic(t *testing.T) {
	stubSni(t, func(url string) (string, error) { return "", errors.New("offline") },
		func(domain string) (int64, bool) { return 15, true })

	res := SelectRealitySni("")
	if res == nil || res.Sni == "" {
		t.Fatal("SelectRealitySni returned empty result")
	}
	if res.Country != "OTHER" {
		t.Errorf("country = %q, want OTHER when IP lookup is offline", res.Country)
	}
	if len(res.ServerNames) != 2 || res.ServerNames[0] != res.Sni {
		t.Errorf("serverNames not derived from chosen sni: %+v", res)
	}
	if len(res.Detail) == 0 {
		t.Error("expected probe details")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
