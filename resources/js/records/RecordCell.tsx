import { Link } from '@inertiajs/react';
import {
  Avatar,
  IconClock,
  IconMessage,
  IconRepeat,
  ModuleIcon,
  ProgressBar,
  RichText,
  Tag,
  Tooltip,
  countryName,
  formatDate,
  formatMoment,
  formatMoney,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { clock } from '../hours/time';
import { IconName } from './IconName';
import { decimalText } from './numbers';
import { optionText, type Amount, type Cell, type Mark, type Status, type TimeMark } from './types';

export const TONES = {
  '': 'text-[var(--text-secondary)]',
  positive: 'text-[var(--status-positive)]',
  warning: 'text-[var(--status-warning)]',
  danger: 'text-[var(--status-danger)]',
  portal: 'text-[var(--status-portal)]',
};

export function StatusIcon({ status }: { status: Status }) {
  return <ModuleIcon name={status.icon} className={`size-[18px] shrink-0 ${TONES[status.tone]}`} />;
}

/** The icon of a status. In a list its name shows on hover, and always on phones, which have no hover. */
export function StatusName({ status, compact = false }: { status: Status; compact?: boolean }) {
  const name = optionText(status);

  return (
    <span className="group/tip relative inline-flex items-center gap-2 align-middle">
      <StatusIcon status={status} />
      <span className={compact ? 'lg:sr-only' : ''}>{name}</span>
      {compact && <Tooltip side="start">{name}</Tooltip>}
    </span>
  );
}

function due(days: number | undefined): string {
  if (days === undefined || days > 1) return '';
  if (days === 1) return t('core.records.tomorrow');

  return days === 0 ? t('core.records.today') : t('core.records.days_late', { days: -days });
}

const FACES = 3;

/** In a list only the faces fit, and the names show on hover. */
export function People({ names, compact }: { names: string[]; compact: boolean }) {
  if (!compact) {
    return (
      <span className="flex flex-col gap-1.5">
        {names.map((name, index) => (
          <span key={index} className="inline-flex min-w-0 items-center gap-2">
            <Avatar name={name} team />
            <bdi className="min-w-0 break-words">{name}</bdi>
          </span>
        ))}
      </span>
    );
  }
  if (names.length === 0)
    return <span className="text-xs text-[var(--text-secondary)]">{t('core.records.nobody')}</span>;

  return (
    <span title={names.join(', ')} className="flex items-center">
      <span className="sr-only">{names.join(', ')}</span>
      <span aria-hidden="true" className="flex -space-x-1 rtl:space-x-reverse">
        {names.slice(0, FACES).map((name, index) => (
          <Avatar key={index} name={name} team />
        ))}
      </span>
      {names.length > FACES && (
        <span aria-hidden="true" className="ms-1 text-xs text-[var(--text-secondary)] tabular-nums">
          +{names.length - FACES}
        </span>
      )}
    </span>
  );
}

/** Draws a value of a record. In a list it is compact, and clients have no links of their own. */
export function RecordCell({ cell, statuses, compact = false }: { cell: Cell; statuses: Status[]; compact?: boolean }) {
  const status = statuses.find(({ value }) => value === cell.text);
  switch (cell.kind) {
    case 'person':
    case 'contact':
    case 'client': {
      const name = cell.text ?? '';
      const content = (
        <span className="inline-flex min-w-0 max-w-full items-center gap-2 align-middle">
          <Avatar name={name} image={cell.image} team={cell.kind === 'person'} square={cell.kind === 'client'} />
          <bdi className="min-w-0 break-words">{name}</bdi>
        </span>
      );

      return cell.href && !compact ? (
        <Link href={cell.href} className="underline-offset-4 hover:underline">
          {content}
        </Link>
      ) : (
        content
      );
    }
    case 'status':
      return status ? (
        <span className="inline-flex flex-col items-start gap-0.5">
          <StatusName status={status} compact={compact} />
          {cell.mark && <CellMark mark={cell.mark} />}
        </span>
      ) : null;
    case 'date': {
      const hint = due(cell.days);
      const late = (cell.days ?? 0) < 0;

      return (
        <span className={`whitespace-nowrap tabular-nums ${compact ? 'max-lg:inline-flex max-lg:gap-1.5' : ''}`}>
          {formatDate(cell.text ?? '')}
          {hint && (
            <span
              className={`block text-xs ${late ? 'font-medium text-[var(--status-danger)]' : 'text-[var(--text-secondary)]'}`}
            >
              {hint}
            </span>
          )}
          {cell.mark && <CellMark mark={cell.mark} />}
        </span>
      );
    }
    case 'moment':
      return <span className="tabular-nums">{formatMoment(cell.text ?? '')}</span>;
    case 'amounts':
      return (
        <span className="block tabular-nums">
          <Amounts list={cell.amounts ?? []} />
          {cell.mark && (
            <span className="text-[var(--text-secondary)]">
              <CellMark mark={cell.mark} />
            </span>
          )}
        </span>
      );
    case 'people':
      return <People names={cell.people ?? []} compact={compact} />;
    case 'progress':
      return cell.total ? (
        <span className="block max-w-28 space-y-1.5 text-xs text-[var(--text-secondary)] tabular-nums">
          {t('core.records.progress', { done: cell.number ?? 0, total: cell.total })}
          <ProgressBar value={((cell.number ?? 0) / cell.total) * 100} />
        </span>
      ) : null;
    case 'rich':
      return <RichText html={cell.text ?? ''} />;
    case 'link':
      return (
        <>
          <Address cell={cell} />
          {cell.mark && (
            <span className="text-[var(--text-secondary)]">
              <CellMark mark={cell.mark} />
            </span>
          )}
        </>
      );
    case 'decimal': {
      const number = decimalText(cell.text ?? '');

      return <span className="tabular-nums">{cell.label ? moduleText(cell.label, { number }) : number}</span>;
    }
    case 'period':
      return (
        <span className="tabular-nums">
          {periodText(cell.text ?? '')}
          {cell.mark && <CellMark mark={cell.mark} />}
        </span>
      );
    case 'worth':
      return (
        <span className="tabular-nums">
          {cell.worth?.map(({ label, amount, currency, percent }) => (
            <span key={label} className="block">
              {moduleText(label, {
                amount: formatMoney(amount, currency),
                percent: decimalText(String((percent ?? 0) / 100)),
              })}
            </span>
          ))}
        </span>
      );
    case 'color':
      return (
        <span className="inline-flex items-center gap-2 font-mono">
          <span
            aria-hidden="true"
            className="size-4 shrink-0 rounded border border-[var(--border-strong)]"
            style={{ backgroundColor: cell.text }}
          />
          {cell.text}
        </span>
      );
    case 'country':
      return <span>{countryName(cell.text ?? '')}</span>;
    case 'text':
      return (
        <bdi className={`break-words ${compact ? '' : 'whitespace-pre-line'}`}>
          <IconName icon={cell.icon}>{cell.text || (cell.label ? moduleText(cell.label, cell.values) : '')}</IconName>
          {cell.mark && (
            <span className="text-[var(--text-secondary)]">
              <CellMark mark={cell.mark} />
            </span>
          )}
        </bdi>
      );
    case 'number':
      return <span className="tabular-nums">{formatNumber(cell.number ?? 0)}</span>;
    case 'hours':
      return (
        <span className="tabular-nums">
          {t('core.records.hours', { hours: formatNumber((cell.number ?? 0) / 60) })}
          {cell.mark && <CellMark mark={cell.mark} />}
        </span>
      );
    case 'clock':
      return <span className="font-medium whitespace-nowrap tabular-nums">{clock(cell.number ?? 0)}</span>;
    case 'spent':
      return (
        <span className="tabular-nums">
          {cell.total
            ? t('core.hours.mark', { spent: clock(cell.number ?? 0), planned: clock(cell.total) })
            : clock(cell.number ?? 0)}
        </span>
      );
    case 'money':
      return <span className="whitespace-nowrap tabular-nums">{formatMoney(cell.number ?? 0, cell.text ?? '')}</span>;
    case 'tags':
      return (
        <span className="flex flex-wrap gap-1.5">
          {cell.tags?.map((tag) => (
            <Tag key={tag.id} name={tag.name} color={tag.color} />
          ))}
        </span>
      );
    default:
      return (
        <span className="text-[var(--text-secondary)]">
          {moduleText(cell.label ?? '')}
          {cell.mark && <CellMark mark={cell.mark} />}
        </span>
      );
  }
}

/** Two dates, of which one may be missing. */
export function periodText(text: string): string {
  const [from = '', to = ''] = text.split('..').map((day) => day && formatDate(day));
  if (from && to) return t('core.fields.period', { from, to });

  return from ? t('core.fields.period_from', { from }) : t('core.fields.period_until', { to });
}

/** A page here opens in place, and one elsewhere in another tab. In a list, the line itself opens its record. */
function Address({ cell: { text, href } }: { cell: Cell }) {
  const name = <bdi className="break-words">{text}</bdi>;
  const look = 'underline underline-offset-4';
  const stop = (event: { stopPropagation: () => void }) => event.stopPropagation();
  if (!href) return name;
  if (href.startsWith('/'))
    return (
      <Link href={href} className={look} onClick={stop}>
        {name}
      </Link>
    );

  return (
    <a
      href={href}
      className={`${look} break-all`}
      onClick={stop}
      {...(href.startsWith('http') && { target: '_blank', rel: 'noreferrer noopener' })}
    >
      {name}
    </a>
  );
}

function Amounts({ list }: { list: Amount[] }) {
  const line = 'flex justify-between gap-3';

  return (
    <ul className="space-y-1">
      {list.map((one, at) => (
        <li key={at} className={line}>
          <IconName icon={one.icon}>
            <bdi className="min-w-0 break-words">{one.text || moduleText(one.label ?? '')}</bdi>
          </IconName>
          <span>{formatNumber(one.count)}</span>
        </li>
      ))}
      {list.length > 1 && (
        <li className={`${line} border-t border-[var(--border-subtle)] pt-1 font-medium`}>
          <span>{t('core.records.total')}</span>
          <span>{formatNumber(list.reduce((sum, one) => sum + one.count, 0))}</span>
        </li>
      )}
    </ul>
  );
}

const CellMark = ({ mark }: { mark: Mark }) => (
  <span className="mt-0.5 block text-xs">
    <MarkText mark={mark} />
  </span>
);

/** Another one comes after this record. */
export function RepeatSign() {
  return (
    <span title={t('core.records.repeats')} className="inline-flex items-center">
      <IconRepeat className="size-3.5 shrink-0" />
      <span className="sr-only">{t('core.records.repeats')}</span>
    </span>
  );
}

/** How many comments a record has. Nothing when it has none. */
export function CommentsSign({ count = 0 }: { count?: number }) {
  if (count === 0) return null;
  const text = t('core.comments.count', { count });

  return (
    <span title={text} className="inline-flex items-center gap-1 tabular-nums">
      <IconMessage className="size-3.5 shrink-0" />
      <span className="sr-only">{text}</span>
      <span aria-hidden="true">{formatNumber(count)}</span>
    </span>
  );
}

/** The time that a record took. Nothing before the first minute. */
export function TimeSign({ time }: { time?: TimeMark }) {
  if (!time?.spent) return null;
  const { spent, planned } = time;
  const over = planned > 0 && spent > planned;
  const text = planned ? t('core.hours.mark', { spent: clock(spent), planned: clock(planned) }) : clock(spent);

  return (
    <span
      title={over ? t('core.hours.over', { time: clock(spent - planned) }) : t('core.hours.logged')}
      className={`inline-flex items-center gap-1 whitespace-nowrap tabular-nums ${over ? TONES.warning : ''}`}
    >
      <IconClock className="size-3.5 shrink-0" />
      <span className="sr-only">{t('core.hours.card')}</span>
      {text}
    </span>
  );
}

export function MarkText({ mark }: { mark: Mark }) {
  const label = mark.label
    ? moduleText(mark.label, { count: mark.count ?? 0, at: mark.at ? formatMoment(mark.at, true) : '' })
    : '';
  // An icon with only a label is a warning, such as a high priority.
  const look =
    !mark.icon || mark.text || mark.count
      ? ''
      : `font-medium ${mark.tone ? TONES[mark.tone] : 'text-[var(--text-primary)]'}`;

  return (
    <span title={mark.text && label} className={`inline-flex min-w-0 items-center gap-1 tabular-nums ${look}`}>
      {mark.icon && <ModuleIcon name={mark.icon} className="size-3.5 shrink-0" />}
      {mark.text && label && <span className="sr-only">{label}</span>}
      <bdi className="min-w-0 break-words">{mark.text || label}</bdi>
    </span>
  );
}
