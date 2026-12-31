import { Link } from '@inertiajs/react';
import { formatDate, formatList, moduleText, t } from '../../../web/ui-kit';
import type { Cell, Panel, Said } from '../records/types';
import { CARD, LINK, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import type { OutPaper } from './Reading';
import type { Work } from './works';

/** A document that waits for signatures: signings.Awaits. */
export interface Awaits {
  /** Where the person signs it. Missing for who does not. */
  sign?: string;
  kind: string;
  title: string;
  code: string;
  until: string;
  /** Who still has to sign for the client. */
  names: string[];
  /** What the link of the person opens. */
  state?: string;
  /** The text, for who only reads it. */
  paper?: OutPaper;
}

export interface Awaited extends Awaits {
  path: string;
  texts: string;
}

interface PaperOf {
  kind: string;
  id: string;
  ready: boolean;
  label?: string;
}

/** A document as its client sees it: sdk.PortalItem. */
export interface DocumentItem extends Work {
  code?: string;
  says?: Said;
  dates?: Cell;
  paper?: PaperOf;
  table?: Panel;
  facts?: { label: string; cell: Cell }[];
  past?: { title: Cell; lines: Cell[]; paper?: PaperOf }[];
  awaits: Awaits[];
}

export const TO_SIGN = '/portal/to-sign';

export const Says = ({ item }: { item: DocumentItem }) =>
  item.says ? <span className="text-sm">{moduleText(item.says.key, item.says.values)}</span> : null;

/** What people still have to sign. Only who signs has the button for it. */
export function Waiting({ list, looking }: { list: Awaited[]; looking?: boolean }) {
  return (
    <ul className="space-y-3">
      {list.map((one) => {
        const mine = !!one.sign && one.state === 'sign';

        return (
          <li key={`${one.kind}-${one.code}`} className={`${CARD} flex flex-wrap items-center gap-x-6 gap-y-3 p-5`}>
            <div className="min-w-0 flex-1 basis-56">
              <p className="text-sm font-medium break-words">
                <bdi>{one.title}</bdi>
              </p>
              <p className={`mt-0.5 text-sm break-words tabular-nums ${MUTED}`}>
                {mine
                  ? t('core.sign.sign_until', { date: formatDate(one.until) })
                  : t('core.sign.who_signs', {
                      names: formatList(one.names),
                      count: one.names.length,
                      date: formatDate(one.until),
                    })}
              </p>
            </div>
            <Link
              href={one.sign ? `${TO_SIGN}/${one.sign}` : one.path}
              className={`${LINK} inline-flex items-center justify-center max-md:min-h-11 max-sm:w-full`}
            >
              {mine && !looking ? t('core.sign.read_and_sign') : t('core.sign.read_document')}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

/** Documents in lines, with their code and their dates. */
export function DocumentLines({ path, items }: { path: string; items: DocumentItem[] }) {
  return (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)] overflow-hidden`}>
      {items.map((item) => (
        <li key={item.id}>
          <Link
            href={`${path}/${item.id}`}
            className="flex flex-wrap items-center gap-x-6 gap-y-1.5 px-5 py-4 hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
          >
            <span className="min-w-0 flex-1 basis-56">
              <span className="block text-sm font-medium break-words">
                <bdi>{item.title}</bdi>
              </span>
              <span className={`flex flex-wrap gap-x-3 text-xs tabular-nums ${MUTED}`}>
                <bdi dir="ltr">{item.code}</bdi>
                {item.dates && <RecordCell cell={item.dates} statuses={[]} />}
              </span>
            </span>
            <Says item={item} />
          </Link>
        </li>
      ))}
    </ul>
  );
}
