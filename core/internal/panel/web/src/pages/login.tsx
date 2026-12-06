import { useLocation } from 'preact-iso';

import { ApiError } from '../api/client';
import { useLogin } from '../api/queries';
import './login.css';

const LOGIN_PATH = '/login';

function text(data: FormData, name: string): string {
  const value = data.get(name);
  return typeof value === 'string' ? value : '';
}

function errorText(error: Error): string {
  return error instanceof ApiError && error.status === 401
    ? 'Wrong username or password'
    : error.message;
}

export function Login() {
  const { path, route } = useLocation();
  const login = useLogin();

  return (
    <main class="login">
      <form
        class="login-card"
        onSubmit={(event) => {
          event.preventDefault();
          const data = new FormData(event.currentTarget);
          login.mutate(
            { username: text(data, 'username'), password: text(data, 'password') },
            // An expired session returns to the page it interrupted; only a direct visit to /login moves on.
            { onSuccess: () => path === LOGIN_PATH && route('/') },
          );
        }}
      >
        <div class="login-brand">
          <svg class="login-mark" viewBox="4 6 40 38.4" aria-hidden="true">
            <path
              fill="currentColor"
              d="M17.32 36.4 14.83 30H36.17L33.68 36.4ZM18.93 44.4 16.44 38H31.56L29.07 44.4ZM44 6 41.51 12.4H30.6L33 6ZM4 6H15L17.4 12.4H6.49ZM42.89 14 40.4 20.4H29.6L32 14ZM11.6 20.4 9.11 14H20L22.4 20.4ZM36.78 22 34.29 28.4H23.6L26 22ZM11.71 28.4 9.22 22H20L22.4 28.4Z"
            />
          </svg>
          Veil
        </div>
        <h1 class="login-title">Sign in</h1>
        <label class="field">
          <span class="field-label">Username</span>
          <input class="input" name="username" autocomplete="username" autoFocus required />
        </label>
        <label class="field">
          <span class="field-label">Password</span>
          <input
            class="input"
            name="password"
            type="password"
            autocomplete="current-password"
            required
          />
        </label>
        {login.error && (
          <p class="login-error" role="alert">
            {errorText(login.error)}
          </p>
        )}
        <button class="btn primary login-submit" type="submit" disabled={login.isPending}>
          {login.isPending ? 'Signing in' : 'Sign in'}
        </button>
      </form>
    </main>
  );
}
