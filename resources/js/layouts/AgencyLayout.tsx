import '../../../web/ui-kit/tokens.css';
import { useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  AgencyShell,
  AppVersion,
  Faces,
  IconPalette,
  IconUser,
  moduleText,
  t,
  type AgencyNavItem,
  type ModuleIconName,
} from '../../../web/ui-kit';
import { Loud, hasList, type Strip } from '../announcements/read';
import { Create } from '../create/Create';
import type { Make } from '../create/makes';
import { HoursProvider } from '../hours/Hours';
import type { Clocked, HourRights, Running } from '../hours/types';
import { Bell } from '../notices/Bell';
import { usePresence } from '../push/push';
import type { Moves } from '../records/types';
import { TO_SIGN } from '../records/signing/signing';
import { Search } from '../search/Search';
import { hintOf } from '../search/search';
import type { Theme } from '../theme';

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
  agency: {
    name: string;
    domain: string;
    currency: string;
    /** Each one in which the agency charges, with the main one first. */
    currencies: string[];
    timeZone: string;
    logo: string;
    /** The icon of the tab. Its address changes with the brand. */
    icon: string;
  };
  /** The photos of the team: the one of the person, or empty, and all of them by name. */
  faces: { own: string; team: Record<string, string> };
  user: {
    name: string;
    email: string;
    timeZone: string;
    theme: Theme;
    canSeeClients: boolean;
    managesTeam: boolean;
    /** The person may create clients and contacts. */
    editsClients: boolean;
    /** The person writes announcements. */
    announces: boolean;
    /** Whether some section of the settings is for this person. */
    hasSettings: boolean;
    /** The person may create custom fields. */
    changesFields: boolean;
    hasSecondFactor: boolean;
  };
  /** The pages of the modules that the person may open. */
  menu: { id: string; path: string; label: string; icon: ModuleIconName; covers?: string[] }[];
  /** What of the modules the person may create. */
  makes: Make[];
  /** The names of what the person may search for. */
  searched: string[];
  /** What is running, for the footer. */
  version: string;
  /** A message from the page before, shown once. */
  status?: string | null;
  /** What often comes after the change that the message is about. */
  offer?: Offer | null;
  /** Another text each time that somebody enters. */
  entrance?: string;
  /** How many notices the person has not read, up to 100. */
  unread: number;
  /** How many documents wait for the person to sign them for the agency. */
  toSign?: number;
  /** What stands out for the person and they have not read, on every page. */
  announcement?: Strip | null;
  /** The e-mails that the agency turned off, by the ID of their template. */
  mailsOff: string[];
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
  usePresence(props.entrance);
  const [searching, setSearching] = useState(false);
  const pages: AgencyNavItem[] = [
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
      active:
        !('sections' in props) &&
        [item.path, ...(item.covers ?? [])].some((at) => path === at || path.startsWith(`${at}/`)),
      icon: item.icon,
    })),
    ...(props.toSign || path === TO_SIGN
      ? [
          {
            id: 'to-sign',
            label: t('core.sign.mine_menu', { count: props.toSign ?? 0 }),
            href: TO_SIGN,
            active: path === TO_SIGN || path.startsWith(`${TO_SIGN}/`),
            icon: 'contract' as const,
          },
        ]
      : []),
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
    ...(props.user.managesTeam
      ? [
          {
            id: 'team',
            label: t('core.member.title'),
            href: '/app/team',
            active: path === '/app/invitations' || path === '/app/team' || path.startsWith('/app/team/'),
            icon: 'users' as const,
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
  ];

  return (
    <Faces value={props.faces.team}>
      <HoursProvider>
        {({ timer, running, said }) => (
          <AgencyShell
            create={<Create running={running} />}
            timer={timer}
            running={running}
            agencyName={props.agency.name}
            agencyLogo={props.agency.logo}
            workspaceDomain={props.agency.domain}
            pageTitle={title}
            pageSubtitle={subtitle}
            actions={actions}
            linkComponent={Link}
            bell={<Bell />}
            navItems={pages}
            footer={<AppVersion version={props.version} />}
            person={{
              name: props.user.name,
              image: props.faces.own,
              links: [
                { href: '/app/account', label: t('core.account.title'), icon: <IconUser /> },
                {
                  href: '/app/account/appearance',
                  label: t('core.account.appearance'),
                  icon: <IconPalette />,
                },
              ],
              onSignOut: () => router.post('/auth/agency/logout'),
            }}
            search={{ hint: hintOf(props.searched), open: () => setSearching(true) }}
          >
            {!hasList(path) && (
              <Loud one={props.announcement ?? null} base="/app/announcements" timeZone={props.user.timeZone} />
            )}
            {children}
            {said && <div className="mt-4">{said}</div>}
            {searching && <Search pages={pages} onClose={() => setSearching(false)} />}
          </AgencyShell>
        )}
      </HoursProvider>
    </Faces>
  );
}
