package radar

import (
	"net"
	"strings"
)

// parseScutilProxyOutput 解析 macOS `scutil --proxy` 输出，提取 HTTP/HTTPS/SOCKS 代理启用态与地址。
func parseScutilProxyOutput(raw string) (enabled bool, server string) {
	kv := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(trimmed[:idx])
		v := strings.TrimSpace(trimmed[idx+1:])
		if k != "" && v != "" {
			kv[k] = v
		}
	}
	check := func(enableKey, hostKey, portKey, scheme string) (bool, string) {
		if kv[enableKey] != "1" {
			return false, ""
		}
		host := strings.TrimSpace(kv[hostKey])
		port := strings.TrimSpace(kv[portKey])
		if host == "" {
			return false, ""
		}
		addr := host
		if port != "" && port != "0" {
			addr = net.JoinHostPort(host, port)
		}
		if scheme != "" {
			return true, scheme + "://" + addr
		}
		return true, addr
	}
	if ok, addr := check("HTTPEnable", "HTTPProxy", "HTTPPort", ""); ok {
		return true, addr
	}
	if ok, addr := check("HTTPSEnable", "HTTPSProxy", "HTTPSPort", ""); ok {
		return true, addr
	}
	if ok, addr := check("SOCKSEnable", "SOCKSProxy", "SOCKSPort", "socks5"); ok {
		return true, addr
	}
	if kv["ProxyAutoConfigEnable"] == "1" && kv["ProxyAutoConfigURLString"] != "" {
		return true, kv["ProxyAutoConfigURLString"]
	}
	return false, ""
}
