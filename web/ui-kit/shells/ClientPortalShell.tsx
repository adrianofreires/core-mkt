import { useEffect, useRef, useState, type ElementType, type ReactNode } from 'react';
import { AgencyMark } from '../AgencyMark';
import { Avatar } from '../Avatar';
import { Button } from '../Button';
import { Dialog } from '../Dialog';
import { t } from '../i18n';
import { IconButton } from '../IconButton';
import { IconChevronDown, IconEye, IconLogOut, IconMenu, IconUser, IconX } from '../icons';
import { Menu } from '../Menu';
import { useDismiss } from '../useDismiss';

export interface PortalClient {
  id: string;
  name: string;
}

export interface PortalNavItem {
  href: string;
  label: string;
  active: boolean;
  /** How many things wait for the person there. */
  count?: number;
}

/** Pages that go together. In the bar, one with a single page is only the link to it. */
export interface PortalNavGroup {
  label: string;
  items: PortalNavItem[];
}

export interface ClientPortalShellProps {
  agencyName: string;
  /** The address of its symbol, if it has one. */
  agencyLogo?: string;
  homeHref: string;
  nav: PortalNavGroup[];
  /** Renders the links, such as the router's. A plain link by default. */
  linkComponent?: ElementType;
  /** The client whose portal this is. */
  client: string;
  /** The address of its logo, if it has one. Without it, only the name shows. */
  clientLogo?: string;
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
const INSIDE = 'focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
const TOP = `inline-flex min-h-16 shrink-0 items-center gap-1.5 border-b-2 px-3 text-sm whitespace-nowrap ${INSIDE}`;
const toneOf = (active: boolean) =>
  active
    ? 'border-[var(--accent-solid)] font-medium'
    : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]';

function Count({ count = 0 }: { count?: number }) {
  if (count === 0) return null;

  return (
    <span className="rounded bg-[var(--surface-subtle)] px-1.5 py-0.5 text-xs font-medium text-[var(--text-primary)] tabular-nums">
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">{t('core.portal.waiting', { count })}</span>
    </span>
  );
}

interface RowProps {
  item: PortalNavItem;
  link: ElementType;
  onPick: () => void;
}

/** A page in the list of a group, or in the menu of small screens. */
function Row({ item: { href, label, active, count }, link: Item, onPick }: RowProps) {
  return (
    <Item
      href={href}
      aria-current={active ? 'page' : undefined}
      onClick={onPick}
      className={`flex min-h-10 items-center justify-between gap-3 rounded px-3 text-sm hover:bg-[var(--surface-subtle)] max-lg:min-h-12 max-lg:text-base ${INSIDE} ${
        active ? 'bg-[var(--accent-soft)] font-medium' : ''
      }`}
    >
      {label}
      <Count count={count} />
    </Item>
  );
}

/** A group of the bar, which opens the list of its pages. */
function Group({ group: { label, items }, link }: { group: PortalNavGroup; link: ElementType }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useDismiss(box, open, () => setOpen(false));

  return (
    <div ref={box} className="relative">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={`${TOP} ${toneOf(items.some(({ active }) => active))}`}
      >
        {label}
        <IconChevronDown
          className={`size-3.5 transition-transform motion-reduce:transition-none ${open ? 'rotate-180' : ''}`}
        />
      </button>
      {open && (
        <ul
          aria-label={label}
          className="absolute start-0 top-full z-40 -mt-1 w-56 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-lg)]"
        >
          {items.map((item) => (
            <li key={item.href}>
              <Row item={item} link={link} onPick={() => setOpen(false)} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Every page at once, for the screens where the bar does not fit. Each group keeps its name, also with a single page. */
function Panel({
  nav,
  link,
  brand,
  onClose,
}: {
  nav: PortalNavGroup[];
  link: ElementType;
  brand: ReactNode;
  onClose: () => void;
}) {
  const element = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const dialog = element.current;
    dialog?.showModal();

    // Gives the focus back to the button that opened it.
    return () => dialog?.close();
  }, []);

  return (
    <dialog
      ref={element}
      aria-label={t('core.shell.menu')}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => event.target === event.currentTarget && onClose()}
      className="m-0 me-auto h-dvh max-h-none w-80 max-w-[88vw] bg-[var(--surface-base)] text-start text-[var(--text-primary)] lg:hidden"
    >
      <div className="flex h-full flex-col">
        <div className="flex min-h-16 shrink-0 items-center gap-2.5 border-b border-[var(--border-subtle)] ps-4 pe-2 text-sm font-semibold">
          {brand}
          <span className="ms-auto">
            <IconButton below label={t('core.shell.close_menu')} onClick={onClose}>
              <IconX />
            </IconButton>
          </span>
        </div>
        <nav aria-label={t('core.portal.navigation')} className="flex-1 overflow-y-auto p-2">
          {nav.map(({ label, items }) => (
            <div key={items[0]?.href} className={label ? 'mt-4' : ''}>
              {label && <p className="px-3 pb-1 text-[13px] font-semibold">{label}</p>}
              {items.map((item) => (
                <Row key={item.href} item={item} link={link} onPick={onClose} />
              ))}
            </div>
          ))}
        </nav>
      </div>
    </dialog>
  );
}

/**
 * Official Client Portal Shell (ADR-01 / ADR-04 / EM-89 / docs/design-system.md): the brand of the agency, its pages
 * in few groups (EM-115), and one client at a time. --status-portal is only for the bar of the preview.
 */
export function ClientPortalShell(props: ClientPortalShellProps) {
  const { agencyName, agencyLogo, homeHref, linkComponent: Item = 'a', client, clientLogo, others } = props;
  const { onSwitch, person, preview, bell, children } = props;
  const [next, setNext] = useState<PortalClient>();
  const [open, setOpen] = useState(false);
  const nav = props.nav.filter(({ items }) => items.length > 0);
  const waiting = nav.flatMap(({ items }) => items).reduce((sum, { count = 0 }) => sum + count, 0);
  const brand = (
    <>
      <AgencyMark name={agencyName} image={agencyLogo} />
      <span className="truncate">{agencyName}</span>
    </>
  );
  const company = (
    <span className="flex min-w-0 items-center gap-2 text-sm">
      {clientLogo && <Avatar name={client} image={clientLogo} square />}
      <bdi className="max-w-28 truncate sm:max-w-48">{client}</bdi>
    </span>
  );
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
        <div className={`flex min-h-16 items-center gap-x-6 max-lg:gap-x-1 ${WIDTH}`}>
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(true)}
            className={`-ms-2 inline-flex min-h-11 shrink-0 items-center gap-2 rounded-md px-2 text-sm font-medium hover:bg-[var(--surface-subtle)] lg:hidden ${FOCUS}`}
          >
            <IconMenu className="size-5" />
            {t('core.shell.menu')}
            <Count count={waiting} />
          </button>
          <Item
            href={homeHref}
            className={`flex min-h-11 min-w-0 items-center gap-2.5 text-sm font-semibold max-lg:ms-1 max-sm:[&>span:last-child]:sr-only ${FOCUS}`}
          >
            {brand}
          </Item>
          <nav aria-label={t('core.portal.navigation')} className="flex max-lg:hidden">
            {nav.map((group) =>
              group.items.length > 1 ? (
                <Group key={group.label} group={group} link={Item} />
              ) : (
                group.items.map(({ href, label, active, count }) => (
                  <Item
                    key={href}
                    href={href}
                    aria-current={active ? 'page' : undefined}
                    className={`${TOP} ${toneOf(active)}`}
                  >
                    {label}
                    <Count count={count} />
                  </Item>
                ))
              ),
            )}
          </nav>
          <div className="ms-auto flex min-w-0 items-center gap-1">
            {bell}
            {others.length > 0 ? (
              <Menu
                label={t('core.portal.switch', { client })}
                text={company}
                choices={others.map((other) => ({
                  id: other.id,
                  label: t('core.portal.go_to', { client: other.name }),
                  onSelect: () => setNext(other),
                }))}
              />
            ) : (
              <span className="min-w-0 px-2">{company}</span>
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
      {open && <Panel nav={nav} link={Item} brand={brand} onClose={() => setOpen(false)} />}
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
