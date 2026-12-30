import { useEffect, useMemo, useState } from 'react';
import { usePage } from '@inertiajs/react';
import { Button, Drawer, Notice, formatDateTime, t, type PaperField } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { MUTED } from '../look';
import { changesOf } from './changes';
import { load, type PaperVersion } from './paper';

interface VersionsDrawerProps {
  /** Of the text. */
  address: string;
  fields: PaperField[];
  /** Absent for whoever may not go back to a text. */
  onUse?: (body: string) => void;
  onClose: () => void;
}

/** Every text that somebody saved, what each one changed, and the way back to it. */
export function VersionsDrawer({ address, fields, onUse, onClose }: VersionsDrawerProps) {
  const { user } = usePage<SharedProps>().props;
  const [versions, setVersions] = useState<PaperVersion[]>();
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState(0);
  useEffect(() => {
    load<{ versions: PaperVersion[] }>(`${address}/versions`)
      .then((answer) => setVersions(answer.versions.toSorted((a, b) => b.revision - a.revision)))
      .catch(() => setFailed(true));
  }, [address]);

  return (
    <Drawer title={t('core.paper.versions')} onClose={onClose}>
      {failed && <Notice tone="danger">{t('core.paper.failed')}</Notice>}
      {!versions && !failed && (
        <p role="status" className={`text-sm ${MUTED}`}>
          {t('core.paper.loading')}
        </p>
      )}
      <ol className="divide-y divide-[var(--border-subtle)]">
        {versions?.map((version, at) => (
          <li key={version.revision} className="py-3 first:pt-0">
            <button
              type="button"
              aria-expanded={open === at}
              onClick={() => setOpen(open === at ? -1 : at)}
              className="flex min-h-11 w-full flex-wrap items-center justify-between gap-x-3 rounded-md text-start text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <span>
                <bdi className="font-medium">{version.author || t('core.paper.someone')}</bdi>
                {at === 0 && <span className={`ms-2 text-xs ${MUTED}`}>{t('core.paper.version_now')}</span>}
              </span>
              <span className={`text-xs tabular-nums ${MUTED}`}>{formatDateTime(version.at, user.timeZone)}</span>
            </button>
            {open === at && (
              <Changes
                before={versions[at + 1]?.body}
                after={version.body}
                fields={fields}
                onUse={at > 0 && version.body ? onUse : undefined}
              />
            )}
          </li>
        ))}
      </ol>
    </Drawer>
  );
}

interface ChangesProps {
  before?: string;
  after: string;
  fields: PaperField[];
  onUse?: (body: string) => void;
}

function Changes({ before, after, fields, onUse }: ChangesProps) {
  const changes = useMemo(
    () => (before === undefined ? [] : changesOf(before, after, fields)),
    [before, after, fields],
  );

  return (
    <div className="mt-2 space-y-3 rounded-md bg-[var(--surface-subtle)] p-3 text-sm">
      {before === undefined ? (
        <p>{t('core.paper.first_text')}</p>
      ) : (
        changes.length === 0 && <p>{t('core.paper.only_looks')}</p>
      )}
      {changes.map(({ under, parts }, at) => (
        <div key={at} className="space-y-1">
          {under && under !== changes[at - 1]?.under && <p className={`text-xs font-medium ${MUTED}`}>{under}</p>}
          <p dir="auto" className="break-words">
            {parts.map(({ text, is }, index) =>
              is === 'same' ? (
                text
              ) : is === 'out' ? (
                <del key={index} className="bg-[var(--status-danger-soft)]">
                  {text}
                </del>
              ) : (
                <ins key={index} className="bg-[var(--status-positive-soft)] font-medium no-underline">
                  {text}
                </ins>
              ),
            )}
          </p>
        </div>
      ))}
      {onUse && <Button onClick={() => onUse(after)}>{t('core.paper.go_back')}</Button>}
    </div>
  );
}
