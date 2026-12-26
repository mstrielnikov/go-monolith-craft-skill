# Go Edge Security: Auth/OIDC, Cookies, Headers, CORS, Proxies & Rate Limiting

Framework-agnostic Go backend security patterns hardened against real-world vulnerabilities observed in starter examples (open proxies, SSRF/DNS rebinding, Login CSRF, cookie forgery, CORS credential theft, `X-Forwarded-For` spoofing, header-smuggling, and memory/goroutine DoS).

---

## 1. Framework-Agnostic Security Architecture

Keep **all security policies, cryptographic verification, SSRF IP filters, session codecs, and rate-limit accounting** in pure Go packages depending only on stdlib (`context`, `net/netip`, `crypto/*`, `net/http`) and `golang.org/x/*`. Mount thin adapters per transport engine:

| Security Control | Pure Framework-Agnostic Core | `net/http` / `chi` / `httprouter` / `gin` | `fiber` (`fasthttp`) | `gnet` (Event-Loop) |
|---|---|---|---|---|
| **OIDC / OAuth2** | `AuthService` (`x/oauth2` + `go-oidc/v3`, PKCE S256, cookie-bound `state`+`nonce`, tuned `http.Client`, `io.LimitReader`) | Thin `/login` & `/callback` handlers + auth middleware storing principal in `r.Context()` | Native `fiber.Handler` calling `AuthService`, mapping `*http.Cookie` ↔ `*fiber.Cookie` | Keep OIDC at HTTP edge, or offload token exchange to a bounded worker pool — **never block `OnTraffic`** |
| **Host & Security Headers** | `SecurityPolicy` (lowercase `Host` allowlist, strict CSP, TLS-gated HSTS, `nosniff`, `Permissions-Policy`, `Referrer-Policy`) | Outermost `func(http.Handler) http.Handler` (or `gin.HandlerFunc` with `AbortWithStatusJSON`) | Native `fiber.Handler` (`c.Hostname()`, `c.Set(...)`) + `fiber.Config` timeouts | Validate `Host` & cap header bytes/read deadline in HTTP codec on `gnet.Conn` |
| **CORS** | `CORSPolicy.Eval(method, origin, acrm, acrh)` with explicit allowlist & `Vary` | Outermost middleware (runs *before* routing so `OPTIONS` preflights succeed) | Native `fiber/middleware/cors` or `CORSPolicy.Eval` + `c.Vary(...)` | Apply `CORSPolicy.Eval` inside HTTP codec before worker dispatch |
| **Cookies & Sessions** | `SessionStore` (CSPRNG opaque ID or AEAD token, `__Host-` prefix, `HttpOnly; Secure; SameSite=Lax`, constant-time check) | `http.SetCookie` / `r.Cookie`, `401` vs `403` | `c.Cookie` / `c.Cookies` | Parse `Cookie` / emit `cookie.String()` in codec; offload store lookup to worker pool |
| **Forward Proxy & `CONNECT`** | `ProxyPolicy` (`Proxy-Authorization`, host/port allowlist, post-DNS `net.Dialer.Control` SSRF filter, RFC 9110 hop-by-hop stripping) | Intercept `CONNECT` & absolute-URI requests in an **outer `http.Handler` before router** + `http.Hijacker` + half-close tunnel | **Avoid Fiber for `CONNECT` proxying** (lacks `http.Hijacker` in normal handlers); use `net/http` or `gnet` | Ideal for L4/`CONNECT` tunneling: SSRF-filtered non-blocking dial + idle deadlines, zero goroutine-per-conn |
| **Reverse Proxy** | Pre-built upstream pool + tuned `http.Transport` + trusted-proxy forwarding rules + safe `502`/`504` error mapper | Pre-constructed `httputil.ReverseProxy` using Go 1.20+ **`Rewrite`** (mounts directly via `gin.WrapH` or `http.Handler`) | `fiber/middleware/proxy` with tuned `fasthttp.HostClient` + `EnableTrustedProxyCheck` | L4 TCP proxy or HTTP/1.1 proxy with explicit hop-by-hop stripping + upstream deadlines |
| **Body & Upload Limits** | Byte cap + `errors.As(err, &maxBytesErr)` → `413` + streaming `MultipartReader` + MIME sniffing (`http.DetectContentType`) | `http.MaxBytesReader` (ensure custom `ResponseWriter`s implement `Unwrap()`) + `defer MultipartForm.RemoveAll()` | `fiber.Config{BodyLimit: max}` + `io.LimitReader` on `BodyStream()` | Track running body byte count in `OnTraffic`; write `413` + close before buffering |
| **Rate Limiting** | Non-blocking `Limiter.Allow(ctx, key) (Decision, error)` → `429` + `Retry-After` (sharded TTL/LRU or Redis GCRA) | Middleware keyed by verified client IP (explicit `TrustedProxies` CIDRs) or authenticated tenant ID | Native `fiber.Handler` with `EnableTrustedProxyCheck: true` + `TrustedProxies` | Lock-free/sharded non-blocking `Allow(remoteIP)` in `OnOpen`/`OnTraffic` |

---

## 2. OIDC, OAuth2 & Session Cookie Hardening

### OIDC / OAuth2 Mandatory Controls
1. **Use real OIDC when authenticating users**: verify `id_token` signatures via provider JWKS (`github.com/coreos/go-oidc/v3/oidc`), validating `iss`, `aud`, `exp`, and `nonce` — do not treat an opaque OAuth2 access token as an identity assertion without verifying userinfo over HTTPS.
2. **Always enable PKCE (S256)**: generate a per-login verifier (`oauth2.GenerateVerifier()`) and pass `oauth2.S256ChallengeOption(verifier)` on `AuthCodeURL` and `oauth2.VerifierOption(verifier)` on `Exchange`.
3. **Bind `state`, `nonce`, and PKCE verifier to the browser (prevents Login CSRF & memory DoS)**:
   - Store a signed/encrypted short-lived `HttpOnly; Secure; SameSite=Lax` transaction cookie (`__Host-oidc_tx`) containing `{state, nonce, verifier, expires_at}`, or bind the server-side single-use record to a browser cookie token and delete it **atomically** on first use.
   - Never keep an unbounded global `stateCache` without browser binding (vulnerable to both Login CSRF and `/login` memory-exhaustion DoS).
4. **Bound all IdP calls**: pass `context.WithTimeout(r.Context(), 5*time.Second)` + a custom `*http.Client` via `context.WithValue(ctx, oauth2.HTTPClient, httpClient)` to `oauth2Config.Exchange`; always check `resp.StatusCode == http.StatusOK`, bound `resp.Body` with `io.LimitReader`, handle `?error=` callback params, and never return raw `err.Error()` to clients.
5. **Validate credentials at startup**: fail fast if `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, or HTTPS `OIDC_REDIRECT_URL` are missing in production.

### Cookie & Session Rules
- **Session token**: CSPRNG 32-byte opaque ID backed by Redis/Postgres (or AEAD-encrypted cookie), compared via `subtle.ConstantTimeCompare` where applicable. Never static or predictable values.
- **Strict cookie flags**:
  ```go
  http.SetCookie(w, &http.Cookie{
      Name:     "__Host-session", // Browser-enforced Secure + Path=/ + host-only (no Domain)
      Value:    sessionID,
      Path:     "/",
      Domain:   "",               // Empty = host-only (never leak to sibling subdomains or hardcode "localhost")
      MaxAge:   int((12 * time.Hour).Seconds()),
      HttpOnly: true,
      Secure:   cfg.HTTPS,        // Always true in production
      SameSite: http.SameSiteLaxMode, // Or StrictMode for admin/banking flows
  })
  ```
- **Login & logout are `POST` only** (never `GET /login`), rotate the session ID immediately on authentication (prevents session fixation), enforce CSRF / `Sec-Fetch-Site` validation on cookie-authenticated mutations, and return **`401 Unauthorized`** for missing/invalid auth vs. **`403 Forbidden`** for insufficient privileges.
- For compile-time **Type-State authentication flows** (`OIDCChallenge` → `PrimaryVerified` → `MFAChallenge` → `AuthenticatedSession` / `StepUpVerified`) paired with crash-durable `auth_ceremonies` and durable OTP/alert delivery, see [references/caching-auth-durable-go.md](./caching-auth-durable-go.md).

---

## 3. Security Headers, Host Validation & CORS

### Host Header & Static File Hygiene
- Validate `strings.ToLower(r.Host)` against a configurable allowlist matching the deployed hostname(s) (never hardcode `"localhost:8080"` independently of `PORT`).
- **Disable static directory listings** (`indexes = false`; wrap `http.FileServer` to reject directory index reads).
- Always render dynamic HTML with **`html/template`** (never `text/template`, which causes reflected XSS whenever request headers like `r.Host` are interpolated).

### Modern Security Headers Baseline
- `Content-Security-Policy`: strict allowlist with per-request cryptographic nonce for scripts — **never** `script-src * 'unsafe-inline'`. Always include `default-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'`.
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY` (legacy fallback paired with CSP `frame-ancestors 'none'`)
- `Referrer-Policy: strict-origin-when-cross-origin`
- `Permissions-Policy: geolocation=(), microphone=(), camera=()`
- `Strict-Transport-Security`: emit **only over HTTPS** (`r.TLS != nil` or verified TLS-terminating trusted proxy); add `includeSubDomains; preload` only after confirming every subdomain supports HTTPS.
- **Do NOT set `X-XSS-Protection: 1; mode=block`** (deprecated by OWASP; omit or set `0` alongside a strong CSP).

### Spec-Compliant CORS Middleware
1. **Never combine `Access-Control-Allow-Origin: *` with `Access-Control-Allow-Credentials: true`** (spec-invalid; and never reflect arbitrary `Origin` headers without exact allowlist matching).
2. Always append **`Vary: Origin`** (plus `Vary: Access-Control-Request-Method`, `Vary: Access-Control-Request-Headers` on preflight) using `Header().Add("Vary", ...)` to prevent CDN/proxy cache poisoning.
3. Treat a request as a CORS preflight **only** when `r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != ""`.
4. List only valid HTTP methods (`GET, POST, PUT, PATCH, DELETE` — not `UPDATE`), cap `Access-Control-Max-Age` at `7200` (2h), and mount CORS **before** route matching.

---

## 4. Forward Proxy, `CONNECT` Tunneling & Reverse Proxy Hardening

### Forward Proxy & SSRF-Safe Dialing (Zero Open-Proxy / DNS-Rebinding Risk)
Never forward arbitrary requests based on a trivial header or pre-DNS string check. Every forward proxy or webhook/egress fetcher MUST enforce:

1. **Authentication & Policy**: require `Proxy-Authorization` (or mTLS) plus an explicit destination host/port allowlist (e.g., `443` only).
2. **Post-DNS SSRF Protection via `net.Dialer.Control`**:
   Validate the **actual resolved IP address** right before `connect()` so DNS rebinding cannot bypass host checks:

```go
func NewSSRFSafeDialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("invalid dial address: %w", err)
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("invalid dial IP: %w", err)
			}
			addr = addr.Unmap() // Normalize IPv4-mapped IPv6 (::ffff:127.0.0.1)
			if isBlockedIP(addr) {
				return fmt.Errorf("dial to private or reserved IP %s blocked", addr)
			}
			return nil
		},
	}
}

func isBlockedIP(addr netip.Addr) bool {
	return !addr.IsValid() ||
		addr.IsLoopback() ||           // 127.0.0.0/8, ::1
		addr.IsPrivate() ||            // 10/8, 172.16/12, 192.168/16, fc00::/7
		addr.IsLinkLocalUnicast() ||   // 169.254.0.0/16 (cloud IMDS!), fe80::/10
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||        // 0.0.0.0, ::
		netip.MustParsePrefix("100.64.0.0/10").Contains(addr) // CGNAT
}
```

3. **Outer `http.Handler` for `CONNECT` & Hop-by-Hop Stripping**:
   - Path routers (`chi`, `httprouter`, `gin`) cannot route `CONNECT host:port` authority-form targets. Intercept `r.Method == http.MethodConnect` in an outer `http.Handler` wrapping the router.
   - Strip all RFC 9110 hop-by-hop headers (`Connection`, `Proxy-Connection`, `Keep-Alive`, `Proxy-Authenticate`, `Proxy-Authorization`, `TE`, `Trailer`, `Transfer-Encoding`, `Upgrade`, plus every header named inside `Connection`) on **both** outbound requests and inbound responses.
   - Clone requests (`outReq := r.Clone(ctx)`) before mutating `URL`/`Header` (never mutate `r` in place).
   - For `CONNECT` tunnels via `http.Hijacker`: dial target with `NewSSRFSafeDialer`, write `HTTP/1.1 200 Connection Established\r\n\r\n`, then pipe bidirectionally with **idle deadlines**, TCP half-close propagation (`CloseWrite()`), and immediate peer closure when either side errors or finishes (zero goroutine/FD leaks).

### Reverse Proxy Rules (`httputil.ReverseProxy`)
- **Pre-construct `*httputil.ReverseProxy` once** at startup with a tuned `*http.Transport` (never allocate per request or ignore `url.Parse` errors).
- **Use Go 1.20+ `Rewrite`** (never deprecated `Director` and never hand-roll `RoundTrip` + `c.Header(k, v)` loops, which drop multi-value headers like `Set-Cookie` and leak hop-by-hop headers):
  ```go
  proxy := &httputil.ReverseProxy{
      Transport: tunedTransport,
      Rewrite: func(pr *httputil.ProxyRequest) {
          pr.SetURL(upstreamURL)
          // pr.Out already has untrusted inbound X-Forwarded-* stripped!
          // Copy trusted client headers explicitly only when peer is in TrustedProxies, then:
          pr.SetXForwarded()
      },
      ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
          slog.ErrorContext(r.Context(), "upstream proxy failure", slog.Any("error", err))
          status := http.StatusBadGateway
          if errors.Is(err, context.DeadlineExceeded) {
              status = http.StatusGatewayTimeout
          }
          http.Error(w, http.StatusText(status), status) // Never leak raw err.Error()!
      },
  }
  ```

---

## 5. Body Limits, File Uploads & Non-Blocking Rate Limiting

### Bounded Request Bodies & Uploads
- Wrap `r.Body = http.MaxBytesReader(w, r.Body, maxBytes)` (or set `fiber.Config{BodyLimit: maxBytes}`) **before** decoding JSON or multipart forms, and pair with `http.Server.ReadTimeout` to stop slow-trickle DoS.
- Detect body-size overflow strictly with **`errors.As(err, &maxBytesErr)`** (`var maxBytesErr *http.MaxBytesError`) → `413 Request Entity Too Large` — never raw `err.(*http.MaxBytesError)`.
- When using `r.ParseMultipartForm`, **always** call `defer r.MultipartForm.RemoveAll()` to clean up spilled temp files. For large concurrent uploads, stream parts via `r.MultipartReader()` + `io.LimitReader` instead (avoids stdlib's extra 10 MiB non-file buffer overhead).
- Sniff actual file content (`http.DetectContentType` on first 512 bytes), validate against an allowlist, and replace client-supplied filenames with generated UUIDs/ULIDs.
- Ensure any custom `http.ResponseWriter` middleware implements `Unwrap() http.ResponseWriter` so `http.MaxBytesReader` and `http.NewResponseController` reach the underlying server response.

### Non-Blocking, Eviction-Safe Rate Limiting
1. **Fail fast with `429 Too Many Requests` + `Retry-After`** — never call blocking `uber-go/ratelimit.Take()` on public HTTP handlers (blocks goroutines/sockets indefinitely during bursts and ignores `r.Context().Done()`).
2. **Never use unsynchronized package globals** (`prev := time.Now()` races under concurrent traffic) or unbounded per-IP maps (OOM DoS under IP-spray attacks).
   - Single-node: sharded bounded LRU/TTL cache of `golang.org/x/time/rate.Limiter` (evict stale keys).
   - Multi-replica: Redis atomic GCRA / sliding-window Lua script or Postgres/Valkey store with TTL cleanup.
3. **Never trust spoofable `X-Forwarded-For` headers**:
   - In Gin, **always** call `r.SetTrustedProxies(explicitCIDRs)` (or `r.SetTrustedProxies(nil)` when exposed directly) — Gin's default trusts `0.0.0.0/0`!
   - In `net/http`/`chi`/`httprouter`, inspect `X-Forwarded-For` / `Forwarded` *only* when `net.SplitHostPort(r.RemoteAddr)` belongs to an explicit trusted-proxy `netip.Prefix` list; otherwise key strictly on `RemoteAddr` or authenticated `userID`/`tenantID`.
