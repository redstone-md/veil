import { LogOut, UserRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { NavLink as RouterLink, useLocation, useNavigate } from 'react-router';

import { roleName } from '@/domains/access/labels';
import { useLogout } from '@/domains/auth/api';
import { type Mode, useMode } from '@/domains/nodes/mode';
import { WorkspaceSwitcher } from '@/domains/workspaces/components/workspace-switcher';
import { useMe } from '@/shared/api/me';
import type { Me } from '@/shared/api/types';
import { useVersion } from '@/shared/api/version';
import { LanguageMenu } from '@/shared/components/language-menu';
import { VeilMark } from '@/shared/components/veil-mark';
import { i18n } from '@/shared/i18n';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
} from '@/shared/ui/sidebar';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';

import { locate, type NavCategory, useNav } from '../nav';

const TONE = { bad: 'text-destructive', warn: 'text-chart-3' } as const;

/** Under the panel's name: the admin's one workspace, else the mode. */
function subtitle(me: Me | undefined, mode: Mode): string {
  if (me?.workspace_admin && me.workspaces.length === 1) return me.workspaces[0]?.name ?? '';
  return mode === 'fleet' ? i18n.t('nav:mode.fleet') : i18n.t('nav:mode.single');
}

/** The panel-wide role, or the role in the admin's one workspace. */
function roleLabel(me: Me): string {
  if (me.role) return roleName(me.role);
  const only = me.workspaces.length === 1 ? me.workspaces[0]?.role : undefined;
  return only ? roleName(only) : i18n.t('nav:workspaceRoles');
}

/** The category icons; choosing one opens its first page. */
function Rail({ nav, active }: { nav: NavCategory[]; active?: string }) {
  const navigate = useNavigate();
  const { t } = useTranslation('nav');
  return (
    <nav
      aria-label={t('sections')}
      className="flex w-14 shrink-0 flex-col items-center gap-1 border-r py-3"
    >
      {nav.map((category) => {
        const Icon = category.icon;
        const on = category.id === active;
        return (
          <Tooltip key={category.id}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                aria-label={category.label}
                aria-current={on ? 'true' : undefined}
                onClick={() => navigate(category.links.find((l) => !l.quiet)?.to ?? '/')}
                className={cn('relative size-10', on && 'bg-accent text-accent-foreground')}
              >
                <Icon className="size-[18px]" />
                {category.alert && (
                  <span className="absolute top-2 right-2 size-1.5 rounded-full bg-destructive ring-2 ring-sidebar" />
                )}
              </Button>
            </TooltipTrigger>
            <TooltipContent side="right">{category.label}</TooltipContent>
          </Tooltip>
        );
      })}
    </nav>
  );
}

/** The pages of the open category. */
function Pages({ category, path }: { category: NavCategory; path: string }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-2 px-2 py-3">
      <h2 className="px-2 pt-1 text-sm font-semibold">{category.label}</h2>
      <SidebarMenu>
        {category.links
          .filter((link) => !link.quiet)
          .map((link) => (
            <SidebarMenuItem key={link.to}>
              <SidebarMenuButton
                asChild
                isActive={link.to === path}
                className="data-[active=true]:bg-accent data-[active=true]:text-accent-foreground data-[active=true]:shadow-[inset_2px_0_0_var(--primary)]"
              >
                <RouterLink to={link.to}>{link.label}</RouterLink>
              </SidebarMenuButton>
              {link.badge && (
                <SidebarMenuBadge
                  className={cn(
                    'font-mono tabular-nums',
                    link.tone && link.to !== path && TONE[link.tone],
                  )}
                >
                  {link.badge}
                </SidebarMenuBadge>
              )}
            </SidebarMenuItem>
          ))}
      </SidebarMenu>
    </div>
  );
}

/** Two columns between a fixed header and footer: section icons, then that section's pages. */
export function AppSidebar() {
  const nav = useNav();
  const mode = useMode();
  const { pathname } = useLocation();
  const here = locate(nav, pathname);
  const category = here?.category ?? nav[0];
  const version = useVersion().data?.version;
  const logout = useLogout();
  const me = useMe().data;
  const { t } = useTranslation('nav');

  return (
    <Sidebar collapsible="offcanvas">
      <SidebarHeader className="min-h-14 justify-center gap-2 border-b px-4 py-2">
        <div className="flex items-center gap-3">
          <VeilMark className="h-5 w-auto text-foreground" />
          <div className="grid leading-tight">
            <span className="text-sm font-semibold">{t('panelName')}</span>
            <span className="truncate text-xs text-muted-foreground">{subtitle(me, mode)}</span>
          </div>
        </div>
        <WorkspaceSwitcher />
      </SidebarHeader>
      <SidebarContent className="flex-row gap-0">
        <Rail nav={nav} active={category?.id} />
        {category && <Pages category={category} path={pathname} />}
      </SidebarContent>
      <SidebarFooter className="flex-row items-center gap-2 border-t px-4 py-3">
        <div className="grid min-w-0 flex-1 leading-tight">
          <span className="truncate font-mono text-sm">{me?.username ?? '…'}</span>
          <span className="truncate text-xs text-muted-foreground">
            {me ? roleLabel(me) : '…'} · <span className="font-mono">{version ?? '…'}</span>
          </span>
        </div>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon" aria-label={t('accountButton')} asChild>
              <RouterLink to="/account">
                <UserRound className="size-4" />
              </RouterLink>
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">{t('accountHint')}</TooltipContent>
        </Tooltip>
        <LanguageMenu />
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('signOut')}
          onClick={() => logout.mutate()}
        >
          <LogOut className="size-4" />
        </Button>
      </SidebarFooter>
    </Sidebar>
  );
}
