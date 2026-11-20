package common

import (
	"bytes"
	"net/netip"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ClientIP finds the address a request comes from, trusting the
// X-Forwarded-For entries written by the configured reverse proxies.
type ClientIP struct {
	trusted []netip.Prefix
}

// NewClientIP takes the TRUSTED_PROXIES entries, each an address or a
// CIDR. Entries that are neither never match, as with Fiber.
func NewClientIP(trustedProxies []string) ClientIP {
	trusted := make([]netip.Prefix, 0, len(trustedProxies))

	for _, entry := range trustedProxies {
		if strings.Contains(entry, "/") {
			if prefix, err := netip.ParsePrefix(entry); err == nil {
				trusted = append(trusted, unmapPrefix(prefix).Masked())
			}

			continue
		}

		if addr, err := netip.ParseAddr(entry); err == nil {
			addr = addr.Unmap().WithZone("")
			trusted = append(trusted, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}

	return ClientIP{trusted: trusted}
}

// Of returns the client address of the request. Proxies such as nginx
// with $proxy_add_x_forwarded_for or cloud load balancers append the
// peer they saw to whatever X-Forwarded-For the client sent, so only
// the entries on the right are trustworthy. The chain is read from the
// right while the hop that wrote each entry is trusted, and the first
// address that is not a trusted proxy is the client.
func (c ClientIP) Of(ctx *fiber.Ctx) string {
	client := unmap(ctx.Context().RemoteIP())
	if !c.isTrusted(client) {
		return client.String()
	}

	for _, header := range slices.Backward(ctx.Request().Header.PeekAll(fiber.HeaderXForwardedFor)) {
		for _, entry := range slices.Backward(bytes.Split(header, []byte(","))) {
			addr, ok := parseForwardedAddr(string(bytes.TrimSpace(entry)))
			if !ok {
				// A trusted proxy writes an address, so this entry comes
				// from further left. Stop at the last hop known for sure.
				return client.String()
			}

			client = addr
			if !c.isTrusted(client) {
				return client.String()
			}
		}
	}

	// Every hop is a trusted proxy: the leftmost one is the client.
	return client.String()
}

func (c ClientIP) isTrusted(addr netip.Addr) bool {
	for _, prefix := range c.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}

	return false
}

// parseForwardedAddr reads an X-Forwarded-For entry, with or without a
// port as some load balancers write it.
func parseForwardedAddr(entry string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(entry)
	if err != nil {
		addrPort, portErr := netip.ParseAddrPort(entry)
		if portErr != nil {
			return netip.Addr{}, false
		}

		addr = addrPort.Addr()
	}

	return addr.Unmap().WithZone(""), true
}

func unmap(ip []byte) netip.Addr {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.IPv4Unspecified()
	}

	return addr.Unmap()
}

func unmapPrefix(prefix netip.Prefix) netip.Prefix {
	addr := prefix.Addr()
	if !addr.Is4In6() {
		return prefix
	}

	return netip.PrefixFrom(addr.Unmap(), max(prefix.Bits()-96, 0))
}
