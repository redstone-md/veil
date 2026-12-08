import { QueryClientProvider } from '@tanstack/preact-query';
import { useEffect } from 'preact/hooks';
import { LocationProvider, Route, Router, useLocation } from 'preact-iso';

import { TopBar } from './components/top-bar';
import { Dialogs } from './dialogs/dialogs';
import { queryClient } from './query-client';
import { Groups } from './pages/groups';
import { Login } from './pages/login';
import { Nodes } from './pages/nodes';
import { Users } from './pages/users';
import { useUi } from './state/ui';

/** Moves the address bar home (replacing the entry); the Users route renders once it lands. */
function RedirectHome() {
  const { route } = useLocation();
  // Syncs the browser history, which lives outside React.
  useEffect(() => route('/', true), [route]);
  return null;
}

/**
 * The signed-out state wins over the route. Login is only ever mounted in the
 * signed-out branch, so a failed attempt never remounts it and loses the form.
 * Once signed in, the top bar stays mounted across tabs and /login and
 * unknown paths go home.
 */
function Routes() {
  const signedIn = useUi((s) => s.signedIn);
  const { path } = useLocation();
  // / and /users are the same page, so moving between them keeps it mounted.
  const page = path === '/' ? '/users' : path;
  if (!signedIn) {
    return <Login />;
  }
  return (
    <>
      <TopBar />
      <main class="page">
        {/* Keyed by page, so a new tab's page mounts afresh and fades in (top-bar.css). */}
        <div class="route" key={page}>
          <Router>
            <Route path="/" component={Users} />
            <Route path="/users" component={Users} />
            <Route path="/nodes" component={Nodes} />
            <Route path="/groups" component={Groups} />
            <Route path="/login" component={RedirectHome} />
            <Route default component={RedirectHome} />
          </Router>
        </div>
      </main>
      <Dialogs />
    </>
  );
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <LocationProvider>
        <Routes />
      </LocationProvider>
    </QueryClientProvider>
  );
}
