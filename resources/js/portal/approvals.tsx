import { Link } from '@inertiajs/react';
import {
  IconCheck,
  IconEye,
  IconUndo,
  formatDate,
  formatList,
  moduleText,
  t,
  type ModuleIconName,
} from '../../../web/ui-kit';
import { IconName } from '../records/IconName';
import { CARD, H2, MUTED } from '../records/look';
import { FOCUS, Small } from '../records/reviews/Picture';
import type { ClientNote, Version } from '../records/reviews/review';
import type { Option } from '../records/types';
import type { Works } from './works';

// What the agency sent to approve, as internal/core/reviews/theirs.go sends it to a client.

export interface Theirs {
  id: string;
  title: string;
  about?: string;
  /** Before what it is about, such as the mark of a channel. */
  icon?: ModuleIconName;
  state: 'waits' | 'changes' | 'approved';
  /** Who may still answer. */
  waits: string[];
  /** Whoever looks is one of them. */
  turn: boolean;
  due?: string;
  cover?: string;
}

export interface TheirAnswer {
  version: number;
  name: string;
  mine: boolean;
  kind: 'approve' | 'change';
  via: 'portal' | 'link' | 'team';
  at: string;
  /** What comes from here on is only in the answer of whoever looks. */
  reasons: string[];
  message?: string;
  fingerprint?: string;
}

export interface Sheet extends Theirs {
  /** What an answer is about. */
  sending: string;
  /** Whoever looks may answer now, which nobody may in a preview. */
  acts: boolean;
  version: number;
  message?: string;
  by?: string;
  versions: Version[];
  answers: TheirAnswer[];
  notes: ClientNote[];
  reasons: Option[];
  next: { id: string; name: string } | null;
  max: number;
}

/** What waits for whoever looks, first. */
export const inOrder = (list: Theirs[]) => ({
  turns: list.filter(({ turn }) => turn),
  others: list.filter(({ turn }) => !turn),
});

export function Situation({ one, texts }: { one: Theirs; texts: string }) {
  const Icon = one.state === 'waits' ? IconEye : one.state === 'changes' ? IconUndo : IconCheck;

  return (
    <span className="inline-flex items-center gap-1.5 text-sm">
      <Icon className="size-4 shrink-0" />
      {one.turn ? (
        <strong className="font-medium">{t('core.reviews.theirs_waits_you')}</strong>
      ) : one.state === 'waits' ? (
        t('core.reviews.theirs_waits', { names: formatList(one.waits.map((name) => name.split(' ')[0])) })
      ) : one.state === 'changes' ? (
        t('core.reviews.theirs_changes')
      ) : (
        moduleText(`${texts}portal_approved`)
      )}
    </span>
  );
}

/** What waits for whoever looks, or that nothing does. */
export function Turns({ kind, list }: { kind: Works; list: Theirs[] }) {
  if (list.length === 0) {
    return (
      <p className={`${CARD} flex items-center gap-2 p-5 text-sm`}>
        <IconCheck className="size-4 shrink-0" />
        {t('core.reviews.theirs_none')}
      </p>
    );
  }

  return (
    <ul className="grid gap-4 sm:grid-cols-2">
      {list.map((one) => (
        <li key={one.id}>
          <Link
            href={`${kind.path}/${one.id}`}
            className={`${CARD} flex h-full items-center gap-4 p-4 hover:border-[var(--border-strong)] ${FOCUS}`}
          >
            <Small src={one.cover} className="h-24 w-20" />
            <span className="min-w-0 flex-1 space-y-1">
              <bdi className="block text-sm font-medium break-words">{one.title}</bdi>
              {one.about && (
                <span className={`block text-xs ${MUTED}`}>
                  <IconName icon={one.icon} small>
                    <span>{one.about}</span>
                  </IconName>
                </span>
              )}
              {one.due ? (
                <span className="block text-xs">{t('core.reviews.answer_by', { date: formatDate(one.due) })}</span>
              ) : (
                <Situation one={one} texts={kind.texts} />
              )}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

export function Others({ kind, list }: { kind: Works; list: Theirs[] }) {
  return (
    <section className="space-y-3">
      <h2 className={H2}>{moduleText(`${kind.texts}portal_others`)}</h2>
      <ul className={`${CARD} divide-y divide-[var(--border-subtle)] overflow-hidden`}>
        {list.map((one) => (
          <li key={one.id}>
            <Link
              href={`${kind.path}/${one.id}`}
              className="flex items-center gap-4 px-4 py-3 hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <Small src={one.cover} className="h-14 w-12" />
              <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-6 gap-y-1">
                <span className="min-w-0 basis-48 text-sm">
                  <bdi className="block font-medium break-words">{one.title}</bdi>
                  {one.about && (
                    <span className={`block text-xs ${MUTED}`}>
                      <IconName icon={one.icon} small>
                        <span>{one.about}</span>
                      </IconName>
                    </span>
                  )}
                </span>
                <Situation one={one} texts={kind.texts} />
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
