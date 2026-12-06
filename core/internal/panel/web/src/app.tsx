import { QueryClientProvider } from '@tanstack/preact-query';
import { LocationProvider, Route, Router } from 'preact-iso';

import { queryClient } from './query-client';
import { Login } from './pages/login';
import { Nodes } from './pages/nodes';
import { Users } from './pages/users';
import { useUi } from './state/ui';

/** The signed-out state wins over the route: every path shows the sign-in page. */
function Routes() {
  const signedIn = useUi((s) => s.signedIn);
  if (!signedIn) {
    return <Login />;
  }
  return (
    <Router>
      <Route path="/" component={Users} />
      <Route path="/users" component={Users} />
      <Route path="/nodes" component={Nodes} />
      <Route path="/login" component={Login} />
    </Router>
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
