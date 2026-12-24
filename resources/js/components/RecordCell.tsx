import { Link } from '@inertiajs/react';
import {
  Avatar,
  ModuleIcon,
  Tag,
  Tooltip,
  formatDate,
  formatNumber,
  moduleText,
  t,
  type ModuleIconName,
  type TagColor,
} from '../../../web/ui-kit';

// The types of sdk/resource.go, as the server sends them. A Label or a Hint is the key of a text.

export interface Status {
  value: string;
  label: string;
  icon: ModuleIconName;
  tone: '' | 'positive' | 'warning' | 'danger';
}

export interface RecordTag {
  id: string;
  name: string;
  color: TagColor;
}

export interface Cell {
  kind: 'none' | 'person' | 'client' | 'status' | 'date' | 'hours' | 'tags';
  text?: string;
  label?: string;
  image?: string;
  href?: string;
  number?: number;
  days?: number;
  tags?: RecordTag[];
}

export interface Option {
  value: string;
  label?: string;
  text?: string;
  detail?: string;
  hint?: string;
}

/** What every screen of records receives. */
export interface RecordsProps {
  /** The address of the list. */
  path: string;
  /** The start of the keys of the module's texts, such as "projects.project." */
  texts: string;
  statuses: Status[] | null;
  canWrite: boolean;
}

export const optionText = (option: Option) => option.text ?? moduleText(option.label ?? '');

const TONES = {
  '': 'text-[var(--text-secondary)]',
  positive: 'text-[var(--status-positive)]',
  warning: 'text-[var(--status-warning)]',
  danger: 'text-[var(--status-danger)]',
};

export function StatusIcon({ status }: { status: Status }) {
  return <ModuleIcon name={status.icon} className={`size-[18px] shrink-0 ${TONES[status.tone]}`} />;
}

/** The icon of a status. In a list its name shows on hover, and always on phones, which have no hover. */
function StatusName({ status, compact }: { status: Status; compact: boolean }) {
  const name = moduleText(status.label);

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

/** Draws a value of a record. In a list it is compact, and clients have no links of their own. */
export function RecordCell({ cell, statuses, compact = false }: { cell: Cell; statuses: Status[]; compact?: boolean }) {
  const status = statuses.find(({ value }) => value === cell.text);
  switch (cell.kind) {
    case 'person':
    case 'client': {
      const name = cell.text ?? '';
      const content = (
        <span className="inline-flex min-w-0 max-w-full items-center gap-2 align-middle">
          <Avatar name={name} image={cell.image} square={cell.kind === 'client'} />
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
      return status ? <StatusName status={status} compact={compact} /> : null;
    case 'date': {
      const hint = due(cell.days);
      const late = (cell.days ?? 0) < 0;

      return (
        <span className="whitespace-nowrap tabular-nums">
          {formatDate(cell.text ?? '')}
          {hint && (
            <span
              className={`block text-xs ${late ? 'font-medium text-[var(--status-danger)]' : 'text-[var(--text-secondary)]'}`}
            >
              {hint}
            </span>
          )}
        </span>
      );
    }
    case 'hours':
      return (
        <span className="tabular-nums">
          {t('core.records.hours', { hours: formatNumber((cell.number ?? 0) / 60) })}
        </span>
      );
    case 'tags':
      return (
        <span className="flex flex-wrap gap-1.5">
          {cell.tags?.map((tag) => (
            <Tag key={tag.id} name={tag.name} color={tag.color} />
          ))}
        </span>
      );
    default:
      return <span className="text-[var(--text-secondary)]">{moduleText(cell.label ?? '')}</span>;
  }
}
