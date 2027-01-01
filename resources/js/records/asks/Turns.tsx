import { useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, Menu, moduleText, t } from '../../../../web/ui-kit';
import { AskDrawer, type AskDrawerProps, type AskOf } from './AskDrawer';
import type { Banner, Turn } from './asks';

export interface Turning {
  start: (turn: Turn) => void;
  /** Render it once. */
  drawer: ReactNode;
}

/** Starts the larger changes to a record: a question in a drawer, or another page. */
export function useTurns(address: string, texts: string, asks: AskOf[]): Turning {
  const [asking, setAsking] = useState<Omit<AskDrawerProps, 'onClose'>>();
  const [refused, setRefused] = useState<string>();

  return {
    start: ({ ask, href, other, with: given, now }) => {
      if (href) {
        router.visit(href);

        return;
      }
      const of = other && ask ? { name: ask, ...other } : asks.find(({ name }) => name === ask);
      if (!of) return;
      const home = { address, texts, ...other, given };
      if (!now) {
        setAsking({ ...home, ask: of });

        return;
      }
      const values = Object.fromEntries(Object.entries(given ?? {}).map(([name, value]) => [name, [value]]));
      router.post(
        `${home.address}/asks/${of.name}`,
        { values },
        { preserveScroll: true, onError: (errors) => setRefused(Object.values(errors)[0]) },
      );
    },
    drawer: (
      <>
        {asking && <AskDrawer {...asking} onClose={() => setAsking(undefined)} />}
        {refused && (
          <Dialog title={t('core.asks.not_now')} onClose={() => setRefused(undefined)}>
            <p role="alert" className="text-sm">
              {refused}
            </p>
            <div className="flex justify-end">
              <Button onClick={() => setRefused(undefined)}>{t('core.records.close')}</Button>
            </div>
          </Dialog>
        )}
      </>
    ),
  };
}

interface TurnsProps {
  turns: Turn[];
  start: (turn: Turn) => void;
}

/** One change is a button, and more of them are a menu. */
export function TurnsMenu({ label, turns, start }: TurnsProps & { label: string }) {
  if (turns.length === 1) return <Button onClick={() => start(turns[0])}>{moduleText(turns[0].label)}</Button>;

  return (
    <Menu
      label={label}
      choices={turns.map((turn) => ({
        id: turn.ask ?? turn.label,
        label: moduleText(turn.label),
        detail: turn.about && moduleText(turn.about),
        onSelect: () => start(turn),
      }))}
    />
  );
}

export function TurnButtons({ turns, start }: TurnsProps) {
  return (
    <div className="flex flex-wrap gap-2 text-[var(--text-primary)]">
      {turns.map((turn) => (
        <Button key={turn.label} onClick={() => start(turn)}>
          {moduleText(turn.label)}
        </Button>
      ))}
    </div>
  );
}

/** What waits for a decision, above the tabs of a record. */
export function Banners({ list, start }: { list: Banner[]; start: (turn: Turn) => void }) {
  return (
    <ul className="space-y-2">
      {list.map((banner) => (
        <li
          key={banner.key}
          className={`flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-md px-4 py-3 text-start text-sm ${
            banner.tone === 'warning'
              ? 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]'
              : 'border border-[var(--border-subtle)] bg-[var(--surface-base)]'
          }`}
        >
          <p className="min-w-0 flex-1 basis-60">{moduleText(banner.key, banner.values)}</p>
          {!!banner.turns?.length && <TurnButtons turns={banner.turns} start={start} />}
        </li>
      ))}
    </ul>
  );
}
