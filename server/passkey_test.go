package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
)

const (
	passkeyTestRPID   = "dms.example.com"
	passkeyTestOrigin = "https://" + passkeyTestRPID
)

// passkeyTestDevice is a browser on a device that stores one passkey.
type passkeyTestDevice struct {
	*ssoTestBrowser
	key          *ecdsa.PrivateKey
	credentialID protocol.URLEncodedBase64
	userHandle   protocol.URLEncodedBase64
	origin       string
	userFlags    protocol.AuthenticatorFlags
}

// passkeyTestCeremony is what the browser needs from the response of a begin command.
type passkeyTestCeremony struct {
	ChallengeID string `json:"challengeId"`
	Options     struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			User      struct {
				ID protocol.URLEncodedBase64 `json:"id"`
			} `json:"user"`
			ExcludeCredentials []struct {
				ID protocol.URLEncodedBase64 `json:"id"`
			} `json:"excludeCredentials"`
		} `json:"publicKey"`
	} `json:"options"`
}

func newPasskeyTestHarness(t *testing.T) *actionTestHarness {
	t.Helper()
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", passkeyTestOrigin)
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_ID", "")
	return newActionTestHarness(t)
}

func newPasskeyTestDevice(t *testing.T, harness *actionTestHarness) *passkeyTestDevice {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &passkeyTestDevice{
		ssoTestBrowser: newSSOTestBrowser(t, harness),
		key:            key,
		credentialID:   []byte(rand.Text()),
		origin:         passkeyTestOrigin,
		userFlags:      protocol.FlagUserPresent | protocol.FlagUserVerified,
	}
}

func (qq *passkeyTestDevice) postJSON(endpoint string, body []byte) *httptest.ResponseRecorder {
	qq.t.Helper()
	req := httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HX-Request", "true")
	return qq.do(req)
}

func (qq *passkeyTestDevice) begin(endpoint string) passkeyTestCeremony {
	qq.t.Helper()
	rr := qq.postJSON(endpoint, nil)
	requireSSOStatus(qq.t, rr, http.StatusOK)
	return qq.ceremony(rr)
}

func (qq *passkeyTestDevice) ceremony(rr *httptest.ResponseRecorder) passkeyTestCeremony {
	qq.t.Helper()
	var ceremony passkeyTestCeremony
	if err := json.Unmarshal(rr.Body.Bytes(), &ceremony); err != nil {
		qq.t.Fatal(err)
	}
	return ceremony
}

func (qq *passkeyTestDevice) clientData(ceremonyType string, ceremony passkeyTestCeremony) []byte {
	qq.t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":        ceremonyType,
		"challenge":   ceremony.Options.PublicKey.Challenge,
		"origin":      qq.origin,
		"crossOrigin": false,
	})
	if err != nil {
		qq.t.Fatal(err)
	}
	return clientData
}

func (qq *passkeyTestDevice) authenticatorData(
	flags protocol.AuthenticatorFlags,
	credentialData []byte,
) []byte {
	rpIDHash := sha256.Sum256([]byte(passkeyTestRPID))
	// Devices that synchronize passkeys leave the signature counter at 0.
	return slices.Concat(rpIDHash[:], []byte{byte(flags)}, make([]byte, 4), credentialData)
}

func (qq *passkeyTestDevice) cbor(value any) []byte {
	qq.t.Helper()
	data, err := webauthncbor.Marshal(value)
	if err != nil {
		qq.t.Fatal(err)
	}
	return data
}

func (qq *passkeyTestDevice) finishBody(
	ceremony passkeyTestCeremony,
	response map[string]protocol.URLEncodedBase64,
) []byte {
	qq.t.Helper()
	body, err := json.Marshal(map[string]any{
		"challengeId": ceremony.ChallengeID,
		"credential": map[string]any{
			"id":       qq.credentialID,
			"rawId":    qq.credentialID,
			"type":     "public-key",
			"response": response,
		},
	})
	if err != nil {
		qq.t.Fatal(err)
	}
	return body
}

// register creates the passkey for the signed-in account.
func (qq *passkeyTestDevice) register() *httptest.ResponseRecorder {
	qq.t.Helper()
	return qq.finishRegistration(qq.beginRegistration(identityTestPassword))
}

func (qq *passkeyTestDevice) beginRegistration(identityConfirmation string) passkeyTestCeremony {
	qq.t.Helper()
	rr := qq.requestRegistration(identityConfirmation)
	requireSSOStatus(qq.t, rr, http.StatusOK)
	return qq.ceremony(rr)
}

func (qq *passkeyTestDevice) requestRegistration(identityConfirmation string) *httptest.ResponseRecorder {
	qq.t.Helper()
	body, err := json.Marshal(map[string]string{"identityConfirmation": identityConfirmation})
	if err != nil {
		qq.t.Fatal(err)
	}
	return qq.postJSON(qq.harness.actions.Auth.PasskeyRegisterBeginCmd.Endpoint(), body)
}

// identityConfirmation returns the signed response that confirms one request.
func (qq *passkeyTestDevice) identityConfirmation() string {
	qq.t.Helper()
	return "passkey:" + string(qq.signInBody())
}

func (qq *passkeyTestDevice) publicKey() []byte {
	qq.t.Helper()
	publicKey, err := qq.key.PublicKey.Bytes()
	if err != nil {
		qq.t.Fatal(err)
	}
	return qq.cbor(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{
			KeyType:   int64(webauthncose.EllipticKey),
			Algorithm: int64(webauthncose.AlgES256),
		},
		Curve:  int64(webauthncose.P256),
		XCoord: publicKey[1:33],
		YCoord: publicKey[33:],
	})
}

func (qq *passkeyTestDevice) finishRegistration(ceremony passkeyTestCeremony) *httptest.ResponseRecorder {
	authActions := qq.harness.actions.Auth
	qq.userHandle = ceremony.Options.PublicKey.User.ID

	credentialData := make([]byte, 16) // The device does not tell its model.
	credentialData = binary.BigEndian.AppendUint16(credentialData, uint16(len(qq.credentialID)))
	credentialData = append(credentialData, qq.credentialID...)
	credentialData = append(credentialData, qq.publicKey()...)

	return qq.postJSON(
		authActions.PasskeyRegisterFinishCmd.Endpoint(),
		qq.finishBody(ceremony, map[string]protocol.URLEncodedBase64{
			"clientDataJSON": qq.clientData("webauthn.create", ceremony),
			"attestationObject": qq.cbor(map[string]any{
				"fmt":     "none",
				"attStmt": map[string]any{},
				"authData": qq.authenticatorData(
					qq.userFlags|protocol.FlagAttestedCredentialData,
					credentialData,
				),
			}),
		}),
	)
}

// signInBody starts a sign-in and returns the signed response that finishes it.
func (qq *passkeyTestDevice) signInBody() []byte {
	qq.t.Helper()
	ceremony := qq.begin(qq.harness.actions.Auth.PasskeySignInBeginCmd.Endpoint())
	clientData := qq.clientData("webauthn.get", ceremony)
	authenticatorData := qq.authenticatorData(qq.userFlags, nil)
	clientDataHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(slices.Concat(authenticatorData, clientDataHash[:]))
	signature, err := ecdsa.SignASN1(rand.Reader, qq.key, digest[:])
	if err != nil {
		qq.t.Fatal(err)
	}
	return qq.finishBody(ceremony, map[string]protocol.URLEncodedBase64{
		"clientDataJSON":    clientData,
		"authenticatorData": authenticatorData,
		"signature":         signature,
		"userHandle":        qq.userHandle,
	})
}

func TestPasskeyRegistrationIsBoundToItsSession(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, identityTestPassword)
	device := newPasskeyTestDevice(t, harness)
	device.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(t, harness, accountx.ID, time.Now())
	ceremony := device.beginRegistration(identityTestPassword)
	device.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(t, harness, accountx.ID, time.Now())
	requireSSOStatus(t, device.finishRegistration(ceremony), http.StatusBadRequest)
	if harness.mainDB.ReadWriteConn.PasskeyCredential.Query().ExistX(t.Context()) {
		t.Fatal("another session registered a passkey")
	}
}

// An authenticator keeps one passkey per account and overwrites it otherwise. The account would
// then list a passkey that no longer works.
func TestPasskeyRegistrationExcludesTheDevicesThatHaveOne(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)

	excluded := device.beginRegistration(device.identityConfirmation()).
		Options.PublicKey.ExcludeCredentials

	if len(excluded) != 1 || !bytes.Equal(excluded[0].ID, device.credentialID) {
		t.Fatalf("excluded credentials = %v, want the registered one", excluded)
	}
}

// passkey.js would follow a redirect to the sign-in page and take it for an answer.
func TestPasskeyScriptLearnsThatTheSessionExpired(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	device := newPasskeyTestDevice(t, harness)
	device.cookies[cookiex.SessionCookieName()] = "expired"
	req := httptest.NewRequest(
		http.MethodPost, harness.actions.Auth.PasskeyRegisterBeginCmd.Endpoint(), strings.NewReader("{}"),
	)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	rr := device.do(req)

	requireSSOStatus(t, rr, http.StatusUnauthorized)
	assertContains(t, rr.Body.String(), "Your session has expired.")
}

// A passkey proves who signs in, on which site, and that it happens now.
func TestPasskeySignInAcceptsOnlyAFreshVerifiedResponse(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)

	device.ssoTestBrowser = newSSOTestBrowser(t, harness)
	finishEndpoint := harness.actions.Auth.PasskeySignInFinishCmd.Endpoint()

	otherSite := *device
	otherSite.origin = passkeyTestOrigin + ".phishing.example"
	requireSSOStatus(t, device.postJSON(finishEndpoint, otherSite.signInBody()), http.StatusUnauthorized)

	unverified := *device
	unverified.userFlags = protocol.FlagUserPresent
	requireSSOStatus(t, device.postJSON(finishEndpoint, unverified.signInBody()), http.StatusUnauthorized)
	device.requireSignedOut()

	body := device.signInBody()
	requireSSOStatus(t, device.postJSON(finishEndpoint, body), http.StatusOK)
	if sessionx := device.session().OnlyX(t.Context()); sessionx.AccountID != accountx.ID {
		t.Fatalf("session belongs to account %d, want %d", sessionx.AccountID, accountx.ID)
	}

	device.ssoTestBrowser = newSSOTestBrowser(t, harness)
	requireSSOStatus(t, device.postJSON(finishEndpoint, body), http.StatusBadRequest)
	device.requireSignedOut()
}

// A stolen session must not survive the steps that secure an account, and the owner must notice
// changes made by somebody else.
func TestPasskeyChangesSignOutOtherSessionsAndMailTheOwner(t *testing.T) {
	command := func(endpoint func(*actionTestHarness) string) func(
		*passkeyTestDevice, string, *entmain.PasskeyCredential,
	) *httptest.ResponseRecorder {
		return func(
			device *passkeyTestDevice,
			proof string,
			nilablePasskey *entmain.PasskeyCredential,
		) *httptest.ResponseRecorder {
			form := url.Values{}
			if nilablePasskey != nil {
				form.Set("PasskeyID", nilablePasskey.PublicID.String())
			}
			return device.post(endpoint(device.harness), "/", confirmedFormWith(form, proof))
		}
	}
	register := func(
		device *passkeyTestDevice,
		proof string,
		_ *entmain.PasskeyCredential,
	) *httptest.ResponseRecorder {
		newDevice := newPasskeyTestDevice(device.t, device.harness)
		newDevice.ssoTestBrowser = device.ssoTestBrowser
		return newDevice.finishRegistration(newDevice.beginRegistration(proof))
	}

	for _, tc := range []struct {
		name         string
		passkeyCount int
		change       func(
			*passkeyTestDevice, string, *entmain.PasskeyCredential,
		) *httptest.ResponseRecorder
		wantMail string
	}{
		{
			name:     "first passkey replaces the password",
			change:   register,
			wantMail: "A passkey was added to your account.",
		},
		{
			name:         "another passkey replaces the backup codes",
			passkeyCount: 1,
			change:       register,
			wantMail:     "A passkey was added to your account.",
		},
		{
			name:         "delete a passkey",
			passkeyCount: 2,
			change: command(func(harness *actionTestHarness) string {
				return harness.actions.Auth.DeletePasskeyCmd.Endpoint()
			}),
			wantMail: "A passkey was deleted from your account.",
		},
		{
			name:         "remove all passkeys",
			passkeyCount: 2,
			change: command(func(harness *actionTestHarness) string {
				return harness.actions.Auth.ClearPasskeysCmd.Endpoint()
			}),
			wantMail: "All passkeys were deleted from your account.",
		},
		{
			name:         "regenerate backup codes",
			passkeyCount: 1,
			change: command(func(harness *actionTestHarness) string {
				return harness.actions.Auth.RegeneratePasskeyCodesCmd.Endpoint()
			}),
			wantMail: "New backup codes were created for your account.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newPasskeyTestHarness(t)
			accountx, _ := signUpAccount(t, harness, "passkey@example.com")
			setAccountPasswordForTest(t, harness, accountx.ID, identityTestPassword)
			device := newPasskeyTestDevice(t, harness)
			proof := identityTestPassword
			var nilablePasskey *entmain.PasskeyCredential
			if tc.passkeyCount > 0 {
				device = registeredPasskeyTestDevice(t, harness, accountx.ID)
				proof = device.identityConfirmation()
				harness.mainDB.ReadWriteConn.Mail.Delete().ExecX(t.Context())
			}
			for range tc.passkeyCount - 1 {
				nilablePasskey = createUnusablePasskeyForTest(t, harness, accountx.ID)
			}
			sessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)
			otherSessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)
			device.cookies[cookiex.SessionCookieName()] = sessionValue

			requireSSOStatus(t, tc.change(device, proof, nilablePasskey), http.StatusOK)

			if !initialPasswordSessionExists(harness, sessionValue) {
				t.Error("the session that made the change was signed out")
			}
			if initialPasswordSessionExists(harness, otherSessionValue) {
				t.Error("the other session is still signed in")
			}
			requireSignInMethodMail(t, harness, accountx, tc.wantMail)
		})
	}
}

// Whoever deletes the last passkey of an account without a password gets a new one by mail.
func TestDeletingTheLastPasskeyLeavesAWayToSignIn(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	enableMailsForTest(t, harness)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	passkeyID := harness.mainDB.ReadWriteConn.PasskeyCredential.Query().
		OnlyX(t.Context()).PublicID.String()
	authActions := harness.actions.Auth

	requireSSOStatus(t, device.post(
		authActions.DeletePasskeyCmd.Endpoint(), "/", confirmedFormWith(
			url.Values{"PasskeyID": {passkeyID}}, device.identityConfirmation(),
		),
	), http.StatusOK)
	visitor := newSSOTestBrowser(t, harness)
	requireSSOStatus(t, visitor.post(
		authActions.ResetPasswordCmd.Endpoint(), "/", url.Values{"Email": {"passkey@example.com"}},
	), http.StatusOK)
	accountx = harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID)
	resetMail := harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.ReceiverID(accountx.ID)).
		Order(mail.ByID(sql.OrderDesc())).
		FirstX(t.Context())
	for _, password := range regexp.MustCompile("[0-9A-Za-z_]{16}").FindAllString(resetMail.Body, -1) {
		if accountutil.PasswordHash(password, accountx.TemporaryPasswordSalt) != accountx.TemporaryPasswordHash {
			continue
		}
		requireSSOStatus(t, visitor.post(
			authActions.SignInCmd.Endpoint(), "/", url.Values{
				"Email": {"passkey@example.com"}, "Password": {password},
			},
		), http.StatusOK)
		return
	}
	t.Fatal("no temporary password was mailed")
}

// Users whose temporary password expired cannot sign in again if nobody can send them a new one.
func TestInitialPasswordNeedsNoProofIfNothingElseWorks(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		areMailsSent             bool
		hasValidPassword         bool
		hasPasskey               bool
		isSSOSession             bool
		isResetRequestedByOthers bool
		wantFormStatus           int
		wantStatus               int
	}{
		{name: "nothing else works", wantFormStatus: http.StatusOK, wantStatus: http.StatusOK},
		{
			name:                     "nothing else works, reset requested",
			isResetRequestedByOthers: true,
			wantFormStatus:           http.StatusOK,
			wantStatus:               http.StatusOK,
		},
		{
			name:           "mails",
			areMailsSent:   true,
			wantFormStatus: http.StatusForbidden,
			wantStatus:     http.StatusForbidden,
		},
		{
			name:             "valid temporary password",
			hasValidPassword: true,
			wantFormStatus:   http.StatusOK,
			wantStatus:       http.StatusForbidden,
		},
		{
			name:           "passkey",
			hasPasskey:     true,
			wantFormStatus: http.StatusOK,
			wantStatus:     http.StatusForbidden,
		},
		{
			name:           "SSO",
			isSSOSession:   true,
			wantFormStatus: http.StatusForbidden,
			wantStatus:     http.StatusForbidden,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newActionTestHarness(t)
			if tc.areMailsSent {
				enableMailsForTest(t, harness)
			}
			accountx, tenantx := signUpAccount(t, harness, "admin@example.com")
			if tc.isSSOSession {
				tenantx.Update().SetPlan(plan.Pro).ExecX(t.Context())
			}
			update := harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
				SetPasskeyLoginEnabled(tc.hasPasskey)
			if !tc.hasValidPassword {
				update.SetTemporaryPasswordExpiresAt(time.Now().Add(-time.Hour))
			}
			update.ExecX(t.Context())
			browser := newSSOTestBrowser(t, harness)
			browser.cookies[cookiex.SessionCookieName()] = createSessionForTest(
				t, harness, accountx.ID, time.Now().Add(-8*24*time.Hour), tc.isSSOSession,
			)
			if tc.isResetRequestedByOthers {
				requireSSOStatus(t, newSSOTestBrowser(t, harness).post(
					harness.actions.Auth.ResetPasswordCmd.Endpoint(), "/", url.Values{
						"Email": {"admin@example.com"},
					},
				), http.StatusBadRequest)
			}
			requireSSOStatus(t, browser.post(
				harness.actions.Auth.SetInitialPasswordCmd.FormEndpoint(), "/", nil,
			), tc.wantFormStatus)
			requireSSOStatus(t, browser.post(
				harness.actions.Auth.SetInitialPasswordCmd.Endpoint(), "/", url.Values{
					"NewPassword":     {"new-password-123"},
					"ConfirmPassword": {"new-password-123"},
				},
			), tc.wantStatus)
		})
	}
}

// Everybody can ask for a reset. Without mails, nobody would get the new password, and the first
// admin of an installation could not sign in with the one from the configuration anymore.
func TestResetPasswordKeepsTheTemporaryPasswordWithoutMails(t *testing.T) {
	for _, areMailsSent := range []bool{false, true} {
		harness := newActionTestHarness(t)
		if areMailsSent {
			enableMailsForTest(t, harness)
		}
		accountx, _ := signUpAccount(t, harness, "admin@example.com")
		before := harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID)
		response := newSSOTestBrowser(t, harness).post(
			harness.actions.Auth.ResetPasswordCmd.Endpoint(), "/", url.Values{
				"Email": {"admin@example.com"},
			},
		)
		wantStatus, wantMessage := http.StatusOK, "an email with the next steps was sent"
		if !areMailsSent {
			wantStatus, wantMessage = http.StatusBadRequest, "this server does not send emails"
		}
		requireSSOStatus(t, response, wantStatus)
		if !strings.Contains(response.Body.String(), wantMessage) {
			t.Errorf("mails sent: %t, response does not say %q", areMailsSent, wantMessage)
		}
		after := harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID)
		isReplaced := after.TemporaryPasswordHash != before.TemporaryPasswordHash
		if isReplaced != areMailsSent {
			t.Errorf("mails sent: %t, temporary password replaced: %t", areMailsSent, isReplaced)
		}
	}
}

// Whoever lost their passkey and used the last backup code could not sign in again.
func TestAccountsWithoutBackupCodesNeedNoProof(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	authActions := harness.actions.Auth

	for _, tc := range []struct {
		name          string
		codeHashes    []string
		asksForProof  bool
		wantCmdStatus int
	}{
		{
			name:          "one code left",
			codeHashes:    []string{"hash"},
			asksForProof:  true,
			wantCmdStatus: http.StatusForbidden,
		},
		{name: "no code left", codeHashes: []string{}, wantCmdStatus: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
				SetPasskeyRecoveryCodeHashes(tc.codeHashes).
				ExecX(t.Context())
			for _, endpoint := range []string{
				authActions.PasskeyRegisterDialog.Endpoint(),
				authActions.RegeneratePasskeyCodesCmd.FormEndpoint(),
			} {
				dialog := device.post(endpoint, "/", nil)
				requireSSOStatus(t, dialog, http.StatusOK)
				if got := strings.Contains(dialog.Body.String(), "data-passkey-proof"); got != tc.asksForProof {
					t.Errorf("%s asks for a proof: %t", endpoint, got)
				}
			}
			requireSSOStatus(t, device.requestRegistration(""), tc.wantCmdStatus)
			requireSSOStatus(t, device.post(
				authActions.RegeneratePasskeyCodesCmd.Endpoint(), "/", nil,
			), tc.wantCmdStatus)
		})
	}
}

// registeredPasskeyTestDevice returns a device that is signed in and holds the only passkey of the
// account.
func registeredPasskeyTestDevice(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
) *passkeyTestDevice {
	t.Helper()
	setAccountPasswordForTest(t, harness, accountID, identityTestPassword)
	device := newPasskeyTestDevice(t, harness)
	device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, harness, accountID,
	)
	requireSSOStatus(t, device.register(), http.StatusOK)
	return device
}

// storedPasskeyTestDevice returns a device whose passkey the account got earlier. Registering one
// would sign out other sessions and send a mail.
func storedPasskeyTestDevice(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
) *passkeyTestDevice {
	t.Helper()
	device := newPasskeyTestDevice(t, harness)
	accounts := harness.mainDB.ReadWriteConn.Account
	device.userHandle = []byte(accounts.GetX(t.Context(), accountID).PublicID.String())
	credential, err := json.Marshal(webauthn.Credential{
		ID:              device.credentialID,
		PublicKey:       device.publicKey(),
		AttestationType: "none",
		Flags:           webauthn.CredentialFlags{UserPresent: true, UserVerified: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountID).
		SetCredentialID(device.credentialID).
		SetCredentialJSON(credential).
		SetName("Passkey").
		ExecX(t.Context())
	accounts.UpdateOneID(accountID).SetPasskeyLoginEnabled(true).ExecX(t.Context())
	return device
}

// createUnusablePasskeyForTest adds a passkey that no device holds.
func createUnusablePasskeyForTest(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
) *entmain.PasskeyCredential {
	t.Helper()
	return harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountID).
		SetCredentialID([]byte(rand.Text())).
		SetCredentialJSON([]byte("{}")).
		SetName("Other passkey").
		SaveX(t.Context())
}

func enableMailsForTest(t *testing.T, harness *actionTestHarness) {
	t.Helper()
	systemConfig := harness.infra.SystemConfig()
	data := harness.mainDB.ReadWriteConn.SystemConfig.Query().OnlyX(t.Context())
	data.MailerHost = "smtp.example.com"
	*systemConfig = *systemconfigmodel.NewSystemConfig(
		data,
		systemConfig.IsSaaSModeEnabled(),
		systemConfig.CommercialLicenseEnabled(),
		systemConfig.AllowInsecureCookies(),
		systemConfig.PublicOrigin(),
		systemConfig.WebAuthnRPID(),
		systemConfig.WebAuthnRPName(),
	)
}

func createSessionSignedInAt(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	signedInAt time.Time,
) string {
	t.Helper()
	return createSessionForTest(t, harness, accountID, signedInAt, false)
}

func createSessionForTest(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	signedInAt time.Time,
	isSSOSession bool,
) string {
	t.Helper()
	value := rand.Text()
	harness.mainDB.ReadWriteConn.Session.Create().
		SetValue(sessionmodel.HashValue(value)).
		SetAccountID(accountID).
		SetIsTemporarySession(false).
		SetIsSSOSession(isSSOSession).
		SetSSOCheckDueAt(time.Now().Add(time.Hour)).
		SetCreatedAt(signedInAt).
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetDeletableAt(time.Now().Add(time.Hour)).
		ExecX(t.Context())
	return value
}

func requireSignInMethodMail(
	t *testing.T,
	harness *actionTestHarness,
	accountx *entmain.Account,
	wantText string,
) {
	t.Helper()
	mails := harness.mainDB.ReadWriteConn.Mail.Query().
		Where(
			mail.HasReceiverWith(account.ID(accountx.ID)),
			mail.Subject("Sign-in method changed"),
		).
		AllX(t.Context())
	if len(mails) != 1 || !strings.Contains(mails[0].Body, wantText) {
		t.Errorf("expected one mail with %q, got %d: %v", wantText, len(mails), mails)
	}
}

// Each request costs a signature check, and the challenge of a failed one can be used again.
func TestPasskeyFinishCmdsLimitRequestsPerClient(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	signedIn := newPasskeyTestDevice(t, harness)
	signedIn.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, harness, accountx.ID,
	)

	for _, tc := range []struct {
		name     string
		device   *passkeyTestDevice
		endpoint string
	}{
		{
			name:     "sign-in",
			device:   newPasskeyTestDevice(t, harness),
			endpoint: harness.actions.Auth.PasskeySignInFinishCmd.Endpoint(),
		},
		{
			name:     "registration",
			device:   signedIn,
			endpoint: harness.actions.Auth.PasskeyRegisterFinishCmd.Endpoint(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.device.finishBody(passkeyTestCeremony{ChallengeID: "unknown"}, nil)
			for attempt := range 40 {
				if rr := tc.device.postJSON(tc.endpoint, body); rr.Code == http.StatusTooManyRequests {
					t.Fatalf("attempt %d was refused", attempt+1)
				}
			}
			requireSSOStatus(t, tc.device.postJSON(tc.endpoint, body), http.StatusTooManyRequests)

			req := httptest.NewRequest(http.MethodPost, tc.endpoint, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = "198.51.100.7:1234"
			if rr := tc.device.do(req); rr.Code == http.StatusTooManyRequests {
				t.Fatal("another client was refused")
			}
		})
	}
}

// The recovery signs the user out, so it must not start if the backup codes would be refused.
func TestAdminPasskeyRecoveryCmdRefusesAccountsThatCannotUseBackupCodes(t *testing.T) {
	const email = "target@example.com"
	requireRefused := func(t *testing.T, harness *actionTestHarness) {
		t.Helper()
		accounts := harness.mainDB.ReadWriteConn.Account
		target := accounts.Query().Where(account.Email(entx.NewCIText(email))).OnlyX(t.Context())
		harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
			SetAccountID(target.ID).
			SetCredentialID([]byte(rand.Text())).
			SetCredentialJSON([]byte("{}")).
			SetName("Lost").
			ExecX(t.Context())
		accounts.UpdateOneID(target.ID).SetPasskeyLoginEnabled(true).ExecX(t.Context())
		targetSession := createSessionForAccountForRulesTest(t, harness, target.ID)
		createAccountWithRole(t, harness.mainDB, "admin@example.com", "supersecret", mainrole.Admin)
		admin := newSSOTestBrowser(t, harness)
		admin.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
			t, harness, accounts.Query().Where(account.RoleEQ(mainrole.Admin)).OnlyIDX(t.Context()),
		)

		rr := admin.post(
			harness.actions.Auth.AdminPasskeyRecoveryCmd.Endpoint(),
			"/",
			confirmedForm(url.Values{"Email": {email}}),
		)

		requireSSOStatus(t, rr, http.StatusConflict)
		if codes := accounts.GetX(t.Context(), target.ID).PasskeyRecoveryCodeHashes; len(codes) > 0 {
			t.Errorf("target has %d new backup codes", len(codes))
		}
		if !initialPasswordSessionExists(harness, targetSession) {
			t.Error("target was signed out")
		}
	}

	t.Run("SSO required", func(t *testing.T) {
		harness := newSSOTestHarness(t)
		organization := newSSOTestOrganization(t, harness, "owner@example.com")
		organization.connect()
		organization.test()
		organization.invite(email, tenantrole.User)
		requireRefused(t, harness)
	})
	t.Run("organization deleted", func(t *testing.T) {
		harness := newPasskeyTestHarness(t)
		_, tenantx := signUpAccount(t, harness, email)
		harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).SetDeletedAt(time.Now()).ExecX(t.Context())
		requireRefused(t, harness)
	})
}

// Backup codes sign in as the account. A supporter must not become an admin with them.
func TestAdminPasskeyRecoveryCmdKeepsSupportersFromAdminAccounts(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	supporter, _ := signUpAccount(t, harness, "supporter@example.com")
	setAccountPasswordForTest(t, harness, supporter.ID, identityTestPassword)
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(supporter.ID).
		SetRole(mainrole.Supporter).
		ExecX(t.Context())
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, harness, supporter.ID,
	)

	for _, tc := range []struct {
		role       mainrole.MainRole
		wantStatus int
	}{
		{role: mainrole.User, wantStatus: http.StatusOK},
		{role: mainrole.Supporter, wantStatus: http.StatusForbidden},
		{role: mainrole.Admin, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.role.String(), func(t *testing.T) {
			email := strings.ToLower(tc.role.String()) + "-target@example.com"
			target, _ := signUpAccount(t, harness, email)
			harness.mainDB.ReadWriteConn.Account.UpdateOneID(target.ID).SetRole(tc.role).ExecX(t.Context())
			harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
				SetAccountID(target.ID).
				SetCredentialID([]byte(rand.Text())).
				SetCredentialJSON([]byte("{}")).
				SetName("Passkey").
				ExecX(t.Context())
			targetSession := createSessionForAccountForRulesTest(t, harness, target.ID)

			rr := browser.post(
				harness.actions.Auth.AdminPasskeyRecoveryCmd.Endpoint(),
				"/",
				confirmedForm(url.Values{"Email": {email}}),
			)

			requireSSOStatus(t, rr, tc.wantStatus)
			codes := harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), target.ID).
				PasskeyRecoveryCodeHashes
			if (len(codes) > 0) != (tc.wantStatus == http.StatusOK) {
				t.Errorf("target has %d new backup codes", len(codes))
			}
			isSignedOut := !initialPasswordSessionExists(harness, targetSession)
			if isSignedOut != (tc.wantStatus == http.StatusOK) {
				t.Errorf("target is signed out = %v", isSignedOut)
			}
			if tc.wantStatus == http.StatusOK {
				requireSignInMethodMail(
					t, harness, target, "New backup codes were created for your account.",
				)
			}
		})
	}
}
