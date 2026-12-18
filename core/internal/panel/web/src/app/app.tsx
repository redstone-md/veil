import { QueryClientProvider } from '@tanstack/react-query';
import { Fragment, lazy, type ReactNode, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router';

import { useMe } from '@/domains/access/api';
import { LoginPage } from '@/domains/auth/login-page';
import { queryClient } from '@/shared/api/query-client';
import type { Permission } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from '@/shared/ui/empty';
import { Toaster } from '@/shared/ui/sonner';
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
const AccountPage = lazy(() =>
  import('@/domains/account/account-page').then((m) => ({ default: m.AccountPage })),
);
const SignInSettingsPage = lazy(() =>
  import('@/domains/account/signin-settings-page').then((m) => ({ default: m.SignInSettingsPage })),
);
const EnrollPage = lazy(() =>
  import('@/domains/account/enroll-page').then((m) => ({ default: m.EnrollPage })),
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

/**
 * The signed-out state wins over the route: Login is the only thing rendered
 * then. A session that must first add a second factor sees only that page.
 */
function Gate() {
  const signedIn = useUi((s) => s.signedIn);
  if (!signedIn) return <LoginPage />;
  return <SignedIn />;
}

/** Shown when /api/me fails: without it the console knows neither the role nor the pages. */
function MeFailed({ error, retry }: { error: Error; retry: () => void }) {
  const { t } = useTranslation();
  return (
    <Empty className="m-6 border">
      <EmptyHeader>
        <EmptyTitle>{t('loadFailed')}</EmptyTitle>
        <EmptyDescription>{error.message}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent>
        <Button onClick={retry}>{t('retry')}</Button>
      </EmptyContent>
    </Empty>
  );
}

export function SignedIn() {
  const me = useMe();
  // The shell's requests would be refused while enrollment is pending, so wait for /api/me.
  if (me.isPending) return null;
  // A failed refetch keeps the answer it had, so only a console that never got one stops here.
  if (!me.data) return <MeFailed error={me.error} retry={() => void me.refetch()} />;
  if (me.data.enrollment_required) {
    return (
      <Suspense fallback={null}>
        <EnrollPage />
      </Suspense>
    );
  }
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
        <Route path="account" element={<AccountPage />} />
        <Route
          path="sign-in"
          element={
            <Allowed perm="owners:manage">
              <SignInSettingsPage />
            </Allowed>
          }
        />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

/**
 * Renders the tree again from scratch when the language changes, so text
 * worked out outside components (labels, formatted dates) follows it too.
 */
function LanguageBoundary({ children }: { children: ReactNode }) {
  const { i18n } = useTranslation();
  return <Fragment key={i18n.resolvedLanguage}>{children}</Fragment>;
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider delayDuration={300}>
        <LanguageBoundary>
          <BrowserRouter>
            <Gate />
          </BrowserRouter>
        </LanguageBoundary>
        {/* Above the gate: the login and enrollment pages toast too. */}
        <Toaster position="bottom-right" />
      </TooltipProvider>
    </QueryClientProvider>
  );
}
