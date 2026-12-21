package apikeys

// cidr.go
//
// API Key 的地址白名单。动机很直接：一个 scoped key 现在能读节点、执行命令、
// 触发升级，而它只是一串 46 字符的字符串 —— 一旦粘进某个 CI 变量或笔记里，
// 任何拿到它的人都能从任何地方用。把"从哪来"也算进凭据，比再加一个 scope 更
// 接近实际威胁模型。

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

const (
	// maxAllowedCIDRs bounds one key's list. Twelve is what an operator with two
	// offices, a home connection and a couple of CI egress ranges asks for; the
	// ceiling exists so the column cannot become an unbounded deny-by-omission
	// puzzle.
	maxAllowedCIDRs = 32
	// maxCIDRLength bounds one entry, in bytes. A prefix is at most 43 characters
	// (an IPv6 prefix plus /128); anything longer is not a prefix.
	maxCIDRLength = 64
)

var (
	// ErrCIDRInvalid rejects an entry that is not an address or a prefix.
	ErrCIDRInvalid = errors.New("allowed_cidrs entries must be IP addresses or CIDR prefixes")
	// ErrNotAllowed rejects a request whose address is outside the key's list.
	ErrNotAllowed = errors.New("API key is not allowed from this address")
)

// NormalizeCIDRs validates and canonicalises an allowlist.
//
// A bare address is stored as /32 or /128 rather than as-is: "1.2.3.4" and
// "1.2.3.4/32" must not be two different rows that behave differently. Prefixes
// are masked, so "10.1.2.3/8" becomes "10.0.0.0/8" — the entry says which
// addresses it covers, not which address happened to be typed.
func NormalizeCIDRs(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if len(entry) > maxCIDRLength {
			return nil, fmt.Errorf("%w: %d bytes", ErrCIDRInvalid, len(entry))
		}
		prefix, err := parseEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("%w: %q", ErrCIDRInvalid, entry)
		}
		canonical := prefix.String()
		if _, duplicate := seen[canonical]; duplicate {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	if len(out) > maxAllowedCIDRs {
		return nil, fmt.Errorf("%w: at most %d entries", ErrCIDRInvalid, maxAllowedCIDRs)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// parseEntry accepts one address or one prefix and returns it as a prefix.
func parseEntry(entry string) (netip.Prefix, error) {
	if strings.Contains(entry, "/") {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return netip.Prefix{}, err
		}
		addr := prefix.Addr().Unmap()
		if addr.Is4() && prefix.Addr().Is4In6() {
			// "::ffff:1.2.3.0/120" is a v4 range written the long way; store it as
			// the v4 prefix a reader expects.
			bits := prefix.Bits() - 96
			if bits < 0 {
				return netip.Prefix{}, ErrCIDRInvalid
			}
			return netip.PrefixFrom(addr, bits).Masked(), nil
		}
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(entry)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// AddressAllowed reports whether remote is inside any entry of the list.
//
// An empty list (or nil) means "no restriction", which is what every key issued
// before this field existed means. An unknown or unparsable remote address with a
// non-empty list is refused: "I cannot tell where this came from" is not the same
// answer as "it came from an allowed place".
func AddressAllowed(cidrs []string, remote string) bool {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return false
	}
	// A caller may hand over "1.2.3.4:5678" or "[::1]:5678"; both are addresses
	// with a port, and neither is a valid prefix on its own.
	if host, err := netip.ParseAddrPort(remote); err == nil {
		remote = host.Addr().String()
	}
	addr, err := netip.ParseAddr(remote)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range cidrs {
		prefix, err := parseEntry(entry)
		if err != nil {
			continue
		}
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
