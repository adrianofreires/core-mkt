import { useImperativeHandle, useState, type Ref } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, moduleText, t } from '../../../../web/ui-kit';
import { Refusal } from '../../files/files';
import { CARD, H2, MUTED } from '../look';
import { RecordCell } from '../RecordCell';
import type { Field, Kind, Row } from '../types';
import { NewDrawer } from './NewDrawer';
import { Small } from './Picture';
import type { Tray } from './review';
import { copyFile, type Held } from './useItems';

/** The records of another module about this one: sdk.Resource.Beside. */
export interface BesideOf extends Kind {
  rows: Row[];
  total: number;
  form?: Field[];
  tray?: Tray;
}

export interface BesideHandle {
  /** Creates a record that starts with a copy of a file of this one. */
  withFile: (id: string) => void;
}

/** The records of another module that belong to this one, such as the pieces of a task. */
export function Beside({ kind, ref }: { kind: BesideOf; ref?: Ref<BesideHandle> }) {
  const { rows, total, texts, path, statuses } = kind;
  const child = path.split('/').at(-1)!;
  const [drawer, setDrawer] = useState<{ fields: Field[]; tray: Tray; start?: Held[] }>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const open = (start?: Held[]) => {
    const url = new URL(window.location.href);
    url.searchParams.set('new', child);
    router.visit(url, {
      only: ['beside'],
      preserveState: true,
      preserveScroll: true,
      preserveUrl: true,
      onSuccess: ({ props }) => {
        const now = (props.beside as BesideOf[] | undefined)?.find((one) => one.path === path);
        if (now?.form && now.tray) setDrawer({ fields: now.form, tray: now.tray, start });
      },
      onFinish: () => setBusy(false),
    });
  };
  useImperativeHandle(ref, () => ({
    withFile: (id) => {
      setError('');
      setBusy(true);
      copyFile(id)
        .then((held) => open([held]))
        .catch((wrong: unknown) => {
          setBusy(false);
          setError(wrong instanceof Refusal ? wrong.message : t('core.reviews.copy_failed'));
        });
    },
  }));

  return (
    <section aria-label={moduleText(`${texts}title`)} className={`${CARD} space-y-3 p-5`}>
      <div className="flex min-h-9 items-center justify-between gap-3">
        <h2 className={H2}>
          {moduleText(`${texts}title`)}
          {total > 0 && <span className={`ms-2 text-xs font-normal tabular-nums ${MUTED}`}>{total}</span>}
        </h2>
        {kind.creates && (
          <Button disabled={busy} onClick={() => open()}>
            {moduleText(`${texts}create`)}
          </Button>
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      {rows.length === 0 ? (
        <p className={`text-sm ${MUTED}`}>{moduleText(`${texts}none`)}</p>
      ) : (
        <ul className="divide-y divide-[var(--border-subtle)]">
          {rows.map((row) => (
            <li key={row.id} className="relative flex items-center gap-3 py-2.5 hover:bg-[var(--surface-subtle)]">
              <Small src={row.cover} className="h-14 w-12" />
              <span className="min-w-0 flex-1">
                <Link
                  href={row.href ?? `${path}/${row.id}`}
                  className="block text-sm font-medium break-words after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-[var(--accent-solid)]"
                >
                  <bdi>{row.title}</bdi>
                </Link>
                {row.within && <span className={`block text-xs ${MUTED}`}>{row.within}</span>}
              </span>
              {row.cells
                .filter((cell) => cell.kind === 'status')
                .map((cell, at) => (
                  <RecordCell key={at} cell={cell} statuses={statuses ?? []} compact />
                ))}
            </li>
          ))}
        </ul>
      )}
      {total > rows.length && (
        <p className={`text-xs ${MUTED}`}>{t('core.reviews.beside_more', { count: total - rows.length })}</p>
      )}
      {drawer && (
        <NewDrawer
          kind={kind}
          fields={drawer.fields}
          tray={drawer.tray}
          start={drawer.start}
          onClose={() => setDrawer(undefined)}
        />
      )}
    </section>
  );
}
