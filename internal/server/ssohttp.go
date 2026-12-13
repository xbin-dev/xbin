package server

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// ssohttp.go — the one HTTP client every SSO request goes through:
// discovery, the JWKS, the token exchange, UserInfo, GitHub's and Google's
// group APIs — for a sign-in and for the console's connection test alike,
// so the test says what a sign-in will do. Whoever may edit the SSO config
// (xbin:users) picks where xbind connects, and the URLs a discovery
// document names are the far end's, so:
//
//   - the address is judged as the socket connects (the dialer's Control
//     sees the address actually dialled: a DNS answer that changes between
//     a check and the connect reaches nothing) — every hop, every URL;
//   - what is refused is what no identity provider is: link-local
//     (169.254/16, fe80::/10, where the clouds' metadata service sits),
//     the clouds' metadata addresses off link-local, unspecified, "this
//     network", multicast and broadcast. A self-hosted IdP on loopback or
//     on a private LAN works today and keeps working (docs/compat.md).
//     Imports (unless an admin allows a host) and a workspace agent's
//     fetches reach public addresses only (webfetch.PublicAddr): their
//     URLs are a far end's or an agent's text, where an SSO issuer is an
//     admin's;
//   - at most ssoMaxRedirects redirects, on the request's own scheme and
//     host; http and https only; bounded in time and size;
//   - an answer that isn't 200 is an error carrying its status alone (no
//     library reads its body), and a failure says, to a log line, a user's
//     sync error or the test report, xbind's own words (ssoFailed) —
//     never the far end's.
//
// The environment's proxy (HTTPS_PROXY) is honoured, as it always was: a
// proxied request is judged by its URL's literal address, if it names one,
// and the proxy's address as dialled; names are the proxy's to resolve.

const (
	ssoMaxBody      = 1 << 20
	ssoMaxRedirects = 3
	ssoTimeout      = 20 * time.Second // one request, its redirects and body included
)

// ssoMetadata are cloud metadata addresses that aren't link-local.
var ssoMetadata = []netip.Prefix{
	netip.MustParsePrefix("fd00:ec2::254/128"),      // AWS, IPv6
	netip.MustParsePrefix("fd20:ce::254/128"),       // Google Cloud, IPv6
	netip.MustParsePrefix("fd00:c1::a9fe:a9fe/128"), // Oracle Cloud, IPv6
	netip.MustParsePrefix("100.100.100.200/32"),     // Alibaba Cloud
	netip.MustParsePrefix("168.63.129.16/32"),       // Azure's platform endpoint (WireServer)
}

// ssoEmbeds4 are the IPv6 forms whose last 32 bits are the IPv4 address a
// connection reaches: NAT64 (the well-known and local-use prefixes),
// IPv4-compatible and IPv4-translated.
var ssoEmbeds4 = []netip.Prefix{
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
}

// ssoAddrOK reports whether an SSO request may connect to ip.
func ssoAddrOK(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() {
		return true // an IdP beside xbind (::1 is inside ::/96 below)
	}
	for _, p := range ssoEmbeds4 {
		if p.Contains(ip) {
			b := ip.As16()
			ip = netip.AddrFrom4([4]byte(b[12:]))
			break
		}
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	if ip.Is4() && (ip.As4()[0] == 0 || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255})) {
		return false // "this network" (0.0.0.0 is this host) and broadcast
	}
	for _, p := range ssoMetadata {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// ssoFetchError is an SSO request's failure in xbind's words: an address,
// scheme or redirect refused, an answer too large, or one that isn't 200
// (Status).
type ssoFetchError struct {
	Status int
	msg    string
}

func (e *ssoFetchError) Error() string { return e.msg }

var errSSOTooLarge = &ssoFetchError{msg: "answered with more than 1 MiB"}

func ssoRefusedAddr(addr string) error {
	return &ssoFetchError{msg: addr + " is a link-local, cloud-metadata, multicast, broadcast or unspecified address: SSO requests never connect there"}
}

// ssoDialControl judges the address a socket is about to connect to,
// whatever chose it — a name's answer, a redirect, a proxy setting.
func ssoDialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return ssoRefusedAddr(address)
	}
	if !ssoAddrOK(ap.Addr()) {
		return ssoRefusedAddr(ap.Addr().String())
	}
	return nil
}

var ssoDialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: ssoDialControl}

// ssoClient is the client of every SSO request (ssoCtx hands it to
// go-oidc and x/oauth2, which take it from the context).
var ssoClient = &http.Client{
	Transport: ssoTransport{base: &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            ssoDialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           16,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}},
	CheckRedirect: ssoCheckRedirect,
	Timeout:       ssoTimeout,
}

func ssoCtx(ctx context.Context) context.Context { return oidc.ClientContext(ctx, ssoClient) }

// ssoTransport is the scheme and literal-address check before a request
// and the status and size rule after it.
type ssoTransport struct{ base http.RoundTripper }

func (t ssoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, &ssoFetchError{msg: "only http and https URLs are fetched"}
	}
	// Judged here as well as at the socket: through a proxy, the address
	// dialled is the proxy's.
	if ip, err := netip.ParseAddr(req.URL.Hostname()); err == nil && !ssoAddrOK(ip) {
		return nil, ssoRefusedAddr(ip.String())
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch code := resp.StatusCode; {
	case code == http.StatusOK:
		if resp.ContentLength > ssoMaxBody {
			resp.Body.Close()
			return nil, errSSOTooLarge
		}
		resp.Body = &ssoBody{ReadCloser: resp.Body, left: ssoMaxBody}
		return resp, nil
	case ssoRedirect(code) && resp.Header.Get("Location") != "":
		return resp, nil // followed when ssoCheckRedirect allows it
	}
	msg := fmt.Sprintf("answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	if c := ssoOAuthCode(ssoOAuthErrorField(resp.Body)); c != "" {
		msg += " (" + c + ")"
	}
	resp.Body.Close()
	return nil, &ssoFetchError{Status: resp.StatusCode, msg: strings.TrimSpace(msg)}
}

func ssoRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

func ssoCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > ssoMaxRedirects {
		return &ssoFetchError{msg: fmt.Sprintf("redirected more than %d times", ssoMaxRedirects)}
	}
	if from := via[0].URL; req.URL.Scheme != from.Scheme || ssoHostPort(req.URL) != ssoHostPort(from) {
		return &ssoFetchError{msg: "redirected to another scheme or host: SSO requests follow redirects on their own scheme and host only"}
	}
	return nil
}

func ssoHostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// ssoBody fails a read past ssoMaxBody instead of truncating.
type ssoBody struct {
	io.ReadCloser
	left int64
}

func (b *ssoBody) Read(p []byte) (int, error) {
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	if int64(n) > b.left {
		n, b.left = int(b.left), 0
		return n, errSSOTooLarge
	}
	b.left -= int64(n)
	return n, err
}

// ssoOAuthErrorField is the "error" member of a refusal's JSON or form
// body (RFC 6749 §5.2), read no further than 4 KiB.
func ssoOAuthErrorField(body io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(body, 4<<10))
	var j struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &j) == nil {
		return j.Error
	}
	if v, err := url.ParseQuery(string(b)); err == nil {
		return v.Get("error")
	}
	return ""
}

// ssoOAuthCode is code when it is one RFC 6749 §5.2 or GitHub's token
// endpoint defines — a word from a fixed list, never the answer's text.
func ssoOAuthCode(code string) string {
	switch code {
	case "invalid_request", "invalid_client", "invalid_grant", "unauthorized_client", "unsupported_grant_type", "invalid_scope",
		"bad_verification_code", "incorrect_client_credentials", "redirect_uri_mismatch":
		return code
	}
	return ""
}

// ssoFailed is a failed SSO request as a log line, a user's sync error or
// the test report may say it: ssoClient's own refusals and statuses as
// they are, a network failure by its kind, and anything else — a
// library's error, which may quote the answer it couldn't use, or a
// connection's that quotes the first line of something that isn't HTTP —
// as otherwise.
func ssoFailed(err error, otherwise string) error {
	var fe *ssoFetchError
	if errors.As(err, &fe) {
		return fe
	}
	var (
		ne   net.Error
		dns  *net.DNSError
		op   *net.OpError
		sys  *os.SyscallError
		host x509.HostnameError
		ca   x509.UnknownAuthorityError
		inv  x509.CertificateInvalidError
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return errors.New("no answer in time")
	case errors.Is(err, context.Canceled):
		return errors.New("cancelled")
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return errors.New(dns.Name + ": no such host")
		}
		return errors.New(dns.Name + ": the name didn't resolve")
	case errors.As(err, &host):
		return errors.New("its TLS certificate isn't for this host")
	case errors.As(err, &ca):
		return errors.New("its TLS certificate isn't signed by an authority this server trusts")
	case errors.As(err, &inv):
		return errors.New("its TLS certificate isn't valid (expired, or not for a server)")
	case errors.As(err, &op) && op.Op == "dial":
		if errors.As(op.Err, &sys) {
			return errors.New("can't connect: " + sys.Err.Error())
		}
		return errors.New("can't connect")
	}
	return errors.New(otherwise)
}

// ssoTokenErr is a failed code exchange in xbind's words. x/oauth2 also
// fails a 200 that names an error (some IdPs answer so): its code is kept
// when ssoOAuthCode knows it.
func ssoTokenErr(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		if c := ssoOAuthCode(re.ErrorCode); c != "" {
			return errors.New("the token endpoint refused the code (" + c + ")")
		}
		return errors.New("the token endpoint refused the code")
	}
	return fmt.Errorf("token endpoint: %w", ssoFailed(err, "its answer couldn't be read"))
}

// ssoGetJSON reads url's JSON answer into v through ssoClient.
func ssoGetJSON(ctx context.Context, rawURL string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return errors.New("not a URL")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := ssoClient.Do(req)
	if err != nil {
		return ssoFailed(err, "the request failed")
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return ssoFailed(err, "the answer isn't JSON")
	}
	return nil
}

// ssoURL is s when it is an absolute http(s) URL (re-encoded), else "":
// what of a discovery document xbind requests, or shows.
func ssoURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s) > 2048 {
		return ""
	}
	return u.String()
}

// ssoDiscovery is the part of an issuer's discovery document sign-in uses.
type ssoDiscovery struct {
	Issuer   string   `json:"issuer"`
	Auth     string   `json:"authorization_endpoint"`
	Token    string   `json:"token_endpoint"`
	JWKS     string   `json:"jwks_uri"`
	UserInfo string   `json:"userinfo_endpoint"`
	Algs     []string `json:"id_token_signing_alg_values_supported"`
}

// ssoProvider is a discovered OIDC issuer: its document, go-oidc's
// provider (UserInfo) and the JWKS that ID tokens are checked against,
// every request of theirs on ssoClient.
type ssoProvider struct {
	issuer string
	doc    ssoDiscovery
	algs   []string
	prov   *oidc.Provider
	keys   oidc.KeySet
}

// ssoDiscover reads issuer's discovery document (go-oidc's NewProvider,
// done here so its failures are said in xbind's words): the issuer it
// names must be issuer exactly, an endpoint that isn't an http(s) URL is
// as absent, and the authorization, token and JWKS endpoints must be
// there.
func ssoDiscover(ctx context.Context, issuer string) (*ssoProvider, error) {
	wellKnown := strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
	var d ssoDiscovery
	if err := ssoGetJSON(ctx, wellKnown, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", wellKnown, err)
	}
	if d.Issuer != issuer {
		named := ssoURL(d.Issuer)
		if named == "" {
			named = "one that isn't an http(s) URL"
		}
		return nil, fmt.Errorf("the discovery document names another issuer (%s): the issuer must be exactly the one it names", named)
	}
	d.Auth, d.Token, d.JWKS, d.UserInfo = ssoURL(d.Auth), ssoURL(d.Token), ssoURL(d.JWKS), ssoURL(d.UserInfo)
	switch {
	case d.JWKS == "":
		return nil, errors.New("the discovery document names no http(s) jwks_uri: ID tokens couldn't be verified")
	case d.Auth == "":
		return nil, errors.New("the discovery document names no http(s) authorization_endpoint")
	case d.Token == "":
		return nil, errors.New("the discovery document names no http(s) token_endpoint")
	}
	var algs []string // go-oidc's NewProvider keeps the ones it verifies
	for _, a := range d.Algs {
		switch a {
		case oidc.RS256, oidc.RS384, oidc.RS512, oidc.ES256, oidc.ES384, oidc.ES512, oidc.PS256, oidc.PS384, oidc.PS512, oidc.EdDSA:
			algs = append(algs, a)
		}
	}
	cctx := ssoCtx(context.Background()) // go-oidc keeps it for later requests: values only
	pc := oidc.ProviderConfig{IssuerURL: issuer, AuthURL: d.Auth, TokenURL: d.Token, JWKSURL: d.JWKS, UserInfoURL: d.UserInfo, Algorithms: algs}
	return &ssoProvider{issuer: issuer, doc: d, algs: algs, prov: pc.NewProvider(cctx),
		keys: ssoKeySet{oidc.NewRemoteKeySet(cctx, d.JWKS)}}, nil
}

// verifier checks an ID token for clientID: what go-oidc's
// Provider.Verifier builds, on the sanitised key set.
func (p *ssoProvider) verifier(clientID string) *oidc.IDTokenVerifier {
	return oidc.NewVerifier(p.issuer, p.keys, &oidc.Config{ClientID: clientID, SupportedSigningAlgs: p.algs})
}

// ssoKeySet is go-oidc's RemoteKeySet (cached, fetched again for a key it
// doesn't know) with its failures in xbind's words: the library quotes a
// JWKS it couldn't parse.
type ssoKeySet struct{ oidc.KeySet }

func (k ssoKeySet) VerifySignature(ctx context.Context, jwt string) ([]byte, error) {
	payload, err := k.KeySet.VerifySignature(ctx, jwt)
	if err != nil {
		return nil, fmt.Errorf("the ID token's signature didn't verify against the issuer's keys (jwks_uri): %w",
			ssoFailed(err, "none of them signed it, or they couldn't be read"))
	}
	return payload, nil
}
