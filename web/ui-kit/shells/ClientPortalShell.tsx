import { useState, type ElementType, type ReactNode } from 'react';
import { AgencyMark } from '../AgencyMark';
import { Avatar } from '../Avatar';
import { Button } from '../Button';
import { Dialog } from '../Dialog';
import { t } from '../i18n';
import { IconEye, IconLogOut, IconUser } from '../icons';
import { Menu } from '../Menu';

export interface PortalClient {
  id: string;
  name: string;
}

export interface ClientPortalShellProps {
  agencyName: string;
  /** The address of its symbol, if it has one. */
  agencyLogo?: string;
  homeHref: string;
  navItems: { href: string; label: string; active: boolean }[];
  /** Renders the links, such as the router's. A plain link by default. */
  linkComponent?: ElementType;
  /** The client whose portal this is. */
  client: string;
  /** The other ones that the same person enters. */
  others: PortalClient[];
  onSwitch: (id: string) => void;
  person: { name: string; image?: string; onAccount: () => void; onSignOut: () => void };
  /** Someone of the agency sees the portal as this person. */
  preview?: { onExit: () => void };
  /** The notices of the person. Whoever sees the portal as a client gets none. */
  bell?: ReactNode;
  children: ReactNode;
}

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
const WIDTH = 'mx-auto w-full max-w-[1120px] px-4 sm:px-6';

/**
 * Official Client Portal Shell (ADR-01 / ADR-04 / EM-89 / docs/design-system.md): the brand of the agency, few pages, and
 * one client at a time. --status-portal is only for the bar of the preview.
 */
export function ClientPortalShell(props: ClientPortalShellProps) {
  const { agencyName, agencyLogo, homeHref, navItems, linkComponent: Item = 'a', client, others } = props;
  const { onSwitch, person, preview, bell, children } = props;
  const [next, setNext] = useState<PortalClient>();
  const name = person.name || t('core.portal.preview_someone');

  return (
    <div className="flex min-h-screen flex-col bg-[var(--surface-canvas)] text-[var(--text-primary)]">
      {preview && (
        <div
          role="status"
          className="sticky top-0 z-30 flex min-h-9 items-center gap-3 bg-[var(--status-portal)] px-4 text-[13px] text-[var(--status-portal-on-solid)]"
        >
          <IconEye className="size-4 shrink-0" />
          <p className="min-w-0 flex-1 truncate text-start">
            <span className="font-medium">{t('core.portal.preview_as', { name })}</span>
            {` · ${t('core.portal.preview_only')} · `}
            <bdi>{client}</bdi>
          </p>
          <button
            type="button"
            onClick={preview.onExit}
            className="inline-flex min-h-9 shrink-0 items-center gap-1.5 px-2 font-medium underline underline-offset-4 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-current max-md:min-h-11"
          >
            <IconLogOut className="size-4" />
            {t('core.portal.preview_exit')}
          </button>
        </div>
      )}
      <header className="border-b border-[var(--border-subtle)] bg-[var(--surface-base)]">
        <div className={`flex min-h-16 flex-wrap items-center gap-x-8 max-md:gap-x-4 ${WIDTH}`}>
          <Item
            href={homeHref}
            className={`flex min-h-11 min-w-0 items-center gap-2.5 text-sm font-semibold max-md:flex-1 ${FOCUS}`}
          >
            <AgencyMark name={agencyName} image={agencyLogo} />
            <span className="truncate">{agencyName}</span>
          </Item>
          <nav
            aria-label={t('core.portal.navigation')}
            className="flex min-w-0 gap-1 overflow-x-auto [scrollbar-width:none] max-md:order-last max-md:-mx-2 max-md:w-[calc(100%+1rem)] max-md:border-t max-md:border-[var(--border-subtle)]"
          >
            {navItems.map(({ href, label, active }) => (
              <Item
                key={href}
                href={href}
                aria-current={active ? 'page' : undefined}
                className={`inline-flex min-h-16 shrink-0 items-center border-b-2 px-3 text-sm focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11 max-md:px-2.5 ${
                  active
                    ? 'border-[var(--accent-solid)] font-medium'
                    : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                }`}
              >
                {label}
              </Item>
            ))}
          </nav>
          <div className="ms-auto flex min-w-0 items-center gap-1">
            {bell}
            {others.length > 0 ? (
              <Menu
                label={t('core.portal.switch', { client })}
                text={<bdi className="block max-w-28 truncate text-sm sm:max-w-48">{client}</bdi>}
                choices={others.map((other) => ({
                  id: other.id,
                  label: t('core.portal.go_to', { client: other.name }),
                  onSelect: () => setNext(other),
                }))}
              />
            ) : (
              <bdi className="max-w-28 truncate px-2 text-sm sm:max-w-48">{client}</bdi>
            )}
            <Menu
              label={t('core.shell.person_menu', { name })}
              icon={<Avatar name={name} image={person.image} />}
              choices={[
                { id: 'account', label: t('core.account.title'), icon: <IconUser />, onSelect: person.onAccount },
                {
                  id: 'out',
                  label: t('core.auth.sign_out'),
                  icon: <IconLogOut />,
                  onSelect: preview ? preview.onExit : person.onSignOut,
                },
              ]}
            />
          </div>
        </div>
      </header>
      <main className={`flex-1 py-8 text-start sm:py-10 ${WIDTH}`}>{children}</main>
      {next && (
        <Dialog title={t('core.portal.go_to_question', { client: next.name })} onClose={() => setNext(undefined)}>
          <p className="text-sm">{t('core.portal.go_to_help', { from: client, to: next.name })}</p>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setNext(undefined)}>
              {t('core.portal.stay', { client })}
            </Button>
            <Button
              variant="primary"
              onClick={() => {
                setNext(undefined);
                onSwitch(next.id);
              }}
            >
              {t('core.portal.go_to', { client: next.name })}
            </Button>
          </div>
        </Dialog>
      )}
    </div>
  );
}
