package config

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func (s ServerConfig) validateMCP() error {
	host, port, err := net.SplitHostPort(s.MCPListen)
	n, numberErr := strconv.ParseUint(port, 10, 16)
	if err != nil || numberErr != nil || n == 0 || int(n) == s.Port || host != "" && net.ParseIP(host) == nil {
		return errors.New("server.mcp_listen requires [IP]:port distinct from server.port")
	}
	u, err := url.Parse(s.MCPAdvertise)
	if err != nil || (u.Scheme != httpScheme && u.Scheme != httpsScheme) || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(s.MCPAdvertise, "?#*,") || strings.HasSuffix(u.Host, ":") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return errors.New("server.mcp_advertise requires one HTTP(S) origin without credentials, path, query or fragment")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return errors.New("invalid server.mcp_advertise port")
		}
	}
	public, err := url.Parse(s.PublicAdvertise)
	if originPort(u) == s.Port || err == nil && originPort(u) == originPort(public) &&
		strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), strings.TrimSuffix(public.Hostname(), ".")) {
		return errors.New("server.mcp_advertise must identify the dedicated Runner listener")
	}
	return nil
}

func originPort(u *url.URL) int {
	if u.Port() != "" {
		n, _ := strconv.Atoi(u.Port())
		return n
	}
	if u.Scheme == httpsScheme {
		return 443
	}
	return 80
}
