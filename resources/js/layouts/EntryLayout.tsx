import '../../../web/ui-kit/tokens.css';
import { useEffect, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import { AgencyMark, AppVersion, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from './AgencyLayout';

/** The frame of the pages that people see before they sign in. */
export function EntryLayout({ title, children }: { title: string; children: ReactNode }) {
  const { url, props } = usePage<SharedProps>();
  const { version, agency } = props;
  const { portal } = useEntry();

  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-4 bg-[var(--surface-canvas)] px-6 py-10 text-[var(--text-primary)]">
      <main className="w-full max-w-sm space-y-6 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-6 text-start">
        {agency && (
          <div className="flex min-w-0 items-center gap-2.5 text-sm font-semibold">
            <AgencyMark name={agency.name} image={agency.logo} />
            <span className="truncate">{agency.name}</span>
          </div>
        )}
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        {children}
      </main>
      {/* For a client, the portal and the links are of the agency, and nobody else. */}
      {!portal && !/^\/g(\/|\?|$)/.test(url) && <AppVersion version={version} />}
    </div>
  );
}

/**
 * Takes the token of an e-mailed link from the part of the address after the #, which browsers never
 * send to a server, removes it from the address bar, and posts it. Returns true until the page
 * comes back with the answer.
 */
export function useLinkToken(path: string): boolean {
  const [token] = useState(() => window.location.hash.slice(1));
  const [opening, setOpening] = useState(token !== '');

  useEffect(() => {
    if (token === '') return;
    router.post(`${path}/open`, { token }, { replace: true, onFinish: () => setOpening(false) });
  }, [path, token]);

  return opening;
}

export function CheckingLink() {
  return (
    <p role="status" className="text-sm text-[var(--text-secondary)]">
      {t('core.auth.link_checking')}
    </p>
  );
}

export const entryLinkClass =
  'text-sm text-[var(--text-secondary)] underline underline-offset-4 hover:text-[var(--text-primary)]';
