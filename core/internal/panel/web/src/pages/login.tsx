import { ApiError } from '../api/client';
import { useLogin } from '../api/queries';
import { VeilMark } from '../components/veil-mark';
import './login.css';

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
  const login = useLogin();

  return (
    <main class="login">
      <form
        class="login-card"
        onSubmit={(event) => {
          event.preventDefault();
          const data = new FormData(event.currentTarget);
          login.mutate({ username: text(data, 'username'), password: text(data, 'password') });
        }}
      >
        <div class="login-brand">
          <VeilMark class="login-mark" />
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
