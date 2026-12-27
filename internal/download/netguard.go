package download

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"typhon/internal/netguard"

	"golang.org/x/net/idna"
)

// guardedHTTPDial wraps the dialer used for HTTP trackers and webseeds. Their
// addresses come from torrent metadata and magnet links, that is from the
// feed, so a torrent must not be able to point the launcher at the user's own
// machine or network (invariant I-7). BitTorrent peers are deliberately not
// routed through this guard: a LAN peer is a legitimate peer.
func guardedHTTPDial(next dialFunc, resolve netguard.ResolveFunc) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		g := netguard.Guard{Resolve: resolve, Blocked: destinationBlocked}
		return g.Dial(ctx, netguard.DialFunc(next), network, address)
	}
}

// destinationBlocked is the address policy for trackers and webseeds, over
// TCP and UDP alike. Tests that stand up a tracker on loopback replace it;
// production always uses the launcher-wide policy.
var destinationBlocked = netguard.BlockedAddr

// listenPacketFunc is the shape of torrent.ClientConfig.TrackerListenPacket.
type listenPacketFunc func(network, address string) (net.PacketConn, error)

// guardedListenPacket wraps the socket the engine announces to UDP trackers
// from. The engine resolves tracker names itself and writes to the address it
// got, so the destination is checked per packet, on the socket. A nil listen
// means the library default.
func guardedListenPacket(listen listenPacketFunc) listenPacketFunc {
	if listen == nil {
		listen = net.ListenPacket
	}
	return func(network, address string) (net.PacketConn, error) {
		pc, err := listen(network, address)
		if err != nil {
			return nil, err
		}
		return guardedPacketConn{PacketConn: pc}, nil
	}
}

type guardedPacketConn struct{ net.PacketConn }

func (c guardedPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	ip, ok := packetDestination(addr)
	if !ok || destinationBlocked(ip) {
		return 0, fmt.Errorf("%w: %s", netguard.ErrBlocked, addr)
	}
	return c.PacketConn.WriteTo(p, addr)
}

// packetDestination extracts the IP a datagram is addressed to; a destination
// that is not an IP literal is refused, since the engine never hands a bare
// name to the socket.
func packetDestination(addr net.Addr) (netip.Addr, bool) {
	if u, ok := addr.(*net.UDPAddr); ok {
		return netip.AddrFromSlice(u.IP)
	}
	if addr == nil {
		return netip.Addr{}, false
	}
	ap, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr(), true
}

// guardedProxy wraps the proxy choice of the HTTP transports. Behind a proxy
// the dial only reaches the proxy, which then resolves and connects to
// whatever the tracker or webseed URL names, so the URL's host is judged here,
// before the request is handed over, in every spelling a resolver reads as an
// address. A DNS name is not looked up: the lookup belongs to the proxy, and
// a local one would leak the name outside it.
func guardedProxy(next func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if req.URL == nil {
			return nil, fmt.Errorf("%w: request without a URL", netguard.ErrBlocked)
		}
		if proxiedHostBlocked(req.URL.Hostname()) {
			return nil, fmt.Errorf("%w: %s", netguard.ErrBlocked, req.URL.Host)
		}
		return next(req)
	}
}

// proxiedHostBlocked reports whether the proxy would take host for a local
// name or a blocked address. A host that looks numeric but is no address
// either is refused: some resolver may still read it as one.
func proxiedHostBlocked(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(host), "["), "]")
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	// net/http and the proxy send a non-ASCII host in its IDNA form, where
	// full-width digits and dots become an address: judge that form.
	if !isASCII(host) {
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return true
		}
		host = ascii
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if netguard.BlockedName(host) {
		return true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return destinationBlocked(addr.Unmap())
	}
	if !numericHost(host) {
		return false
	}
	addr, ok := parseInetAton(host)
	return !ok || destinationBlocked(addr)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// numericHost is true for a host every label of which starts with a digit:
// no DNS name looks like that (a top-level domain never starts with one), so
// a resolver can only take it for an address.
func numericHost(host string) bool {
	for _, label := range strings.Split(host, ".") {
		if label == "" {
			continue
		}
		if label[0] < '0' || label[0] > '9' {
			return false
		}
		if strings.Trim(label, "0123456789abcdefx") != "" {
			return false
		}
	}
	return strings.ContainsAny(host, "0123456789")
}

// parseInetAton reads an IPv4 address the way inet_aton does: one to four
// parts, each decimal, octal with a leading 0 or hex with 0x, the last part
// filling the bytes the others left.
func parseInetAton(host string) (netip.Addr, bool) {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var vals []uint64
	for _, p := range parts {
		v, ok := atonPart(p)
		if !ok {
			return netip.Addr{}, false
		}
		vals = append(vals, v)
	}
	last := len(vals) - 1
	var ip uint64
	for i, v := range vals[:last] {
		if v > 0xff {
			return netip.Addr{}, false
		}
		ip |= v << (8 * (3 - i))
	}
	if vals[last] >= 1<<(8*(4-last)) {
		return netip.Addr{}, false
	}
	ip |= vals[last]
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(ip)) //nolint:gosec // G115: every part was bounded above, ip < 1<<32
	return netip.AddrFrom4(b), true
}

func atonPart(p string) (uint64, bool) {
	base := 10
	switch {
	case strings.HasPrefix(p, "0x"):
		base, p = 16, p[2:]
	case len(p) > 1 && p[0] == '0':
		base, p = 8, p[1:]
	}
	if p == "" || len(p) > 11 {
		return 0, false
	}
	v, err := strconv.ParseUint(p, base, 64)
	return v, err == nil
}

// directHTTPDial is the guarded dialer for the direct network mode, where the
// library would otherwise open plain sockets to whatever the metadata names.
func directHTTPDial() dialFunc {
	d := &net.Dialer{Timeout: dialTimeout}
	return guardedHTTPDial(d.DialContext, nil)
}

// resolverLookup adapts a net.Resolver to the guard's resolve shape.
func resolverLookup(r *net.Resolver) netguard.ResolveFunc {
	if r == nil {
		return nil
	}
	return func(ctx context.Context, host string) ([]netip.Addr, error) {
		return r.LookupNetIP(ctx, "ip", host)
	}
}
