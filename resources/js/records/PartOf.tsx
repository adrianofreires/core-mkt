import { Link } from '@inertiajs/react';
import { ModuleIcon, moduleText, t } from '../../../web/ui-kit';
import { MUTED } from './look';
import { shareOf } from './parts';
import type { Row, Status, Whole } from './types';

/** What a part belongs to. Whoever does not see that record learns only its name. */
export function PartOf({ whole, texts, path }: { whole: Whole; texts: string; path?: string }) {
  const text = moduleText(`${texts}part_of`, { name: whole.title });

  return (
    <span className={`inline-flex max-w-full min-w-0 items-center gap-1 ${MUTED}`}>
      <ModuleIcon name="list-tree" className="size-3.5 shrink-0" />
      {path && whole.id ? (
        <Link href={`${path}/${whole.id}`} className="min-w-0 break-words underline underline-offset-4">
          <bdi>{text}</bdi>
        </Link>
      ) : (
        <bdi title={text} className={`min-w-0 ${path ? 'break-words' : 'truncate'}`}>
          {text}
        </bdi>
      )}
    </span>
  );
}

interface ShareProps {
  record: Pick<Row, 'parts'>;
  statuses: Status[];
  texts: string;
  /** Only the numbers, for a card. */
  short?: boolean;
}

/** How many parts are done. */
export function Share({ record, statuses, texts, short }: ShareProps) {
  const share = shareOf(record, statuses);
  if (!share) return null;
  const text = moduleText(`${texts}parts_share`, share);

  return (
    <span title={short ? text : undefined} className="inline-flex items-center gap-1 tabular-nums">
      <ModuleIcon name="list-tree" className="size-3.5 shrink-0" />
      {short && <span className="sr-only">{text}</span>}
      <span aria-hidden={short}>{short ? t('core.records.progress', share) : text}</span>
    </span>
  );
}
