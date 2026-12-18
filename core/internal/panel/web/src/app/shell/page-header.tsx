import { Plus, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';

import { useMode } from '@/domains/nodes/mode';
import { useCan } from '@/shared/api/me';
import { useUi } from '@/shared/state/ui';
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/shared/ui/breadcrumb';
import { Button } from '@/shared/ui/button';
import { Kbd, KbdGroup } from '@/shared/ui/kbd';
import { Separator } from '@/shared/ui/separator';
import { SidebarTrigger } from '@/shared/ui/sidebar';

import { locate, useNav } from '../nav';

/** The bar above every page: where you are, search, and the one action the panel is mostly used for. */
export function PageHeader() {
  const nav = useNav();
  const mode = useMode();
  const { pathname } = useLocation();
  const here = locate(nav, pathname);
  const open = useUi((s) => s.open);
  const can = useCan();
  const { t } = useTranslation('nav');
  const quickAdd = mode === 'fleet' ? can('nodes:write') : can('users:write');

  return (
    <header className="sticky top-0 z-10 flex h-14 shrink-0 items-center gap-3 border-b bg-background px-4 md:px-6">
      <SidebarTrigger className="-ml-1 md:hidden" />
      <Separator orientation="vertical" className="h-4 md:hidden" />
      <Breadcrumb>
        <BreadcrumbList>
          {here && (
            <BreadcrumbItem className="hidden sm:block">{here.category.label}</BreadcrumbItem>
          )}
          {here && <BreadcrumbSeparator className="hidden sm:block" />}
          <BreadcrumbItem>
            <BreadcrumbPage>{here?.link.label ?? t('panelName')}</BreadcrumbPage>
          </BreadcrumbItem>
        </BreadcrumbList>
      </Breadcrumb>
      <div className="ml-auto flex items-center gap-2">
        <Button
          variant="outline"
          className="hidden w-64 justify-start gap-2 text-muted-foreground md:flex"
          onClick={() => open('palette')}
        >
          <Search className="size-4" />
          {t('searchOrRun')}
          <KbdGroup className="ml-auto">
            <Kbd>⌘</Kbd>
            <Kbd>K</Kbd>
          </KbdGroup>
        </Button>
        <Button
          variant="outline"
          size="icon"
          className="md:hidden"
          aria-label={t('search')}
          onClick={() => open('palette')}
        >
          <Search className="size-4" />
        </Button>
        {quickAdd && (
          <Button onClick={() => open(mode === 'fleet' ? 'add-node' : 'add-user')}>
            <Plus className="size-4" />
            {mode === 'fleet' ? t('addNode') : t('addUser')}
          </Button>
        )}
      </div>
    </header>
  );
}
