// Package sso signs accounts in with the OpenID Connect provider of their owning organization,
// see docs/adrs/2026.12-organization_sso.md.
package sso

import (
	"errors"
	"fmt"
)

var (
	ErrLicenseRequired     = errors.New("a valid license is required to configure SSO")
	ErrInvalidIssuer       = errors.New("invalid issuer URL")
	ErrProviderUnavailable = errors.New("could not load the provider configuration")
	// ErrProviderUnreachable is an outage. An answer that is not valid is not one, because a
	// provider also rejects requests on purpose, for example after a realm was disabled.
	ErrProviderUnreachable = errors.New("could not reach the provider")
	ErrSignInRejected      = errors.New("the provider's sign-in response is not valid")
	// ErrNoAccount covers unknown emails and accounts owned by other organizations alike.
	ErrNoAccount = errors.New("no account of the organization matches the provider's user")
	// ErrUnknownEmail is the case of ErrNoAccount in which a user can be created.
	ErrUnknownEmail       = fmt.Errorf("no account has this email: %w", ErrNoAccount)
	ErrInvalidEmailDomain = errors.New("invalid email domain")
	// ErrAdminNotAllowed keeps the provider of one organization from signing in accounts that
	// manage all organizations of the hosted service.
	ErrAdminNotAllowed   = errors.New("admins of the hosted service cannot use SSO")
	ErrEmailUnverified   = errors.New("the provider reports the email as not verified")
	ErrAccountLinked     = errors.New("the account is linked to another user of the provider")
	ErrConnectionChanged = errors.New("the connection was changed during the sign-in")
	ErrNotVerified       = errors.New("the connection has not been tested yet")
	ErrNoFallback        = errors.New("the owner has no passkey")
	ErrNotConfigured     = errors.New("the organization has no connection")
	// ErrConfirmationOutdated pauses MCP and WebDAV credentials until the next SSO sign-in.
	ErrConfirmationOutdated = errors.New("the provider has not confirmed the user recently")
)
