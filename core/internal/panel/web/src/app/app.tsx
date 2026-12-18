import { QueryClientProvider } from '@tanstack/react-query';
import { Fragment, lazy, type ReactNode, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router';

import { LoginPage } from '@/domains/auth/login-page';
import { useMe } from '@/shared/api/me';
import { queryClient } from '@/shared/api/query-client';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from '@/shared/ui/empty';
import { Toaster } from '@/shared/ui/sonner';
import { TooltipProvider } from '@/shared/ui/tooltip';

import { NotFoundPage } from './not-found-page';
import { opens, type PageRoute, permitted, ROUTES, useAccess } from './routes';
import { AppShell } from './shell/app-shell';

const EnrollPage = lazy(() =>
  import('@/domains/account/enroll-page').then((m) => ({ default: m.EnrollPage })),
);

/**
 * A page the admin's role cannot use sends them home, and a fleet page on a
 * single server to its users; nothing shows until the role is known.
 */
function Guarded({ route }: { route: PageRoute }) {
  const me = useMe();
  const access = useAccess();
  if (!me.data) return null;
  if (!permitted(route, access)) return <Navigate to="/" replace />;
  if (!opens(route, access)) return <Navigate to="/users" replace />;
  return <route.page />;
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
        {ROUTES.map((r) => (
          <Route key={r.path} path={r.path} element={<Guarded route={r} />} />
        ))}
        <Route path="*" element={<NotFoundPage />} />
      </Route>
      {/* Signing in swaps the login page for the console without leaving its path. */}
      <Route path="/login" element={<Navigate to="/" replace />} />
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
