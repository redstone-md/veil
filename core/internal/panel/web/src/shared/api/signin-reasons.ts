/**
 * The panel's words for the sign-in error codes: those the sign-in API
 * answers, and those an OIDC sign-in brings back in `?error=`.
 */
export const SIGN_IN_REASONS: [string, string][] = [
  ['password_login_disabled', 'Password sign-in is turned off. Use a passkey or single sign-on.'],
  ['reauth_required', 'Sign out and in again to change how you sign in.'],
  ['wrong_code', 'That code is wrong or was already used.'],
  ['sign_in_expired', 'The sign-in took too long. Enter your password again.'],
  ['totp_enabled', 'An authenticator app is already set up.'],
  ['totp_not_started', 'Start the authenticator app setup again.'],
  [
    'second_factor_required',
    'The panel requires two-step verification. Add another passkey or app first.',
  ],
  [
    'passkeys_unavailable',
    'Passkeys need the console on https:// with a domain name, or on localhost.',
  ],
  ['bad_passkey', 'That passkey was not accepted.'],
  ['bad_passkey_name', 'The passkey name needs 1 to 64 characters.'],
  ['too_many_passkeys', 'You have the most passkeys an account can hold. Remove one first.'],
  ['passkey_exists', 'That passkey is already added.'],
  ['oidc_unavailable', 'Single sign-on is off or the provider cannot be reached.'],
  [
    'no_owner_sign_in',
    'Password sign-in is off, and this would leave no owner a way in. Turn password sign-in on first.',
  ],
  [
    'bad_oidc',
    'The issuer must be an https:// URL, the client ID is required, and each group needs a role.',
  ],
  ['oidc_discovery_failed', 'The issuer URL does not answer as an OpenID Connect provider.'],
  [
    'no_alternative_sign_in',
    'An owner needs a passkey or a linked single sign-on account before password sign-in can be turned off.',
  ],
  ['enroll_first', 'Set up two-step verification for yourself before you require it.'],
  ['oidc_expired', 'The sign-in took too long. Try again.'],
  ['oidc_denied', 'The provider did not let you sign in.'],
  ['oidc_state', 'The sign-in did not start in this browser. Try again.'],
  ['oidc_exchange', 'The provider did not accept the sign-in. Check the client ID and secret.'],
  ['oidc_token', 'The provider answered with a token the panel cannot verify.'],
  ['oidc_nonce', 'The provider answered for another sign-in. Try again.'],
  ['oidc_domain', 'Your email address is not verified or not in an allowed domain.'],
  ['oidc_linked_elsewhere', 'That account is already linked to another admin.'],
  ['oidc_no_role', 'Your groups at the provider give no role in this panel.'],
  ['oidc_not_linked', 'That account is not linked to an admin. Link it from Account first.'],
  ['oidc_disabled', 'Sign-in is disabled for your admin account.'],
  ['oidc_bad_username', 'The provider gives a username the panel cannot use.'],
  ['oidc_username_taken', 'An admin with your username exists but is not linked to this account.'],
];
