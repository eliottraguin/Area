package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/routers"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

const nativeReturn = "area://oauth/callback"

// A test provider with a separate authorization code per browser request.
// The Google adapter's signature and claim checks have their own tests.
type testOIDCProvider struct {
	base, issuer string
	codes        sync.Map
}
type testGrant struct {
	nonce     [32]byte
	challenge string
}

func (p *testOIDCProvider) Issuer() string { return p.issuer }
func (p *testOIDCProvider) AuthorizationURL(state, nonce, challenge string) string {
	p.codes.Store(state, testGrant{sha256.Sum256([]byte(nonce)), challenge})
	return p.base + "/test-google?state=" + state
}
func (p *testOIDCProvider) Exchange(_ context.Context, code, verifier string, nonce []byte) (identity.VerifiedIdentity, error) {
	state, subject, _ := strings.Cut(code, ".")
	value, ok := p.codes.LoadAndDelete(state)
	if !ok {
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	grant := value.(testGrant)
	if grant.challenge != oauth2.S256ChallengeFromVerifier(verifier) || !bytes.Equal(grant.nonce[:], nonce) {
		return identity.VerifiedIdentity{}, identity.ErrOIDCCallback
	}
	email := subject + "@gmail.test"
	if subject == "collision" {
		email = "ALICE@gmail.test"
	}
	if subject == "changed" {
		email = "changed@example.test"
		subject = "alice"
	}
	if subject == "unavailable" {
		return identity.VerifiedIdentity{}, identity.ErrOIDCProvider
	}
	return identity.VerifiedIdentity{Issuer: p.Issuer(), Subject: subject, Email: email, EmailVerified: subject != "unverified"}, nil
}

type oidcApp struct {
	*testing.T
	pool     *pgxpool.Pool
	service  *identity.OIDC
	provider *testOIDCProvider
	handler  http.Handler
	router   routers.Router
	logs     bytes.Buffer
}

func newOIDCApp(t *testing.T, base string) *oidcApp {
	t.Helper()
	_, router := loadRouter(t)
	app := &oidcApp{T: t, pool: accountTestPool(t), router: router}
	app.provider = &testOIDCProvider{base: base, issuer: "https://accounts.google.com"}
	service, err := identity.NewOIDC(app.pool, [32]byte{}, base+"/finish", nativeReturn,
		identity.OIDCRegistration{ID: "google", Provider: app.provider, Callback: base + "/oidc/google/callback"},
		identity.OIDCRegistration{ID: "other", Provider: &testOIDCProvider{base: base, issuer: "https://other.example"}, Callback: base + "/oidc/other/callback"})
	if err != nil {
		t.Fatal(err)
	}
	app.service = service
	app.handler = api.NewServer(health.NewChecker(), nil, slog.New(slog.NewJSONHandler(&app.logs, nil))).WithAccounts(app.pool, nil).WithOIDC(service).Handler()
	return app
}

func (a *oidcApp) request(method, path, token string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
	a.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		a.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if rec.Code != want {
		a.Fatalf("%s %s got %d want %d", method, req.URL.Path, rec.Code, want)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		a.Fatal("missing cache protection")
	}
	checkResponseContract(a.T, a.router, req, rec)
	return rec
}

func (a *oidcApp) post(path, token string, body any, status int, out any) {
	a.Helper()
	rec := a.request("POST", path, token, body, nil, status)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			a.Fatal(err)
		}
	}
}

func (a *oidcApp) start(client, token string) (state, verifier string, cookie *http.Cookie) {
	a.Helper()
	verifier = oauth2.GenerateVerifier()
	var auth api.OIDCAuthorization
	path := "/oidc/google/start"
	if token != "" {
		path = "/account/identities/google/start"
	}
	a.post(path, token, api.OIDCStart{Client: api.OIDCStartClient(client), CodeChallenge: oauth2.S256ChallengeFromVerifier(verifier)}, 200, &auth)
	rec := a.request("GET", auth.AuthorizationUrl, "", nil, nil, 303)
	loc, err := rec.Result().Location()
	if err != nil {
		a.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		a.Fatal("missing browser binding")
	}
	return loc.Query().Get("state"), verifier, cookies[0]
}

func (a *oidcApp) callback(subject, client, token string) api.OIDCExchange {
	a.Helper()
	state, verifier, cookie := a.start(client, token)
	path := "/oidc/google/callback?state=" + state + "&code=" + state + "." + subject
	rec := a.request("GET", path, "", nil, cookie, 303)
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		a.Fatal(err)
	}
	code := location.Query().Get("code")
	location.RawQuery = ""
	dest := "http://example.com/finish"
	if client == "native" {
		dest = nativeReturn
	}
	if location.String() != dest || code == "" {
		a.Fatal("invalid client redirect")
	}
	return api.OIDCExchange{Code: code, CodeVerifier: verifier}
}

func (a *oidcApp) decision(subject, token, want string) api.OIDCDecision {
	a.Helper()
	exchange := a.callback(subject, "web", token)
	var result api.OIDCResult
	a.post("/oidc/exchange", "", exchange, 200, &result)
	if string(result.Status) != want || result.Proof == nil || result.Session != nil || result.Email == nil || result.ExpiresAt == nil {
		a.Fatalf("unexpected decision %s", result.Status)
	}
	return api.OIDCDecision{Proof: *result.Proof, CodeVerifier: exchange.CodeVerifier}
}

func (a *oidcApp) localSession(email, token string) string {
	a.Helper()
	hash := sha256.Sum256([]byte(token))
	var id string
	err := a.pool.QueryRow(a.Context(), `
        WITH u AS (INSERT INTO users (email, confirmed_at) VALUES ($1, now()) RETURNING id)
        INSERT INTO sessions (user_id, token_hash, expires_at)
        SELECT id, $2, now() + interval '1 hour' FROM u RETURNING user_id::text
    `, email, hash[:]).Scan(&id)
	if err != nil {
		a.Fatal(err)
	}
	return id
}

func (a *oidcApp) sql(query string, args ...any) {
	a.Helper()
	if _, err := a.pool.Exec(a.Context(), query, args...); err != nil {
		a.Fatal(err)
	}
}

func TestOIDCSignInAndNative(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	decision := a.decision("alice", "", "account_choice_required")
	var first api.Session
	a.post("/oidc/register", "", decision, 201, &first)
	a.post("/oidc/register", "", decision, 400, nil)
	a.post("/sessions", "", map[string]string{"email": first.Account.Email, "password": "invalid password"}, 401, nil)
	a.request("GET", "/account", first.Token, nil, nil, 200)
	a.request("DELETE", "/sessions/current", first.Token, nil, nil, 204)
	a.request("GET", "/account", first.Token, nil, nil, 401)

	exchange := a.callback("changed", "native", "")
	a.post("/oidc/exchange", "", api.OIDCExchange{Code: exchange.Code, CodeVerifier: oauth2.GenerateVerifier()}, 400, nil)
	var result api.OIDCResult
	a.post("/oidc/exchange", "", exchange, 200, &result)
	if result.Status != "authenticated" || result.Session == nil || result.Session.Account != first.Account || first.Token == result.Session.Token {
		t.Fatal("did not return to same user")
	}
	a.post("/oidc/exchange", "", exchange, 400, nil)
	a.request("GET", "/account", result.Session.Token, nil, nil, 200)
	a.request("DELETE", "/sessions/current", result.Session.Token, nil, nil, 204)
	a.request("GET", "/account", result.Session.Token, nil, nil, 401)

	collision := a.decision("collision", "", "account_link_required")
	a.post("/oidc/register", "", collision, 400, nil)
	a.post("/oidc/exchange", "", a.callback("unverified", "web", ""), 400, nil)
	var accounts, links, connections int
	err := a.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM users),(SELECT count(*) FROM external_identities),(SELECT count(*) FROM connections)`).Scan(&accounts, &links, &connections)
	if err != nil || accounts != 1 || links != 1 || connections != 0 {
		t.Fatal("unexpected account or connector records")
	}
	a.sql("UPDATE users SET disabled_at=now()")
	a.post("/oidc/exchange", "", a.callback("alice", "web", ""), 401, nil)
	for _, secret := range []string{first.Token, exchange.Code, exchange.CodeVerifier, decision.Proof, first.Account.Email} {
		if strings.Contains(a.logs.String(), secret) {
			t.Fatal("sensitive log")
		}
	}
}

func TestOIDCYahooLink(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	yahoo := a.localSession("alice@yahoo.test", "local")
	a.localSession("other@yahoo.test", "other")
	decision := a.decision("alice", "", "account_choice_required")
	a.post("/account/identities", "", decision, 401, nil)
	a.post("/account/identities", "local", decision, 204, nil)
	a.post("/account/identities", "local", decision, 400, nil)
	var result api.OIDCResult
	a.post("/oidc/exchange", "", a.callback("alice", "web", ""), 200, &result)
	if result.Session == nil || result.Session.Account.Id.String() != yahoo || result.Session.Account.Email != "alice@yahoo.test" {
		t.Fatal("wrong owner")
	}
	link := a.decision("alice", "local", "account_link_required")
	a.post("/account/identities", "other", link, 400, nil)
	a.post("/account/identities", "local", link, 204, nil)
	a.post("/account/identities", "other", a.decision("alice", "other", "account_link_required"), 409, nil)
	a.post("/account/identities", "local", a.decision("another", "local", "account_link_required"), 409, nil)
	// A secondary email is not reserved as a primary address (Q14).
	a.localSession("alice@gmail.test", "secondary")
	result = api.OIDCResult{}
	a.post("/oidc/exchange", "", a.callback("alice", "web", ""), 200, &result)
	if result.Session == nil || result.Session.Account.Id.String() != yahoo {
		t.Fatal("primary address overrode issuer/subject")
	}
}

func TestOIDCLinkRequiresFreshSession(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	a.localSession("yahoo@example.test", "local")
	d := a.decision("alice", "local", "account_link_required")
	a.sql("UPDATE sessions SET created_at=now()-interval '5 minutes'")
	a.post("/account/identities", "local", d, 403, nil)
	a.post("/account/identities/google/start", "local", api.OIDCStart{Client: "web", CodeChallenge: oauth2.S256ChallengeFromVerifier(oauth2.GenerateVerifier())}, 403, nil)
	a.sql("UPDATE sessions SET revoked_at=now()")
	a.post("/account/identities", "local", d, 401, nil)
}

func TestOIDCRejectsInvalidCallbacks(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	state, _, cookie := a.start("web", "")
	path := "/oidc/google/callback?state=" + state + "&code=" + state + ".alice"
	for _, invalid := range []string{
		"http://wrong.test" + path,
		path + "&state=extra",
		path + "&code=extra",
		path + "&error=denied",
		path + "&iss=https://wrong.test",
		strings.Replace(path, state, "wrong", 1),
	} {
		a.request("GET", invalid, "", nil, cookie, 400)
	}
	a.request("GET", path, "", nil, nil, 400)
	success := a.request("GET", path+"&iss=https://accounts.google.com", "", nil, cookie, 303)
	cleared := success.Result().Cookies()
	if len(cleared) != 1 || cleared[0].Name != cookie.Name || cleared[0].MaxAge >= 0 || cleared[0].Value != "" || !cleared[0].Secure || !cleared[0].HttpOnly || cleared[0].Path != "/" || cleared[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("callback did not securely expire its browser cookie")
	}
	a.request("GET", path, "", nil, cookie, 400)
	state, _, cookie = a.start("web", "")
	path = "/oidc/google/callback?state=" + state + "&error=access_denied"
	rec := a.request("GET", path, "", nil, cookie, 303)
	if rec.Header().Get("Location") != "http://example.com/finish?error=access_denied" {
		t.Fatal("unsafe cancellation redirect")
	}
	a.request("GET", path, "", nil, cookie, 400)
	state, _, cookie = a.start("web", "")
	path = "/oidc/google/callback?state=" + state + "&code=" + state + ".unavailable"
	a.request("GET", path, "", nil, cookie, 502)
	a.request("GET", path, "", nil, cookie, 400)
}

func TestOIDCAtomicClaims(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	one := a.decision("alice", "", "account_choice_required")
	two := a.decision("alice", "", "account_choice_required")
	results := make(chan error, 3)
	for _, d := range []api.OIDCDecision{one, one, two} {
		go func() {
			_, err := a.service.Register(t.Context(), d.Proof, d.CodeVerifier)
			results <- err
		}()
	}
	successes := 0
	for range 3 {
		err := <-results
		if err == nil {
			successes++
		} else if !errors.Is(err, identity.ErrOIDCProof) && !errors.Is(err, identity.ErrLinkRequired) {
			t.Error(err)
		}
	}
	if successes != 1 {
		t.Fatal("expected exactly one registration")
	}
	d := a.decision("bob", "", "account_choice_required")
	a.sql("ALTER TABLE sessions ADD CONSTRAINT force_failure CHECK(false) NOT VALID")
	if _, err := a.service.Register(t.Context(), d.Proof, d.CodeVerifier); err == nil {
		t.Fatal("expected insert failure")
	}
	a.sql("ALTER TABLE sessions DROP CONSTRAINT force_failure")
	a.post("/oidc/register", "", d, 201, nil)
	expired := a.decision("expired", "", "account_choice_required")
	a.sql("UPDATE oidc_tickets SET expires_at=now()")
	a.post("/oidc/register", "", expired, 400, nil)
	a.sql("UPDATE oidc_flows SET expires_at=now()-interval '1 minute'")
	if err := a.service.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	var retained int
	if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM oidc_flows").Scan(&retained); err != nil || retained == 0 {
		t.Fatal("cleanup removed a flow still handing off a ticket")
	}
	a.sql("UPDATE oidc_flows SET consumed_at=now()-interval '11 minutes'")
	if err := a.service.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM oidc_flows").Scan(&count); err != nil || count != 0 {
		t.Fatal("cleanup failed")
	}
}

func TestOIDCCleanupPreservesLiveTickets(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	exchange := a.callback("alice", "web", "")
	// Simulate delayed ticket issuance after a callback near flow expiry.
	a.sql("UPDATE oidc_flows SET expires_at=now()-interval '11 minutes', consumed_at=now()-interval '12 minutes'")
	if err := a.service.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	var result api.OIDCResult
	a.post("/oidc/exchange", "", exchange, 200, &result)
	if result.Proof == nil {
		t.Fatal("expected a registration proof")
	}
	a.sql("UPDATE oidc_tickets SET expires_at=now() WHERE purpose='exchange'")
	if err := a.service.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.post("/oidc/register", "", api.OIDCDecision{Proof: *result.Proof, CodeVerifier: exchange.CodeVerifier}, 201, nil)
}

func TestOIDCCallbackThroughCaddy(t *testing.T) {
	a := newOIDCApp(t, "https://area.example/api")
	handler := newServer(t).WithAccounts(a.pool, nil).WithOIDC(a.service).WithTrustedProxyHeaders(true).Handler()
	request := func(path, proto string, cookie *http.Cookie, want int) *http.Response {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://area.example"+path, nil)
		req.Header.Set("X-Forwarded-Proto", proto)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("proxy returned %d want %d", rec.Code, want)
		}
		return rec.Result()
	}
	start, err := a.service.Provider("google").Start(t.Context(), "web", oauth2.S256ChallengeFromVerifier(oauth2.GenerateVerifier()), "")
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimPrefix(start, "https://area.example/api")
	browser := request(path, "https", nil, 303)
	defer browser.Body.Close()
	loc, err := browser.Location()
	if err != nil {
		t.Fatal(err)
	}
	state := loc.Query().Get("state")
	callback := "/oidc/google/callback?state=" + state + "&code=" + state + ".alice"
	defer request(callback, "http", browser.Cookies()[0], 400).Body.Close()
	defer request(callback, "https", browser.Cookies()[0], 303).Body.Close()
}

func TestOIDCExpiryAndPendingAccount(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	a.sql("INSERT INTO users (email) VALUES ('alice@gmail.test')")
	proof := a.decision("alice", "", "account_link_required")
	a.post("/oidc/register", "", proof, 400, nil)
	a.localSession("local@example.test", "local")
	a.post("/account/identities", "local", proof, 409, nil)
	state, _, cookie := a.start("web", "")
	a.sql("UPDATE oidc_flows SET expires_at=now()")
	a.request("GET", "/oidc/google/callback?state="+state+"&code="+state+".alice", "", nil, cookie, 400)
	ticket := a.callback("bob", "web", "")
	a.sql("UPDATE oidc_tickets SET expires_at=now()")
	var problem api.Problem
	a.post("/oidc/exchange", "", ticket, 400, &problem)
	if problem.Code == nil || *problem.Code != "oidc_flow_expired" {
		t.Fatal("missing expiry problem code")
	}
}

func TestOIDCCrossedCallbacks(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	state, _, cookie := a.start("web", "")
	other, _, otherCookie := a.start("native", "")
	path := "/oidc/google/callback?state=" + state + "&code="
	a.request("GET", path+state+".alice", "", nil, otherCookie, 400)
	a.request("GET", path+other+".bob", "", nil, cookie, 400)
	a.request("GET", path+state+".alice", "", nil, cookie, 400)
	var count int
	if err := a.pool.QueryRow(t.Context(), "SELECT count(*) FROM oidc_tickets").Scan(&count); err != nil || count != 0 {
		t.Fatal("crossed callbacks produced a ticket")
	}
}

func TestOIDCProviderRouting(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	verifier := oauth2.GenerateVerifier()
	body := api.OIDCStart{Client: "web", CodeChallenge: oauth2.S256ChallengeFromVerifier(verifier)}
	a.post("/oidc/disabled/start", "", body, 503, nil)
	var auth api.OIDCAuthorization
	a.post("/oidc/other/start", "", body, 200, &auth)
	if !strings.HasPrefix(auth.AuthorizationUrl, "http://example.com/oidc/other/authorize?") {
		t.Fatal("wrong provider route")
	}
	rec := a.request("GET", auth.AuthorizationUrl, "", nil, nil, 303)
	loc, err := rec.Result().Location()
	if err != nil {
		t.Fatal(err)
	}
	state := loc.Query().Get("state")
	cookie := rec.Result().Cookies()[0]
	path := "/oidc/other/callback?state=" + state + "&code=" + state + ".alice"
	a.request("GET", path+"&iss=https://accounts.google.com", "", nil, cookie, 400)
	a.request("GET", path+"&iss=https://other.example", "", nil, cookie, 303)
}
