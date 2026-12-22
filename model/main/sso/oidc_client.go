package sso

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/util/netguard"
)

const providerTimeout = 15 * time.Second

// OIDCClient talks to the providers that organizations configure. Their URLs are untrusted.
type OIDCClient struct {
	allowLocalProviders bool
	httpClient          *http.Client
}

// NewOIDCClient creates a client. allowLocalProviders permits providers in the private network
// and must be false if organizations do not trust each other, as in SaaS mode.
func NewOIDCClient(allowLocalProviders bool) *OIDCClient {
	guard := netguard.NewAddressGuard(allowLocalProviders, allowLocalProviders)
	client := &OIDCClient{allowLocalProviders: allowLocalProviders}
	client.httpClient = &http.Client{
		Timeout: providerTimeout,
		Transport: &providerTransport{
			client: client,
			next: &http.Transport{
				// A proxy would resolve the target itself and bypass the address guard.
				Proxy: nil,
				DialContext: guard.DialContext(&net.Dialer{
					Timeout:   5 * time.Second,
					KeepAlive: 30 * time.Second,
				}),
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          10,
				IdleConnTimeout:       30 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
			},
		},
	}
	return client
}

// ValidateIssuer checks the form of an issuer URL without connecting to it.
func (qq *OIDCClient) ValidateIssuer(issuer string) error {
	issuerURL, err := url.Parse(issuer)
	if err != nil || issuerURL.RawQuery != "" || issuerURL.Fragment != "" {
		return ErrInvalidIssuer
	}
	return qq.validateURL(issuerURL)
}

func (qq *OIDCClient) validateURL(target *url.URL) error {
	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if host == "" || target.User != nil {
		return ErrInvalidIssuer
	}
	addr, err := netip.ParseAddr(host)
	isLoopback := host == "localhost" || (err == nil && addr.Unmap().IsLoopback())
	if isLoopback && !qq.allowLocalProviders {
		return ErrInvalidIssuer
	}
	if target.Scheme == "https" || (target.Scheme == "http" && isLoopback) {
		return nil
	}
	return ErrInvalidIssuer
}

// AuthCodeURL returns the provider's page on which the user signs in. A user who is still signed
// in there is sent back without seeing it. The login hint keeps providers from asking which of
// several signed-in users to take; it can be empty.
func (qq *OIDCClient) AuthCodeURL(
	ctx context.Context,
	connection *entmain.SSOConnection,
	redirectURL string,
	attempt *SignInAttempt,
	loginHint string,
) (string, error) {
	provider, err := qq.provider(oidc.ClientContext(ctx, qq.httpClient), connection)
	if err != nil {
		return "", err
	}
	options := []oauth2.AuthCodeOption{
		oidc.Nonce(attempt.Nonce),
		oauth2.S256ChallengeOption(attempt.PKCEVerifier),
	}
	if loginHint != "" {
		options = append(options, oauth2.SetAuthURLParam("login_hint", loginHint))
	}
	authCodeURL := qq.oauth2Config(connection, provider, redirectURL).AuthCodeURL(
		attempt.State,
		options...,
	)
	target, err := url.Parse(authCodeURL)
	if err != nil {
		log.Println(err)
		return "", ErrProviderUnavailable
	}
	if err := qq.validateURL(target); err != nil {
		return "", ErrProviderUnavailable
	}
	return authCodeURL, nil
}

// Exchange redeems the code of a callback and returns the user the provider authenticated. It
// returns ErrProviderUnreachable only for failures that users cannot cause with the code they send.
func (qq *OIDCClient) Exchange(
	ctx context.Context,
	connection *entmain.SSOConnection,
	redirectURL string,
	code string,
	attempt *SignInAttempt,
) (*ProviderUser, error) {
	recorder := newOutageRecorder(qq.httpClient.Transport)
	ctx = oidc.ClientContext(ctx, &http.Client{
		Timeout:   qq.httpClient.Timeout,
		Transport: recorder,
	})
	provider, err := qq.provider(ctx, connection)
	if err != nil {
		return nil, err
	}

	token, err := qq.oauth2Config(connection, provider, redirectURL).Exchange(
		ctx,
		code,
		oauth2.VerifierOption(attempt.PKCEVerifier),
	)
	if err != nil {
		// The error can contain the provider's response, so only the error code is logged.
		var retrieveErr *oauth2.RetrieveError
		if errors.As(err, &retrieveErr) {
			log.Printf("sso token exchange failed connection_id=%d code=%.200q", connection.ID, retrieveErr.ErrorCode)
			return nil, ErrSignInRejected
		}
		log.Printf("sso token exchange failed connection_id=%d error=%T", connection.ID, err)
		if isUnreachable(err) {
			// Not ErrProviderUnreachable, which would let a disabled user postpone the session
			// check with a code that makes the provider drop the connection.
			return nil, ErrProviderUnavailable
		}
		return nil, ErrSignInRejected
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		log.Printf("sso response has no ID token connection_id=%d", connection.ID)
		return nil, ErrSignInRejected
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: connection.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		// The error can contain a whole response of the provider.
		log.Printf("sso ID token rejected connection_id=%d error=%.200q", connection.ID, err)
		if recorder.hasOutage.Load() {
			return nil, ErrProviderUnreachable
		}
		return nil, ErrSignInRejected
	}
	if idToken.Subject == "" ||
		subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(attempt.Nonce)) != 1 {
		log.Printf("sso ID token does not belong to the sign-in connection_id=%d", connection.ID)
		return nil, ErrSignInRejected
	}

	claims := new(idTokenClaims)
	if err := idToken.Claims(claims); err != nil {
		log.Printf("sso claims are not readable connection_id=%d error=%T", connection.ID, err)
		return nil, ErrSignInRejected
	}
	isEmailUnverified := claims.isEmailUnverified()
	email := claims.Email
	firstName, lastName := claims.names()
	if claims.isIncomplete() {
		userInfo, isComplete := qq.userInfoClaims(ctx, connection, provider, token, idToken.Subject)
		if email == "" {
			email = userInfo.Email
		}
		isEmailUnverified = isEmailUnverified || userInfo.isEmailUnverified() ||
			// The answer could have said that the email is not verified.
			(!isComplete && !claims.reportsEmailVerification())
		if firstName == "" && lastName == "" {
			firstName, lastName = userInfo.names()
		}
	}

	return &ProviderUser{
		Subject:           idToken.Subject,
		Email:             strings.TrimSpace(email),
		IsEmailUnverified: isEmailUnverified,
		FirstName:         firstName,
		LastName:          lastName,
		HostedDomain:      claims.HostedDomain,
	}, nil
}

// userInfoClaims loads the claims of providers that leave the email, its verification or the name
// out of the ID token. They are only needed to link or create an account, so a failure is not an
// error here. The bool is false if the provider has user info that could not be used.
func (qq *OIDCClient) userInfoClaims(
	ctx context.Context,
	connection *entmain.SSOConnection,
	provider *oidc.Provider,
	token *oauth2.Token,
	subject string,
) (*idTokenClaims, bool) {
	claims := new(idTokenClaims)
	if provider.UserInfoEndpoint() == "" {
		return claims, true
	}
	userInfo, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		log.Printf("sso user info failed connection_id=%d error=%T", connection.ID, err)
		return claims, false
	}
	// OpenID Connect Core 5.3.2 requires this check against token substitution.
	if userInfo.Subject != subject {
		log.Printf("sso user info belongs to another user connection_id=%d", connection.ID)
		return claims, false
	}
	if err := userInfo.Claims(claims); err != nil {
		log.Printf("sso user info is not readable connection_id=%d error=%T", connection.ID, err)
		return new(idTokenClaims), false
	}
	return claims, true
}

// provider loads the provider's configuration with the HTTP client of the context.
func (qq *OIDCClient) provider(
	ctx context.Context,
	connection *entmain.SSOConnection,
) (*oidc.Provider, error) {
	if err := qq.ValidateIssuer(connection.Issuer); err != nil {
		return nil, err
	}
	provider, err := oidc.NewProvider(ctx, connection.Issuer)
	if err != nil {
		log.Printf("sso discovery failed connection_id=%d error=%T", connection.ID, err)
		if isUnreachable(err) {
			return nil, ErrProviderUnreachable
		}
		return nil, ErrProviderUnavailable
	}
	return provider, nil
}

// isUnreachable reports whether the HTTP client got no usable answer. URLs that are not allowed
// are a wrong configuration.
func isUnreachable(err error) bool {
	var urlErr *url.Error
	return errors.As(err, &urlErr) && !errors.Is(err, ErrInvalidIssuer)
}

func (qq *OIDCClient) oauth2Config(
	connection *entmain.SSOConnection,
	provider *oidc.Provider,
	redirectURL string,
) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     connection.ClientID,
		ClientSecret: connection.ClientSecret.String(),
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}
}
