import { Link } from '@inertiajs/react';
import { TabLinks, moduleText, t } from '../../../web/ui-kit';
import type { Page } from './types';

/** The lists that share a page of the menu. */
export function PageLinks({ pages, current }: { pages: Page[]; current: string }) {
  return (
    <TabLinks
      label={t('core.records.lists')}
      linkComponent={Link}
      current={current}
      tabs={pages.map((page) => ({ id: page.path, label: moduleText(page.label), href: page.path, count: page.count }))}
    />
  );
}
