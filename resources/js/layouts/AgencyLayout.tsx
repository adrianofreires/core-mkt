import '../../../web/ui-kit/tokens.css';
import type { ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  AgencyShell,
  Button,
  IconLogOut,
  SourceLink,
  moduleText,
  t,
  type ModuleIconName,
  type SourceLinkProps,
} from '../../../web/ui-kit';
import { HoursProvider } from '../hours/Hours';
import type { Clocked, HourRights, Running } from '../hours/types';
import { Bell } from '../notices/Bell';
import type { Moves } from '../records/types';

/** A button beside the message: sdk.Offer. */
export interface Offer {
  label: string;
  /** An action of a record, or a page that the button only opens. */
  address?: string;
  opens?: string;
  values: Record<string, string[]> | null;
  /** The dates that the action changes, for the person to see before. */
  moves?: Moves | null;
}

export interface SharedProps {
  /** Without a symbol, logo is empty. */
  agency: { name: string; domain: string; currency: string; timeZone: string; logo: string };
  user: {
    name: string;
    email: string;
    timeZone: string;
    canSeeClients: boolean;
    /** Whether some section of the settings is for this person. */
    hasSettings: boolean;
    hasSecondFactor: boolean;
  };
  /** The pages of the modules that the person may open. */
  menu: { id: string; path: string; label: string; icon: ModuleIconName }[];
  /** What is running, for the footer. */
  source: SourceLinkProps;
  /** A message from the page before, shown once. */
  status?: string | null;
  /** What often comes after the change that the message is about. */
  offer?: Offer | null;
  /** How many notices the person has not read, up to 100. */
  unread: number;
  /** Absent for whoever has nothing to spend hours on. */
  hourRights?: HourRights;
  /** The timer of the person, while it runs. */
  timer?: Running | null;
  /** What changed in the hours, shown once. */
  clocked?: Clocked | null;
  [key: string]: unknown;
}

interface AgencyLayoutProps {
  title: string;
  subtitle?: string;
  actions?: ReactNode;
  children: ReactNode;
}

/** The Agency Shell with the signed-in person and the pages that exist. */
export function AgencyLayout({ title, subtitle, actions, children }: AgencyLayoutProps) {
  const { props, url } = usePage<SharedProps>();
  const path = url.split('?')[0];

  return (
    <HoursProvider>
      {(timer, said) => (
        <AgencyShell
          timer={timer}
          agencyName={props.agency.name}
          agencyLogo={props.agency.logo}
          workspaceDomain={props.agency.domain}
          pageTitle={title}
          pageSubtitle={subtitle}
          secondaryActions={actions}
          linkComponent={Link}
          bell={<Bell />}
          navItems={[
            { id: 'home', label: t('core.nav.home'), href: '/app', active: path === '/app', icon: 'dashboard' },
            ...(props.user.canSeeClients
              ? [
                  {
                    id: 'clients',
                    label: t('core.nav.clients'),
                    href: '/app/clients',
                    active: path.startsWith('/app/clients') || path === '/app/contacts',
                    icon: 'clients' as const,
                  },
                ]
              : []),
            ...props.menu.map((item) => ({
              id: item.id,
              label: moduleText(item.label),
              href: item.path,
              // The options of a module are in the settings, under its own address.
              active: !('sections' in props) && (path === item.path || path.startsWith(`${item.path}/`)),
              icon: item.icon,
            })),
            ...(props.hourRights
              ? [
                  {
                    id: 'hours',
                    label: t('core.hours.title'),
                    href: '/app/hours',
                    active: path === '/app/hours' || path.startsWith('/app/hours/'),
                    icon: 'clock' as const,
                  },
                ]
              : []),
            ...(props.user.hasSettings
              ? [
                  {
                    id: 'settings',
                    label: t('core.settings.title'),
                    href: '/app/settings',
                    active: 'sections' in props,
                    icon: 'settings' as const,
                  },
                ]
              : []),
          ]}
          footer={<SourceLink {...props.source} />}
          account={
            <div className="flex items-center justify-between gap-2">
              <Link
                href="/app/account"
                className="-mx-2 min-w-0 flex-1 rounded-md px-2 py-1 text-start hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
              >
                <bdi className="block truncate text-sm font-medium">{props.user.name}</bdi>
                <span className="block truncate text-xs text-[var(--text-secondary)]">{t('core.account.title')}</span>
              </Link>
              <Button
                variant="ghost"
                aria-label={t('core.auth.sign_out')}
                onClick={() => router.post('/auth/agency/logout')}
              >
                <IconLogOut />
              </Button>
            </div>
          }
        >
          {children}
          {said && <div className="mt-4">{said}</div>}
        </AgencyShell>
      )}
    </HoursProvider>
  );
}
