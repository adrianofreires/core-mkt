import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconArrow,
  IconButton,
  IconTrash,
  ModuleIcon,
  Notice,
  SelectField,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { CARD, INPUT, MUTED } from '../records/look';
import { TONES } from '../records/RecordCell';
import { optionText, type Kind, type Option } from '../records/types';

interface One {
  value: string;
  name: string;
  kind: string;
  /** How many records have it. */
  used: number;
}

interface StatusesProps extends Kind {
  list: One[];
  kinds: Option[];
  most: number;
}

const LONGEST = 40;
const plain = (name: string) => name.trim().toLocaleLowerCase();

/** The statuses of a kind of record, for the whole agency. The first and the last one always exist. */
export default function RecordStatuses({ path, texts, statusEditor, list: saved, kinds, most }: StatusesProps) {
  const [list, setList] = useState(saved);
  const [moves, setMoves] = useState<Record<string, string>>({});
  const [removing, setRemoving] = useState<One>();
  const [target, setTarget] = useState('');
  const [tried, setTried] = useState(false);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  const put = (value: string, part: Partial<One>) =>
    setList(list.map((one) => (one.value === value ? { ...one, ...part } : one)));
  const swap = (at: number, by: number) => setList(list.with(at, list[at + by]).with(at + by, list[at]));
  const drop = (value: string) => setList(list.filter((one) => one.value !== value));
  // Its own records, and those that the person already sent to it here.
  const usedBy = (value: string) =>
    saved.filter((one) => (moves[one.value] ?? one.value) === value).reduce((sum, one) => sum + one.used, 0);
  const wrong = (one: One) => {
    if (!one.name.trim()) return t('core.statuses.name_missing');
    const taken = list.some((other) => other.value !== one.value && plain(other.name) === plain(one.name));

    return taken ? t('core.statuses.name_taken') : undefined;
  };

  const save = () => {
    setTried(true);
    if (busy || list.some(wrong)) return;
    setBusy(true);
    router.put(
      statusEditor ?? path,
      {
        seen: saved.map((one) => one.value),
        statuses: list.map(({ value, name, kind }) => ({ value, name, kind })),
        moves,
      },
      { onError: (errors) => setError(Object.values(errors)[0]), onFinish: () => setBusy(false) },
    );
  };

  return (
    <AgencyLayout title={moduleText(`${texts}statuses`)}>
      <div className="max-w-3xl space-y-4 text-start">
        <Link href={path} className={`inline-block text-sm underline ${MUTED}`}>
          {t('core.statuses.back')}
        </Link>
        <p className={`max-w-[70ch] text-sm ${MUTED}`}>{moduleText(`${texts}statuses_help`)}</p>
        {error && <Notice tone="danger">{error}</Notice>}
        <ol className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {list.map((one, at) => {
            const kind = kinds.find((option) => option.value === one.kind) ?? kinds[0];
            const fixed = at === 0 || at === list.length - 1;
            const problem = tried ? wrong(one) : undefined;

            return (
              <li
                key={one.value}
                className="grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 p-3 sm:grid-cols-[1.25rem_minmax(0,1fr)_13rem_7rem]"
              >
                {kind.icon && <ModuleIcon name={kind.icon} className={`size-[18px] ${TONES[kind.tone ?? '']}`} />}
                <input
                  aria-label={t('core.statuses.name', { number: at + 1 })}
                  aria-invalid={!!problem}
                  autoComplete="off"
                  autoFocus={!one.name}
                  maxLength={LONGEST}
                  value={one.name}
                  onChange={(event) => put(one.value, { name: event.target.value })}
                  className={`h-10 w-full max-md:h-11 ${INPUT}`}
                />
                {fixed ? (
                  <span
                    className={`px-3 text-sm max-sm:col-span-2 max-sm:col-start-2 max-sm:row-start-2 max-sm:px-0 ${MUTED}`}
                  >
                    {at === 0 ? t('core.statuses.first') : optionText(kind)}
                  </span>
                ) : (
                  <select
                    aria-label={t('core.statuses.kind', { name: one.name })}
                    value={one.kind}
                    onChange={(event) => put(one.value, { kind: event.target.value })}
                    className={`h-10 w-full max-md:h-11 max-sm:col-span-2 max-sm:col-start-2 max-sm:row-start-2 ${INPUT}`}
                  >
                    {/* The last one is the only status that ends the work. */}
                    {kinds.slice(0, -1).map((option) => (
                      <option key={option.value} value={option.value}>
                        {optionText(option)}
                      </option>
                    ))}
                  </select>
                )}
                <span className="flex justify-end max-sm:col-start-3 max-sm:row-start-1">
                  {!fixed && at > 1 && (
                    <IconButton label={t('core.statuses.up', { name: one.name })} onClick={() => swap(at, -1)}>
                      <IconArrow className="size-4 -rotate-90" />
                    </IconButton>
                  )}
                  {!fixed && at < list.length - 2 && (
                    <IconButton label={t('core.statuses.down', { name: one.name })} onClick={() => swap(at, 1)}>
                      <IconArrow className="size-4 rotate-90" />
                    </IconButton>
                  )}
                  {!fixed && (
                    <IconButton
                      label={t('core.statuses.remove', { name: one.name })}
                      onClick={() => {
                        if (usedBy(one.value) === 0) return drop(one.value);
                        setTarget('');
                        setRemoving(one);
                      }}
                    >
                      <IconTrash />
                    </IconButton>
                  )}
                </span>
                {problem && (
                  <p role="alert" className="col-start-2 text-xs text-[var(--status-danger)]">
                    {problem}
                  </p>
                )}
              </li>
            );
          })}
        </ol>
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" disabled={busy} onClick={save}>
            {t('core.records.save')}
          </Button>
          <Button
            disabled={list.length >= most}
            onClick={() => {
              setTried(false);
              setList(list.toSpliced(-1, 0, { value: `new-${Date.now()}`, name: '', kind: 'doing', used: 0 }));
            }}
          >
            {t('core.statuses.add')}
          </Button>
          <Button variant="ghost" onClick={() => router.visit(path)}>
            {t('core.form.cancel')}
          </Button>
        </div>
        <p className={`text-xs ${MUTED}`}>{t('core.statuses.limit', { count: most })}</p>
      </div>
      {removing && (
        <Dialog
          title={t('core.statuses.delete_question', { name: removing.name })}
          onClose={() => setRemoving(undefined)}
        >
          <SelectField
            label={moduleText(`${texts}statuses_used`, { count: usedBy(removing.value) })}
            value={target}
            onChange={(event) => setTarget(event.target.value)}
          >
            <option value="">{t('core.records.choose')}</option>
            {list
              .filter((one) => one.value !== removing.value && one.name.trim())
              .map((one) => (
                <option key={one.value} value={one.value}>
                  {one.name}
                </option>
              ))}
          </SelectField>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setRemoving(undefined)}>
              {t('core.records.keep')}
            </Button>
            <Button
              variant="danger"
              disabled={!target}
              onClick={() => {
                // What was going to the one that leaves goes to the new target too.
                const kept = Object.entries(moves).map(([from, to]) => [from, to === removing.value ? target : to]);
                setMoves({ ...Object.fromEntries(kept), [removing.value]: target });
                drop(removing.value);
                setRemoving(undefined);
              }}
            >
              {t('core.statuses.delete_move')}
            </Button>
          </div>
        </Dialog>
      )}
    </AgencyLayout>
  );
}
