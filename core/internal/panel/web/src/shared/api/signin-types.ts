// Sign-in methods (core/internal/panel: login.go, mfa_login.go, totp_api.go,
// passkeys_api.go, oidc_api.go, signin_settings_api.go; ADR-0010).

import type { Role } from './access-types';

/** What POST /api/login answers when the password alone does not finish the sign-in. */
export type LoginAnswer =
  | undefined
  | { next: '2fa'; totp: boolean; passkey: boolean }
  | { next: 'enroll' };

/** The public GET /api/auth/methods: which sign-in buttons the login page shows. */
export type SignInMethods = {
  password: boolean;
  passkey: boolean;
  oidc: { name: string } | null;
};

/** A WebAuthn ceremony: its server-side handle and the options for the browser. */
export type Ceremony = { ceremony: string; options: { publicKey: unknown } };

export type Passkey = { id: string; name: string; created_at: number; last_used?: number };

/** An account at the OIDC provider linked to the admin. */
export type Identity = {
  id: string;
  issuer: string;
  email: string;
  created_at: number;
  last_login?: number;
};

/** GET /api/me/2fa: the signed-in admin's own sign-in methods. */
export type MySignIn = {
  totp: boolean;
  recovery_codes_left: number;
  passkeys: Passkey[];
  identities: Identity[];
  /** The panel requires a second factor of every admin who signs in with a password. */
  required: boolean;
  passkeys_available: boolean;
  /** The provider's button label when OIDC sign-in is on. */
  oidc_name?: string;
};

/** A new authenticator app secret; the QR code is a base64 PNG. */
export type TotpSetup = { secret: string; uri: string; qr_png: string };

export type RecoveryCodes = { recovery_codes: string[] };

/** A provider group mapped to a panel-wide role, or to a role in one workspace. */
export type OidcRoleMap = { group: string; role: Role; workspace?: string };

export type OidcSettings = {
  enabled: boolean;
  name: string;
  issuer: string;
  client_id: string;
  /** Write-only: an empty value keeps the stored secret. */
  client_secret?: string;
  has_client_secret: boolean;
  scopes: string[];
  username_claim: string;
  allowed_domains: string[];
  groups_claim: string;
  role_map: OidcRoleMap[];
  auto_create: boolean;
};

/** GET and PUT /api/auth/settings, owners only. */
export type SignInSettings = {
  require_2fa: boolean;
  password_login: boolean;
  oidc: OidcSettings;
  /** Read-only: where the console is served and the callback the provider must allow. */
  console_url: string;
  redirect_url: string;
  passkeys_available: boolean;
};
