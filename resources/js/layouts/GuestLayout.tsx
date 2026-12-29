import '../../../web/ui-kit/tokens.css';
import type { ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import { GuestViewShell, Notice, currentLocale, t } from '../../../web/ui-kit';

/** What the pages of a link have. Nothing of a client is there before the code: handlers/portal.GuestShared. */
export interface GuestProps {
  agency: { name: string; logo: string };
  user: { timeZone: string };
  guest: { name: string; until: string } | null;
  status?: string | null;
  [key: string]: unknown;
}

/** The Guest View Shell, for who came by a link and a code. */
export function GuestLayout({ title, children }: { title: string; children: ReactNode }) {
  const { agency, user, guest, status } = usePage<GuestProps>().props;
  const until = (at: string) =>
    new Intl.DateTimeFormat(currentLocale(), {
      dateStyle: 'short',
      timeStyle: 'short',
      timeZone: user.timeZone,
    }).format(new Date(at));

  return (
    <GuestViewShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      scopeLabel={guest?.name ?? ''}
      expiresLabel={guest ? t('core.guest.until', { date: until(guest.until) }) : ''}
      pageTitle={title}
      wide
      onLeave={() => router.post('/g/leave')}
    >
      {status && <Notice tone="positive">{status}</Notice>}
      {children}
    </GuestViewShell>
  );
}
