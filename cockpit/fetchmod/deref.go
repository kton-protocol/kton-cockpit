package fetchmod

// deref.go dereferences a located-at URI, behind kton's guards (moved with `kton fetch`, kton #103/#104): a
// 120 s timeout, a destination check on the URL and on every redirect, made again by the dialer on the
// addresses it connects to, a 512 MiB cap, and file:// only with --allow-local.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// maxDeref bounds a fetched body. A locator names a size nobody here chose, and "verify the hash
// afterwards" does not help if the read never finishes.
const maxDeref = 512 << 20

// deref dereferences a URI to bytes. Resolver backends live only here; http(s) and file today. The kernels
// never do this.
func deref(ctx context.Context, uri string, allowLocal bool) ([]byte, error) {
	switch {
	case strings.HasPrefix(uri, "http://"), strings.HasPrefix(uri, "https://"):
		c := &http.Client{
			Timeout: 120 * time.Second,
			// THE address check happens in the dialer, not here: see guardedDial. Checking a hostname
			// and then handing the URL to a client that resolves it AGAIN would mean the address
			// checked is not the address contacted - a resolver answering differently the second time
			// walks straight through.
			Transport: &http.Transport{
				DialContext:           guardedDial(allowLocal),
				TLSHandshakeTimeout:   30 * time.Second,
				ResponseHeaderTimeout: 60 * time.Second,
			},
			// A redirect is a SECOND destination the locator did not name. The dialer checks it
			// too - this is the early, friendlier refusal, and a bound on redirect depth.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("too many redirects")
				}
				return checkDestination(req.URL.Hostname(), allowLocal)
			},
		}
		u, err := url.Parse(uri)
		if err != nil {
			return nil, err
		}
		if err := checkDestination(u.Hostname(), allowLocal); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxDeref))
	case strings.HasPrefix(uri, "file://"):
		// A local path is not a location a stranger gets to name. Even a VERIFIED signer is naming
		// a path on THIS machine, which their signature says nothing about - so this needs a second,
		// explicit yes from the operator (--allow-local).
		if !allowLocal {
			return nil, fmt.Errorf("refusing a file:// locator: it names a path on THIS host, which a signature about content cannot vouch for; pass --allow-local if you meant it")
		}
		f, err := os.Open(strings.TrimPrefix(uri, "file://"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, maxDeref))
	default:
		return nil, fmt.Errorf("no resolver for the scheme of %q", uri)
	}
}

// checkDestination refuses the addresses a locator should never be able to reach from this host:
// loopback, link-local (the cloud metadata service lives at 169.254.169.254), private ranges and
// the unspecified address. A hash check afterwards proves what the bytes ARE; it says nothing about
// the request having been made, and the request is the exploit here.
func checkDestination(host string, allowLocal bool) error {
	if allowLocal {
		return nil
	}
	if host == "" {
		return fmt.Errorf("locator has no host")
	}
	ips, err := lookupIP(host)
	if err != nil {
		return fmt.Errorf("cannot resolve %q: %w", host, err)
	}
	return checkIPs(ips)
}

// checkIPs is the policy itself, over addresses rather than a name. Separated from the lookup so
// that the DIALER can apply it to the addresses it is about to connect to - which is the only place
// the check is load-bearing.
func checkIPs(ips []net.IP) error {
	for _, ip := range ips {
		switch {
		case ip.IsLoopback():
			return fmt.Errorf("refusing a locator pointing at loopback (%s); pass --allow-local if you meant it", ip)
		case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
			return fmt.Errorf("refusing a locator pointing at a link-local address (%s) - this is where cloud metadata services live", ip)
		case ip.IsPrivate():
			return fmt.Errorf("refusing a locator pointing into a private range (%s); pass --allow-local if you meant it", ip)
		case ip.IsUnspecified():
			return fmt.Errorf("refusing a locator pointing at the unspecified address")
		}
	}
	return nil
}

// lookupIP is net.LookupIP behind a variable so a test can answer differently on each call - which
// is precisely the attack: a resolver that returns a public address to the check and a loopback
// address to the connection.
var lookupIP = net.LookupIP

// guardedDial closes the gap between the address CHECKED and the address CONNECTED TO.
//
// A path that called checkDestination(hostname) and then handed the URL to an http.Client whose transport
// resolved that hostname again made two lookups, and nothing tied them together: a resolver under the
// attacker's control (or a TTL-0 record) answers 93.184.216.34 to the first and 127.0.0.1 to the second, and
// `--allow-local` is bypassed without ever being passed. That is DNS rebinding, and a hash check afterwards
// does not help - the request has already been made, and making the request IS the exploit against a metadata
// service or an internal host.
//
// Here the name is resolved ONCE, every address it returns is checked, and the connection is then
// made to a checked address as an IP LITERAL. There is no second lookup for a second answer to come
// back from. TLS still verifies against the URL's hostname: net/http sets the ServerName from the
// request, not from what the dialer connected to.
func guardedDial(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			// Already a literal - nothing can change under us, but it still has to pass.
			if !allowLocal {
				if err := checkIPs([]net.IP{ip}); err != nil {
					return nil, err
				}
			}
			return d.DialContext(ctx, network, addr)
		}
		ips, err := lookupIP(host)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve %q: %w", host, err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("%q resolved to no addresses", host)
		}
		if !allowLocal {
			// ALL of them, not the one we happen to dial: a host answering with one public and one
			// loopback address is not a host this should talk to at all. Refusing outright also
			// keeps the refusal independent of which address the dial happens to succeed on.
			if err := checkIPs(ips); err != nil {
				return nil, err
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}
