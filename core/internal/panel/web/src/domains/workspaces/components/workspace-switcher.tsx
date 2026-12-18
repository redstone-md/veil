import { useTranslation } from 'react-i18next';
import { useEffect } from 'react';

import { useWorkspaceFilter } from '@/shared/state/workspace';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { useSwitchWorkspace, useWorkspaceChrome } from '../api';

// Radix Select items cannot carry an empty value, so "all" stands in for "".
const ALL = 'all';

/**
 * The sidebar's workspace filter: All, or one workspace. Renders nothing
 * while the caller sees a single workspace, which is every small install
 * and every admin of one workspace.
 */
export function WorkspaceSwitcher() {
  const { shown, workspaces, current } = useWorkspaceChrome();
  const stored = useWorkspaceFilter((s) => s.workspace);
  const switchTo = useSwitchWorkspace();
  const { t } = useTranslation('workspaces');

  // A stored filter the caller can no longer see (a deleted workspace, or
  // another admin on this browser) would empty every list: drop it.
  useEffect(() => {
    if (stored !== current && workspaces.length > 0) switchTo(current);
  }, [stored, current, workspaces.length, switchTo]);

  if (!shown) return null;
  return (
    <Select value={current || ALL} onValueChange={(v) => switchTo(v === ALL ? '' : v)}>
      <SelectTrigger size="sm" aria-label={t('col.workspace')} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>{t('all')}</SelectItem>
        {workspaces.map((w) => (
          <SelectItem key={w.id} value={w.id}>
            {w.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
