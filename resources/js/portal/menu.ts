import { moduleText, t, type PortalNavItem } from '../../../web/ui-kit';
import { PORTAL, PORTAL_ACCESSES, PORTAL_BRAND, PORTAL_COMPANY } from './look';
import type { Works } from './works';

/** A group of the menu, before the page says which one is open. */
export interface MenuGroup {
  label: string;
  items: Omit<PortalNavItem, 'active'>[];
}

/**
 * The pages of the portal, in their groups (EM-115). What waits for the person is never inside a group, and a group
 * without pages is empty, which the shell leaves out.
 */
export function menuOf(works: Works[], areas: string[]): MenuGroup[] {
  const kinds = (group: Works['group']) =>
    works
      .filter((kind) => kind.group === group)
      .map(({ path, texts, waiting }) => ({ href: path, label: moduleText(`${texts}portal_title`), count: waiting }));
  const page = (href: string, label: string) => ({ href, label });

  return [
    { label: '', items: [page(PORTAL, t('core.nav.home'))] },
    ...kinds('answers').map((item) => ({ label: '', items: [item] })),
    { label: t('core.portal.group_work'), items: kinds('work') },
    { label: t('core.portal.group_money'), items: kinds('money') },
    {
      label: t('core.portal.group_company'),
      items: [
        ...(areas.includes('company') ? [page(PORTAL_COMPANY, t('core.company.title'))] : []),
        ...(areas.includes('brand') ? [page(PORTAL_BRAND, t('core.client_brand.tab'))] : []),
        ...(areas.includes('accesses') ? [page(PORTAL_ACCESSES, t('core.portal_accesses.title'))] : []),
      ],
    },
  ];
}
