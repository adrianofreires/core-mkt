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
import { Bell } from '../notices/Bell';

/** A button beside the message: sdk.Offer. */
export interface Offer {
  label: string;
  /** An action of a record, or a page that the button only opens. */
  address?: string;
  opens?: string;
  values: Record<string, string[]> | null;
}

export interface SharedProps {
  agency: { name: string; domain: string; currency: string; timeZone: string };
  user: {
    name: string;
    email: string;
    timeZone: string;
    canSeeClients: boolean;
    canManageTeam: boolean;
    canManageRoles: boolean;
    /** False when this installation has no modules. */
    canManageModules: boolean;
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
    <AgencyShell
      agencyName={props.agency.name}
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
          active: path === item.path || path.startsWith(`${item.path}/`),
          icon: item.icon,
        })),
        ...(props.user.canManageTeam
          ? [
              {
                id: 'team',
                label: t('core.nav.team'),
                href: '/app/team',
                active: path.startsWith('/app/team'),
                icon: 'team' as const,
              },
              {
                id: 'invitations',
                label: t('core.nav.invitations'),
                href: '/app/invitations',
                active: path === '/app/invitations',
                icon: 'mail' as const,
              },
            ]
          : []),
        ...(props.user.canManageRoles
          ? [
              {
                id: 'roles',
                label: t('core.nav.roles'),
                href: '/app/roles',
                active: path.startsWith('/app/roles'),
                icon: 'roles' as const,
              },
            ]
          : []),
        ...(props.user.canManageModules
          ? [
              {
                id: 'modules',
                label: t('core.nav.modules'),
                href: '/app/modules',
                active: path.startsWith('/app/modules'),
                icon: 'modules' as const,
              },
            ]
          : []),
        {
          id: 'two-factor',
          label: t('core.nav.two_factor'),
          href: '/app/two-factor',
          active: path.startsWith('/app/two-factor'),
          icon: 'lock',
        },
        {
          id: 'sessions',
          label: t('core.nav.sessions'),
          href: '/app/sessions',
          active: path === '/app/sessions',
          icon: 'security',
        },
      ]}
      footer={<SourceLink {...props.source} />}
      account={
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0 text-start">
            <p className="truncate text-sm font-medium">{props.user.name}</p>
            <p className="truncate text-xs text-[var(--text-secondary)]">{props.user.email}</p>
          </div>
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
    </AgencyShell>
  );
}
