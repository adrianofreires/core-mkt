import '../../../web/ui-kit/tokens.css';
import type { ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { ClientPortalShell, Notice, type PortalClient } from '../../../web/ui-kit';
import { Loud, hasList, type Strip } from '../announcements/read';
import { PORTAL, PORTAL_ACCOUNT, PORTAL_ANNOUNCEMENTS } from '../portal/look';
import { menuOf } from '../portal/menu';
import { PortalBell } from '../portal/notices';
import type { Works } from '../portal/works';
import { usePresence } from '../push/push';
import type { Theme } from '../theme';

/** What every page of the portal has. Nothing else of the agency goes there: handlers/portal.Shared. */
export interface PortalProps {
  /** Without a symbol, logo is empty. */
  agency: { name: string; logo: string };
  /** In a preview, the name is that of the contact, or empty for someone who sees every area. Without a photo, and in
   *  every preview, photo is empty. */
  user: { name: string; photo: string; email: string; timeZone: string; theme: Theme; hasSecondFactor: boolean };
  portal: { client: string; logo: string; others: PortalClient[]; areas: string[]; works: Works[]; preview: boolean };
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

  return (
    <ClientPortalShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      homeHref={PORTAL}
      linkComponent={Link}
      nav={menuOf(portal.works, portal.areas).map(({ label, items }) => ({
        label,
        items: items.map((page) => ({
          ...page,
          active: page.href === path || (page.href !== PORTAL && path.startsWith(`${page.href}/`)),
        })),
      }))}
      client={portal.client}
      clientLogo={portal.logo}
      others={portal.others}
      onSwitch={(client) => router.post('/portal/client', { client })}
      bell={portal.preview ? undefined : <PortalBell />}
      person={{
        name: user.name,
        image: user.photo,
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
