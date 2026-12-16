import { QueryClientProvider } from '@tanstack/react-query';
import { lazy } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router';

import { LoginPage } from '@/domains/auth/login-page';
import { queryClient } from '@/shared/api/query-client';
import { useUi } from '@/shared/state/ui';
import { TooltipProvider } from '@/shared/ui/tooltip';

import { useMode } from './mode';
import { AppShell } from './shell/app-shell';

// Pages load on first visit: the overview's chart library alone outweighs the shell.
const OverviewPage = lazy(() =>
  import('@/domains/overview/overview-page').then((m) => ({ default: m.OverviewPage })),
);
const UsersPage = lazy(() =>
  import('@/domains/users/users-page').then((m) => ({ default: m.UsersPage })),
);
const NodesPage = lazy(() =>
  import('@/domains/nodes/nodes-page').then((m) => ({ default: m.NodesPage })),
);
const GroupsPage = lazy(() =>
  import('@/domains/groups/groups-page').then((m) => ({ default: m.GroupsPage })),
);
const SettingsPage = lazy(() =>
  import('@/domains/groups/settings-page').then((m) => ({ default: m.SettingsPage })),
);

/** Groups only mean something with more than one server; a single server sends the page to its users. */
function FleetOnly({ children }: { children: React.ReactNode }) {
  return useMode() === 'fleet' ? children : <Navigate to="/users" replace />;
}

/** The signed-out state wins over the route: Login is the only thing rendered then. */
function Gate() {
  const signedIn = useUi((s) => s.signedIn);
  if (!signedIn) return <LoginPage />;
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<OverviewPage />} />
        <Route path="users" element={<UsersPage />} />
        <Route path="nodes" element={<NodesPage />} />
        <Route
          path="groups"
          element={
            <FleetOnly>
              <GroupsPage />
            </FleetOnly>
          }
        />
        <Route path="settings" element={<SettingsPage />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider delayDuration={300}>
        <BrowserRouter>
          <Gate />
        </BrowserRouter>
      </TooltipProvider>
    </QueryClientProvider>
  );
}
