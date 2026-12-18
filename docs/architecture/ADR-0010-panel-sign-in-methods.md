# ADR-0010: Panel sign-in: TOTP, passkeys and OIDC on top of passwords

**Status:** Accepted
**Date:** 2026-12-17
**Deciders:** Rxflex

## Context

Until now an admin signed in to the panel with a username and a
password (ADR-0006). A leaked or reused password gave full access to
whatever the admin's role allowed. Larger installs also want admins to
sign in through the identity provider they already run, and to remove
access there in one place.

A single-server install must keep its short setup: no new required
setting, and nothing changes until an admin turns a method on.

## Decision

### Methods

| Method | Library | Role |
|---|---|---|
| Password | bcrypt (as before) | first factor |
| TOTP (RFC 6238, 6 digits, 30 s, ±1 step) | `pquerna/otp` | second factor |
| Recovery codes (10, 80 bits each, one use) | — | second factor fallback |
| Passkey (WebAuthn) | `go-webauthn/webauthn`, `@simplewebauthn/browser` | second factor, or sign-in on its own |
| OpenID Connect (code flow, PKCE S256, state, nonce) | `coreos/go-oidc/v3`, `x/oauth2` | sign-in on its own |

Libraries do the cryptography and protocol checks; the panel only
stores, binds and audits. The TOTP secret and the OIDC client secret
are sealed with the panel secret (`seal.go`); recovery codes are stored
as SHA-256 hashes. The last accepted TOTP time step is stored per admin,
and a code is only accepted for a later step, so a code works once.

### Two-step sign-in

`POST /api/login` checks the password. An admin with a second factor
gets `200 {"next":"2fa","totp":…,"passkey":…}` and a `veil_mfa` cookie
(path `/api/auth/`, 5 minutes) instead of a session. `POST
/api/auth/2fa` with a TOTP or recovery code, or the passkey ceremony,
finishes it. Codes are guesses like passwords: they take the login pace
and the per-address limit, a limit per admin (from any address), and at
most 5 tries per step. The code that confirms a new TOTP secret is a
guess under the same limits.

Every multi-request step (the second factor, passkey ceremonies, the
OIDC round trip) is a row in `auth_challenges`: a random token, stored
hashed, its kind, the admin, the ceremony data and an expiry. Taking a
step deletes the row in the same statement (`DELETE … RETURNING`), so a
step is used once, a restart loses nothing, and any replica can finish
it (ADR-0008).

### Passkeys

The relying party is the console URL: `--ui-url` when set, else the UI
listener (`http://localhost:<port>` for loopback or all addresses), else
`--public-url`. Browsers allow WebAuthn only on `https://` with a domain
name or on `http://localhost`; elsewhere the panel answers
`passkeys_unavailable` and the console hides the buttons. A passkey made
on one console URL does not work on another.

An admin has up to 20 passkeys. Passwordless sign-in uses discoverable
credentials with user verification required; as a second factor, user
verification is preferred. A passkey whose signature counter goes
backwards may be a clone and is refused.

### Policy

Owners can require two-step verification. A password sign-in by an
admin without a factor then opens an *enrollment session*
(`admin_sessions.stage = 'enroll'`, 15 minutes) whose route rules allow
only `/api/me`, `/api/me/2fa`, adding a TOTP or a passkey, and sign-out;
adding a factor turns it into a full session with a new token. Turning
the policy on signs out every admin who has no factor. The owner who
turns it on must have a factor (`enroll_first`). The requirement is
panel-wide; per-workspace requirements are left out until asked for.

Adding or removing a factor, and linking an OIDC account, require a
sign-in within the last 15 minutes (`reauth_required`), so an unlocked
browser left open cannot quietly add an attacker's passkey. Removing
the last factor while the panel requires one is refused
(`second_factor_required`); turning TOTP off takes the password and a
current code.

### OIDC

Owners configure one provider under Settings → Sign-in: issuer, client
ID and secret, extra scopes, username claim (default
`preferred_username`), allowed email domains (the ID token must then carry
`email_verified: true`), a groups claim with rules mapping groups to a panel role or a
workspace role, and whether unknown accounts become admins
(off by default; new admins are viewers unless a rule matches).

The callback `/api/auth/oidc/callback` is public. It is a cross-site
GET, so the `veil_oidc` step cookie is `SameSite=Lax` and limited to
`/api/auth/oidc/`; the state in the URL must match the step that cookie
names, the nonce in the ID token must match the step, and the code is
exchanged with the PKCE verifier. The answer is a small page that moves
the browser on, because the `SameSite=Strict` session cookie set during
a cross-site redirect chain would not be sent on the next request.

An account signs in as the admin it is linked to (issuer + subject); an
admin links one from the Account page. Auto-create never attaches to an
existing admin with the same name; it creates the admin and links the
account in one transaction. With role rules, every sign-in sets
the admin's access from the groups and a sign-in that matches no rule is
refused; the last owner, and while password sign-in is off the last
owner with another way in, is never demoted this way. OIDC sessions are
full sessions: the provider is trusted to run its own second factor, and
the local two-step requirement applies to password sign-ins.

### Turning passwords off

Owners can turn password sign-in off only while some owner can sign in
another way: an owner with a passkey, or with a linked account at the
enabled provider (`no_alternative_sign_in`). While it is off, removing
an owner's last passkey or identity, resetting their factors, or
demoting, disabling or deleting an owner is refused in the same
transaction (`no_owner_sign_in`) if it would leave no enabled owner a
way in. A role from OIDC group rules that would do so is not applied.
Lost devices and a provider that stops working are what the break-glass
commands cover:

- `veil panel admin allow-password-login --db …` turns password sign-in
  back on;
- `veil panel admin reset-2fa --db … --username …` removes an admin's
  TOTP, recovery codes and passkeys and ends their sessions.

Both need access to the panel's database on the server, which already
means full control.

### API tokens

API tokens (ADR-0006) are not affected: they are scoped secrets for
scripts and do not take a second factor.

## Consequences

- Migration v15 (SQLite) / v4 (PostgreSQL) adds `admin_totp`,
  `admin_recovery_codes`, `admin_passkeys`, `admin_identities`,
  `auth_challenges`, a WebAuthn user handle per admin, and session
  stages.
- New audit actions: `auth.2fa_enabled`, `auth.2fa_disabled`,
  `auth.2fa_failed`, `auth.recovery_codes_renewed`,
  `auth.passkey_added`, `auth.passkey_removed`, `auth.oidc_login`,
  `auth.oidc_failed`, `auth.oidc_linked`, `auth.oidc_unlinked`,
  `auth.settings_update`, `admin.2fa_reset`; `auth.login` records the
  method used.
- Passkeys need the console on HTTPS with a domain name (or localhost
  through an SSH forward); a console reached by IP address keeps
  passwords and TOTP.
- The panel calls out to the OIDC provider (discovery, keys, token
  exchange) with a 10 second timeout; a provider outage blocks only OIDC
  sign-ins, and each of them waits for the provider at most until its
  own deadline rather than behind another one in flight.
