package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

const (
	ssoTestClientID     = "simpledms-client"
	ssoTestClientSecret = "simpledms-client-secret"
)

// ssoTestProvider is a minimal OpenID Connect provider. It checks the client secret and the
// PKCE verifier like a real one.
type ssoTestProvider struct {
	t      *testing.T
	server *httptest.Server
	key    *rsa.PrivateKey
	codes  map[string]ssoTestGrant
	// userInfo is served in addition to the ID token. Without it the provider has no such endpoint.
	userInfo map[string]any
	// discoveryStatus is sent instead of the configuration if it is set.
	discoveryStatus int
	// keysStatus is sent instead of the signing keys if it is set.
	keysStatus int
	// invalidKeys is sent instead of the signing keys if it is set.
	invalidKeys string
	// dropsTokenRequests closes the connection instead of answering token requests.
	dropsTokenRequests bool
}

type ssoTestGrant struct {
	claims      map[string]any
	challenge   string
	redirectURI string
}

func newSSOTestProvider(t *testing.T) *ssoTestProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := &ssoTestProvider{t: t, key: key, codes: map[string]ssoTestGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", provider.configuration)
	mux.HandleFunc("GET /keys", provider.keys)
	mux.HandleFunc("POST /token", provider.token)
	mux.HandleFunc("GET /userinfo", func(rw http.ResponseWriter, _ *http.Request) {
		provider.writeJSON(rw, provider.userInfo)
	})
	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)
	return provider
}

func (qq *ssoTestProvider) issuer() string {
	return qq.server.URL
}

func (qq *ssoTestProvider) writeJSON(rw http.ResponseWriter, value any) {
	rw.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(rw).Encode(value); err != nil {
		qq.t.Error(err)
	}
}

func (qq *ssoTestProvider) configuration(rw http.ResponseWriter, _ *http.Request) {
	if qq.discoveryStatus != 0 {
		http.Error(rw, "not available", qq.discoveryStatus)
		return
	}
	configuration := map[string]any{
		"issuer":                                qq.issuer(),
		"authorization_endpoint":                qq.issuer() + "/authorize",
		"token_endpoint":                        qq.issuer() + "/token",
		"jwks_uri":                              qq.issuer() + "/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	}
	if qq.userInfo != nil {
		configuration["userinfo_endpoint"] = qq.issuer() + "/userinfo"
	}
	qq.writeJSON(rw, configuration)
}

func (qq *ssoTestProvider) keys(rw http.ResponseWriter, _ *http.Request) {
	if qq.keysStatus != 0 {
		http.Error(rw, "not available", qq.keysStatus)
		return
	}
	if qq.invalidKeys != "" {
		_, _ = io.WriteString(rw, qq.invalidKeys)
		return
	}
	encode := base64.RawURLEncoding.EncodeToString
	qq.writeJSON(rw, map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "test",
		"n": encode(qq.key.N.Bytes()),
		"e": encode(big.NewInt(int64(qq.key.E)).Bytes()),
	}}})
}

// authorize acts as the provider's sign-in page: it signs in the user with these claims and
// returns the URL the browser is sent back to.
func (qq *ssoTestProvider) authorize(authCodeURL string, claims map[string]any) string {
	qq.t.Helper()
	target, err := url.Parse(authCodeURL)
	if err != nil {
		qq.t.Fatal(err)
	}
	query := target.Query()
	if query.Get("client_id") != ssoTestClientID || query.Get("code_challenge_method") != "S256" {
		qq.t.Fatalf("unexpected authorization request %q", authCodeURL)
	}
	idToken := map[string]any{
		"iss":   qq.issuer(),
		"aud":   ssoTestClientID,
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Minute).Unix(),
		"nonce": query.Get("nonce"),
	}
	for name, value := range claims {
		idToken[name] = value
	}
	code := rand.Text()
	qq.codes[code] = ssoTestGrant{
		claims:      idToken,
		challenge:   query.Get("code_challenge"),
		redirectURI: query.Get("redirect_uri"),
	}
	return query.Get("redirect_uri") + "?" + url.Values{
		"code":  {code},
		"state": {query.Get("state")},
	}.Encode()
}

func (qq *ssoTestProvider) token(rw http.ResponseWriter, req *http.Request) {
	if qq.dropsTokenRequests {
		panic(http.ErrAbortHandler)
	}
	clientID, secret, hasBasicAuth := req.BasicAuth()
	if !hasBasicAuth {
		clientID, secret = req.FormValue("client_id"), req.FormValue("client_secret")
	}
	code := req.FormValue("code")
	grant, isFound := qq.codes[code]
	verifierHash := sha256.Sum256([]byte(req.FormValue("code_verifier")))
	if !isFound || clientID != ssoTestClientID || secret != ssoTestClientSecret ||
		grant.redirectURI != req.FormValue("redirect_uri") ||
		grant.challenge != base64.RawURLEncoding.EncodeToString(verifierHash[:]) {
		rw.WriteHeader(http.StatusBadRequest)
		qq.writeJSON(rw, map[string]string{"error": "invalid_grant"})
		return
	}
	delete(qq.codes, code)
	qq.writeJSON(rw, map[string]any{
		"access_token": "access-token",
		"token_type":   "Bearer",
		"id_token":     qq.sign(grant.claims),
	})
}

func (qq *ssoTestProvider) sign(claims map[string]any) string {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test", "typ": "JWT"})
	if err != nil {
		qq.t.Error(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		qq.t.Error(err)
	}
	signed := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, qq.key, crypto.SHA256, digest[:])
	if err != nil {
		qq.t.Error(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}
