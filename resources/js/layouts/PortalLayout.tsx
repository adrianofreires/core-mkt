import '../../../web/ui-kit/tokens.css';
import type { ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { ClientPortalShell, Notice, moduleText, t, type PortalClient } from '../../../web/ui-kit';
import { Loud, hasList, type Strip } from '../announcements/read';
import { PORTAL, PORTAL_ACCESSES, PORTAL_ACCOUNT, PORTAL_ANNOUNCEMENTS, PORTAL_BRAND } from '../portal/look';
import { PortalBell } from '../portal/notices';
import type { Works } from '../portal/works';
import { usePresence } from '../push/push';
import type { Theme } from '../theme';

/** What every page of the portal has. Nothing else of the agency goes there: handlers/portal.Shared. */
export interface PortalProps {
  /** Without a symbol, logo is empty. */
  agency: { name: string; logo: string };
  /** In a preview, the name is that of the contact, or empty for someone who sees every area. */
  user: { name: string; email: string; timeZone: string; theme: Theme; hasSecondFactor: boolean };
  portal: { client: string; others: PortalClient[]; areas: string[]; works: Works[]; preview: boolean };
  /** Another text each time that somebody enters. Absent in a preview. */
  entrance?: string;
  /** Notices that the person has not read, up to 10. */
  unread: number;
  /** What stands out for the person and they have not read. */
  announcement?: Strip | null;
  status?: string | null;
  [key: string]: unknown;
}

/** The Client Portal Shell with whoever is signed in and the pages that they may open. */
export function PortalLayout({ children }: { children: ReactNode }) {
  const { props, url } = usePage<PortalProps>();
  const { agency, user, portal, status } = props;
  const path = url.split('?')[0];
  usePresence(props.entrance);
  const pages = [
    { href: PORTAL, label: t('core.nav.home') },
    ...portal.works.map((kind) => ({ href: kind.path, label: moduleText(`${kind.texts}portal_title`) })),
    ...(portal.areas.includes('brand') ? [{ href: PORTAL_BRAND, label: t('core.client_brand.tab') }] : []),
    ...(portal.areas.includes('accesses') ? [{ href: PORTAL_ACCESSES, label: t('core.portal_accesses.title') }] : []),
  ];

  return (
    <ClientPortalShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      homeHref={PORTAL}
      linkComponent={Link}
      navItems={pages.map((page) => ({
        ...page,
        active: page.href === path || (page.href !== PORTAL && path.startsWith(`${page.href}/`)),
      }))}
      client={portal.client}
      others={portal.others}
      onSwitch={(client) => router.post('/portal/client', { client })}
      bell={portal.preview ? undefined : <PortalBell />}
      person={{
        name: user.name,
        onAccount: () => router.visit(PORTAL_ACCOUNT),
        onSignOut: () => router.post('/auth/portal/logout'),
      }}
      preview={portal.preview ? { onExit: () => router.post('/auth/portal/preview/exit') } : undefined}
    >
      {!hasList(path) && (
        <Loud
          one={props.announcement ?? null}
          base={PORTAL_ANNOUNCEMENTS}
          timeZone={user.timeZone}
          from={agency.name}
          looking={portal.preview}
        />
      )}
      {status && (
        <div className="mx-auto mb-6 max-w-2xl">
          <Notice tone="positive">{status}</Notice>
        </div>
      )}
      {children}
    </ClientPortalShell>
  );
}
