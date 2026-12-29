import '../../../web/ui-kit/tokens.css';
import type { ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { ClientPortalShell, Notice, t, type PortalClient } from '../../../web/ui-kit';
import { PORTAL, PORTAL_ACCOUNT, PORTAL_BRAND } from '../portal/look';
import type { Theme } from '../theme';

/** What every page of the portal has. Nothing else of the agency goes there: handlers/portal.Shared. */
export interface PortalProps {
  /** Without a symbol, logo is empty. */
  agency: { name: string; logo: string };
  /** In a preview, the name is that of the contact, or empty for someone who sees every area. */
  user: { name: string; email: string; timeZone: string; theme: Theme; hasSecondFactor: boolean };
  portal: { client: string; others: PortalClient[]; areas: string[]; preview: boolean };
  status?: string | null;
  [key: string]: unknown;
}

/** The Client Portal Shell with whoever is signed in and the pages that they may open. */
export function PortalLayout({ children }: { children: ReactNode }) {
  const { props, url } = usePage<PortalProps>();
  const { agency, user, portal, status } = props;
  const path = url.split('?')[0];
  const pages = [
    { href: PORTAL, label: t('core.nav.home') },
    ...(portal.areas.includes('brand') ? [{ href: PORTAL_BRAND, label: t('core.client_brand.tab') }] : []),
  ];

  return (
    <ClientPortalShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      homeHref={PORTAL}
      linkComponent={Link}
      navItems={pages.map((page) => ({ ...page, active: page.href === path }))}
      client={portal.client}
      others={portal.others}
      onSwitch={(client) => router.post('/portal/client', { client })}
      person={{
        name: user.name,
        onAccount: () => router.visit(PORTAL_ACCOUNT),
        onSignOut: () => router.post('/auth/portal/logout'),
      }}
      preview={portal.preview ? { onExit: () => router.post('/auth/portal/preview/exit') } : undefined}
    >
      {status && (
        <div className="mx-auto mb-6 max-w-2xl">
          <Notice tone="positive">{status}</Notice>
        </div>
      )}
      {children}
    </ClientPortalShell>
  );
}
