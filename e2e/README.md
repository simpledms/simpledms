# E2E Tests (Playwright)

This repository contains browser end-to-end tests in `e2e/*.spec.ts`.

Current coverage includes auth flows, user/space management, browse/upload flows, search and filters, and owner permission checks.

## Run locally

```bash
npm run test:e2e
```

Tests run in parallel (25% of CPU cores, 2 on CI); override with `--workers=<n>`. Each test creates
its own uniquely named spaces and files. Tests record each Space with `rememberSpaceToCreate`
before they create it, and the global teardown deletes them by name after the run, also when a
test failed, so repeated runs don't fill the account. Spaces it cannot delete because the session expired stay recorded in
`e2e/.auth/created-spaces.jsonl` and are deleted after the next run. Tests tagged `@state` change the shared account or app
state, so they run in the `chromium-state` project, one at a time, after all other tests passed.
Running only that project (`--project=chromium-state`) also runs all other tests first; add
`--no-deps` to skip them.

For faster local runs against a dev-mode server, set `SIMPLEDMS_DEV_DISABLE_SQL_LOG=true` in
`.env`; otherwise every SQL query is logged.

Run with Playwright UI:

```bash
npm run test:e2e:ui
```

## Important

The user used for testing must have the `admin` role and have English as default language.

## Environment variables

- `E2E_BASE_URL`: Base URL for the app under test. Default: `https://localhost:7003`
- `E2E_LOGIN_EMAIL`: Login email used by the global setup and auth helpers. Default: `dev+admin@simpledms.app`
- `E2E_LOGIN_PASSWORD`: Login password used by the global setup and auth helpers. Passwords need at least 12 characters. Default: `123456789012`
- `E2E_ALLOW_STATE_MUTATION`: Set to `1` to run state-mutating tests (for example, successful password/passphrase updates). These tests can change the login password used by later runs. Default: not enabled

Example:

```bash
E2E_ALLOW_STATE_MUTATION=1 npm run test:e2e
```

## Native file sharing

```bash
npx playwright test e2e/native_share.spec.ts --project=chromium
```

This suite submits a real multipart browser navigation using the served manifest,
selects a newly created Space, and verifies the shared file appears in its Inbox.

Cross-site delivery with the production session cookie, and the redirect when the
cookie is missing, are tested on the server (`TestNativeShareAcceptsTheSessionCookieIssuedAtSignIn`
and `TestNativeShareAuthenticationAndCrossOriginProtection` in `server/`), because
Playwright cannot set the fetch metadata of an OS share navigation. The phone's OS
share sheet still needs a real-device check.

## Maintenance unlock

The maintenance suite uses its own Playwright configuration and does not run the normal sign-in
setup. Prepare an externally running, locked instance before starting it:

1. Sign in as an administrator and set a distinctive application passphrase from the System
   dashboard.
2. Stop SimpleDMS, then restart it so startup waits on the maintenance screen.
3. Run the dedicated suite with the same passphrase:

```bash
E2E_MAINTENANCE_PASSPHRASE='distinctive-test-passphrase' npm run test:e2e:maintenance
```

Set `E2E_BASE_URL` if the locked instance is not available at `https://localhost:7003`. The final
test submits the valid passphrase and unlocks the instance, so restart it before another run.

## CI

The suite runs locally at the release check. The workflow `.github/workflows/playwright_e2e.yml` runs
only when started by hand (`gh workflow run playwright_e2e.yml`) and needs no repository secrets.
See `docs/adrs/2026.12-full_tests_run_locally.md`.

## Fixtures

Test upload fixtures live in `e2e/fixtures/`.
