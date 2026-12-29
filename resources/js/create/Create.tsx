import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  BarButton,
  IconAlarm,
  IconClock,
  IconMegaphone,
  IconPlus,
  NavIcon,
  moduleText,
  t,
  useDismiss,
  useShortcuts,
} from '../../../web/ui-kit';
import { useHours } from '../hours/Hours';
import type { Client } from '../clients/types';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { ReminderDialog } from '../records/extras/ReminderDialog';
import { addressOf, type Here } from './makes';

/** What the page of a client has, for the forms to begin with that client. */
interface ClientPage {
  client?: Client;
  [key: string]: unknown;
}

interface Choice {
  id: string;
  label: string;
  icon: ReactNode;
  pick: () => void;
}

/** For how long a click is still about what was in this place before. */
const SETTLE = 500;

/** The button of the top bar that creates something, with only what the person may create. */
export function Create({ running }: { running: boolean }) {
  const { component, props } = usePage<SharedProps & ClientPage>();
  const { makes, user } = props;
  const hours = useHours();
  const [open, setOpen] = useState(false);
  const [reminding, setReminding] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // The timer and this button change places when it starts and when it stops, and the second click of a double one
  // would open this menu.
  const moved = useRef(0);
  const was = useRef(running);
  if (was.current !== running) {
    was.current = running;
    moved.current = Date.now();
  }

  useDismiss(box, open, () => setOpen(false));
  useShortcuts({ create: () => setOpen(true) });
  useEffect(() => {
    if (open) box.current?.querySelector<HTMLElement>('[data-make]')?.focus();
  }, [open]);

  const client: Here | undefined =
    component === 'Client' && props.client && !props.client.archived
      ? { id: props.client.id, name: props.client.name }
      : undefined;
  const go = (address: string) => () => router.visit(address);
  const works: Choice[] = [
    ...makes.map((one) => ({
      id: one.path,
      label: moduleText(one.label),
      icon: <NavIcon name={one.icon} className="size-4" />,
      pick: go(addressOf(one, client)),
    })),
    ...(user.editsClients
      ? [
          {
            id: 'client',
            label: t('core.make.client'),
            icon: <NavIcon name="clients" className="size-4" />,
            pick: go('/app/clients/new'),
          },
        ]
      : []),
    ...(user.editsClients && client
      ? [
          {
            id: 'contact',
            label: t('core.make.contact'),
            icon: <NavIcon name="users" className="size-4" />,
            pick: go(`/app/clients/${client.id}/contacts/new`),
          },
        ]
      : []),
  ];
  const others: Choice[] = [
    ...(hours
      ? [
          {
            id: 'hours',
            label: t('core.hours.log'),
            icon: <IconClock className="size-4" />,
            pick: () => hours.log(),
          },
        ]
      : []),
    {
      id: 'reminder',
      label: t('core.make.reminder'),
      icon: <IconAlarm className="size-4" />,
      pick: () => setReminding(true),
    },
    ...(user.announces
      ? [
          {
            id: 'announcement',
            label: t('core.make.announcement'),
            icon: <IconMegaphone className="size-4" />,
            pick: go('/app/announcements/new'),
          },
        ]
      : []),
    ...(user.managesTeam
      ? [
          {
            id: 'person',
            label: t('core.make.person'),
            icon: <NavIcon name="users" className="size-4" />,
            pick: go('/app/invitations?new=1'),
          },
        ]
      : []),
  ];

  const move = (event: KeyboardEvent) => {
    const all = [...(box.current?.querySelectorAll<HTMLElement>('[data-make]') ?? [])];
    const at = all.indexOf(document.activeElement as HTMLElement);
    const to = {
      ArrowDown: (at + 1) % all.length,
      ArrowUp: (at - 1 + all.length) % all.length,
      Home: 0,
      End: all.length - 1,
    }[event.key];
    if (!open || at < 0 || to === undefined) return;
    event.preventDefault();
    all[to].focus();
  };
  const list = (choices: Choice[]) => (
    <ul>
      {choices.map(({ id, label, icon, pick }) => (
        <li key={id}>
          <button
            type="button"
            data-make
            onClick={() => {
              setOpen(false);
              button.current?.focus();
              pick();
            }}
            className="flex min-h-9 w-full items-center gap-2.5 rounded px-2.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
          >
            <span className={MUTED}>{icon}</span>
            {label}
          </button>
        </li>
      ))}
    </ul>
  );

  return (
    <span ref={box} className="relative inline-flex" onKeyDown={move}>
      <BarButton
        ref={button}
        label={t('core.make.title')}
        shortcut="C"
        aria-expanded={open}
        onClick={() => {
          if (open || Date.now() - moved.current >= SETTLE) setOpen(!open);
        }}
      >
        <IconPlus className="size-5" />
      </BarButton>
      {open && (
        <div
          role="group"
          aria-label={t('core.make.title')}
          className="absolute end-0 top-full z-40 mt-2 max-h-[calc(100dvh-5rem)] w-60 overflow-y-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1.5 shadow-[var(--shadow-lg)] max-md:fixed max-md:inset-x-2 max-md:top-14 max-md:w-auto"
        >
          {client && (
            <p className={`px-2.5 pt-1.5 pb-1 text-start text-xs break-words ${MUTED}`}>
              {t('core.make.here', { name: client.name })}
            </p>
          )}
          {works.length > 0 && (
            <div className="mb-1.5 border-b border-[var(--border-subtle)] pb-1.5">{list(works)}</div>
          )}
          {list(others)}
        </div>
      )}
      {reminding && <ReminderDialog onClose={() => setReminding(false)} />}
    </span>
  );
}
