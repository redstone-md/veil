import { type CSSProperties, Suspense } from 'react';
import { Outlet } from 'react-router';

import { AddNodeDialog } from '@/domains/nodes/add-node/add-node-dialog';
import { AddUserDialog } from '@/domains/users/add-user-dialog';
import { SidebarInset, SidebarProvider } from '@/shared/ui/sidebar';
import { Toaster } from '@/shared/ui/sonner';

import { CommandPalette } from '../palette/command-palette';
import { AppSidebar } from './app-sidebar';
import { PageHeader } from './page-header';

/** The signed-in frame: sidebar, header, the page, and the overlays any page can open. */
export function AppShell() {
  return (
    <SidebarProvider style={{ '--sidebar-width': '16rem' } as CSSProperties}>
      <AppSidebar />
      <SidebarInset>
        <PageHeader />
        <div className="flex min-h-0 flex-1 flex-col">
          {/* Header and sidebar stay put while a page's code arrives. */}
          <Suspense fallback={null}>
            <Outlet />
          </Suspense>
        </div>
      </SidebarInset>
      <CommandPalette />
      <AddUserDialog />
      <AddNodeDialog />
      <Toaster position="bottom-right" />
    </SidebarProvider>
  );
}
