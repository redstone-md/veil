import { QueryClientProvider } from '@tanstack/react-query';
import { lazy } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router';

import { useMe } from '@/domains/access/api';
import { LoginPage } from '@/domains/auth/login-page';
import { queryClient } from '@/shared/api/query-client';
import type { Permission } from '@/shared/api/types';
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

const AdminsPage = lazy(() =>
  import('@/domains/access/admins-page').then((m) => ({ default: m.AdminsPage })),
);
const TokensPage = lazy(() =>
  import('@/domains/access/tokens-page').then((m) => ({ default: m.TokensPage })),
);
const AuditPage = lazy(() =>
  import('@/domains/audit/audit-page').then((m) => ({ default: m.AuditPage })),
);
const ProfilesPage = lazy(() =>
  import('@/domains/nodes/profiles/profiles-page').then((m) => ({ default: m.ProfilesPage })),
);
const NotificationsPage = lazy(() =>
  import('@/domains/notifications/notifications-page').then((m) => ({
    default: m.NotificationsPage,
  })),
);
const WorkspacesPage = lazy(() =>
  import('@/domains/workspaces/workspaces-page').then((m) => ({ default: m.WorkspacesPage })),
);
const RolesPage = lazy(() =>
  import('@/domains/access/roles-page').then((m) => ({ default: m.RolesPage })),
);

/** A page the admin's role cannot use sends them home; nothing shows until the role is known. */
function Allowed({ perm, children }: { perm: Permission; children: React.ReactNode }) {
  const me = useMe();
  if (!me.data) return null;
  return me.data.permissions.includes(perm) ? children : <Navigate to="/" replace />;
}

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
        <Route
          path="node-profiles"
          element={
            <FleetOnly>
              <ProfilesPage />
            </FleetOnly>
          }
        />
        <Route path="settings" element={<SettingsPage />} />
        <Route
          path="notifications"
          element={
            <Allowed perm="notifications:manage">
              <NotificationsPage />
            </Allowed>
          }
        />
        <Route
          path="admins"
          element={
            <Allowed perm="admins:manage">
              <AdminsPage />
            </Allowed>
          }
        />
        <Route
          path="api-tokens"
          element={
            <Allowed perm="tokens:manage">
              <TokensPage />
            </Allowed>
          }
        />
        <Route
          path="audit"
          element={
            <Allowed perm="audit:read">
              <AuditPage />
            </Allowed>
          }
        />
        <Route
          path="workspaces"
          element={
            <Allowed perm="workspaces:manage">
              <WorkspacesPage />
            </Allowed>
          }
        />
        <Route path="roles" element={<RolesPage />} />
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
