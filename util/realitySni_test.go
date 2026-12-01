package util

import (
	"testing"
)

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
	if !found["lightnode.com"] || !found["inet.ws"] {
		t.Errorf("OTHER candidates missing script defaults: %v", sniCandidates["OTHER"])
	}
}

// 不可达 IP 的探测应该很快降级，绝不 panic，且一定返回一个非空 SNI。
func TestSelectRealitySniFallback(t *testing.T) {
	res := SelectRealitySni("192.0.2.1")
	if res == nil || res.Sni == "" {
		t.Fatal("SelectRealitySni returned empty result")
	}
	if len(res.ServerNames) != 2 || res.ServerNames[0] != res.Sni {
		t.Errorf("serverNames not derived from chosen sni: %+v", res)
	}
	if len(res.Detail) == 0 {
		t.Error("expected probe details")
	}
}
