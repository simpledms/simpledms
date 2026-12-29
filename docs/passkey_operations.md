# Passkey Operations

## Canonical origin and RP setup

Configure these variables for each deployment:

- `SIMPLEDMS_PUBLIC_ORIGIN`
- `SIMPLEDMS_WEBAUTHN_RP_ID` (optional)
- `SIMPLEDMS_WEBAUTHN_RP_NAME` (optional)

Recommended setup:

- Use one canonical origin per region deployment.
- Keep RP IDs region-pinned (for example `app.simpledms.eu` and `app.simpledms.ch`).
- Keep `simpledms.app` as discovery/redirect entry point and not as WebAuthn realm.

If `SIMPLEDMS_WEBAUTHN_RP_ID` is empty, the RP ID is derived from the host in `SIMPLEDMS_PUBLIC_ORIGIN`.

## Passkey behavior overview

- The login page keeps email/password and adds `Sign in with passkey`.
- Accounts with passkey requirement cannot use password sign-in.
- Requirement is strictest-wins across active tenant memberships.
- Passkey registration is available only for authenticated sessions.
- Recovery uses one-time recovery codes and admin-assisted recovery.

## Admin-assisted recovery runbook

Goal: issue a new recovery-code set for a locked out user who has passkeys configured.

1. Verify the operator has `Admin` or `Supporter` role. Accounts of admins and supporters need an `Admin`.
   The operator needs their password or passkey at hand.
2. Verify account ownership and identity using your support process.
3. Open "Create backup codes" on the card "Backup codes for users". Admins find it in the system settings,
   supporters on their account page. Enter the email address of the user, and confirm with your password or
   passkey. If you signed in with SSO, you must have done so within the last 15 minutes. This ends all
   sessions of the user. The user can belong to any organization. Accounts that can only sign in with SSO
   or whose organization was deleted are refused. The codes are shown only once.
   For your own account, use "Regenerate backup codes" on your account page.
4. Communicate codes over an approved secure channel.
5. Ask the user to sign in with a recovery code, to register a new passkey with "Use a backup code instead"
   and a second code, and then to delete the lost passkey. The user also gets an email that new backup codes
   were created.
6. If the device was stolen, ask the user to revoke the WebDAV and MCP credentials that were on it. The
   recovery does not end them.

Audit signal:

- The server writes an audit log line:
  `admin assisted passkey recovery actor_account_id=<id> target_account_id=<id>`

## If the only admin lost the passkey and all backup codes

No other account can run the recovery for an admin. Remove the passkeys of the admin in the database, so
that the password works again:

1. Stop the server and make a copy of its data directory.
2. Run this with `sqlite3 main.sqlite3` and the email address of the admin:

   ```sql
   BEGIN;
   DELETE FROM passkey_credentials
   WHERE account_id = (SELECT id FROM accounts WHERE email = 'admin@example.com' AND deleted_at IS NULL);
   DELETE FROM sessions
   WHERE account_id = (SELECT id FROM accounts WHERE email = 'admin@example.com' AND deleted_at IS NULL);
   UPDATE accounts
   SET passkey_login_enabled = false, passkey_recovery_code_salt = '', passkey_recovery_code_hashes = '[]'
   WHERE email = 'admin@example.com' AND deleted_at IS NULL;
   COMMIT;
   ```
3. Start the server, sign in with the password and register a new passkey.

## Deployment checklist

- Set canonical origin and RP variables.
- Verify canonical host redirects are active for `/-/auth/*` and `/`.
- Verify passkey registration in account settings on the canonical host.
- Verify passkey sign-in and recovery code sign-in.
- Verify admin-assisted recovery with a test account.
