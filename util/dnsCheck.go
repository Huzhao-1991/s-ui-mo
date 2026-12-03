package util

// dnsCheck.go —— 服务器侧 DNS 解析自检。
//
// 背景：sing-box 的 Reality 服务端握手时要 dial 伪装域名（如 lightnode.com:443），
// 域名解析走系统 DNS。有些 VPS 镜像 systemd-resolved 被禁用但 /etc/resolv.conf
// 仍指向 127.0.0.53 stub —— 面板本身一切正常，唯独 Reality 握手报
// "failed to dial dest: lookup xxx: ... resolve1.service not found"，
// 客户端表现就是 URL 测试超时（38.84.202.97 实测踩过）。
//
// 这里提供两个能力：
//   1. CheckServerDns：纯函数，给定域名做一次带超时的 net.LookupHost；
//   2. api/dnsCheck 接口（见 api/apiService.go GetDnsCheck），
//      前端在选完伪装域名后调它做兜底验证，DNS 坏了当场报警，
//      而不是等用户导入客户端后对着「超时」排查半天。

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

// DnsCheckResult 是 api/dnsCheck 返回给前端的对象。
type DnsCheckResult struct {
	Ok    bool     `json:"ok"`
	Domain string  `json:"domain"`
	Ips   []string `json:"ips,omitempty"`
	Error string   `json:"error,omitempty"`
}

// CheckServerDns 用系统解析器解析 domain，带 3 秒超时。
// 返回解析出的 IP 列表；失败返回错误（含根因，如 resolve1.service not found）。
func CheckServerDns(domain string) ([]string, error) {
	return lookupHost(domain)
}

func lookupHost(domain string) ([]string, error) {
	domain = trimDomain(domain)
	if domain == "" {
		return nil, fmt.Errorf("empty domain")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, domain)
	if err != nil {
		return nil, fmt.Errorf("lookup %s: %w", domain, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("lookup %s: no A/AAAA records", domain)
	}
	return ips, nil
}

// trimDomain 去掉可能带上的 scheme / 端口 / 路径，只留主机名。
func trimDomain(domain string) string {
	domain = strings.TrimSpace(domain)
	if i := strings.Index(domain, "://"); i >= 0 {
		domain = domain[i+3:]
	}
	if i := strings.IndexAny(domain, "/:"); i > 0 {
		domain = domain[:i]
	}
	return strings.TrimSpace(domain)
}
