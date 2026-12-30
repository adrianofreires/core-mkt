import { useState } from 'react';
import { Button, formatMonth, formatPercent, moduleText, t } from '../../../../web/ui-kit';
import { GROUP, MUTED } from '../look';
import { TONES } from '../RecordCell';
import type { IndexSpan } from '../types';

/** What a search answers about one index: handlers/records/indices.go. */
export interface FoundIndex {
  name: string;
  publisher: string;
  texts: string;
  result: 'found' | 'late' | 'busy' | 'down';
  last?: string;
  run?: IndexRun;
  /** The same number of months, up to the last one that is out. */
  back?: IndexRun;
}

export interface IndexRun {
  from: string;
  to: string;
  months: { month: string; rate: number }[];
  /** In hundredths of a percent, and as a field takes it. */
  percent: number;
  value: string;
  missing?: string;
  source: string;
}

/** Asks the server for the indices of a form. It knows which ones. */
export async function searchIndices(address: string, body: object = {}): Promise<FoundIndex[]> {
  const answer = await fetch(address, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(body),
  });
  if (!answer.ok) throw new Error(`The search answered ${answer.status}`);

  return ((await answer.json()) as { indices: FoundIndex[] }).indices;
}

/** 2026-03 as 03/2026, as in the source of a number. */
const short = (month: string) => month.split('-').reverse().join('/');

interface IndexFieldProps {
  spans: IndexSpan[];
  /** The last month that the number uses, or nothing. */
  value: string;
  /** The percentage now, in a form about one record. Without it, each record takes its own. */
  percent?: string;
  search: () => Promise<FoundIndex[]>;
  onChange: (value: string[]) => void;
  /** Writes the number that came, and where it came from. */
  onUse: (run: IndexRun) => void;
}

/** A button that searches a price index: sdk.FieldIndex. Nothing leaves before somebody presses it. */
export function IndexField({ spans, value, percent, search, onChange, onUse }: IndexFieldProps) {
  const [found, setFound] = useState<FoundIndex[]>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const one = percent !== undefined;
  const { name, texts, from, to } = spans[0];

  const use = (run: IndexRun) => {
    onUse(run);
    onChange([run.to]);
  };
  const press = () => {
    setBusy(true);
    setFailed(false);
    if (!one) onChange([]); // The same month again would change nothing, and the numbers may be others.
    search()
      .then((all) => {
        setFound(all);
        const first = all[0];
        if (one) {
          if (first?.run && !first.run.missing) use(first.run);
        } else {
          const last = all
            .map((index) => index.last ?? '')
            .sort()
            .at(-1);
          onChange(last ? [last] : []);
        }
      })
      .catch(() => setFailed(true))
      .finally(() => setBusy(false));
  };
  const now = found?.[0];
  const used = [now?.run, now?.back].find((run) => run && !run.missing && run.to === value);

  return (
    <section className="space-y-3 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] p-4 text-start text-sm">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className={GROUP}>{moduleText(`${texts}${one ? 'title' : 'title_many'}`, { name })}</h3>
          <p className={`text-xs ${MUTED}`}>
            {one ? t('core.indices.months', { from: short(from), to: short(to) }) : t('core.indices.own_months')}
          </p>
        </div>
        <Button disabled={busy} onClick={press}>
          {busy ? t('core.indices.searching') : found ? t('core.indices.again') : t('core.indices.search')}
        </Button>
      </div>
      <div role="status" className="space-y-3 empty:hidden">
        {failed && <p className={TONES.danger}>{t('core.indices.failed')}</p>}
        {!failed &&
          found
            ?.filter((index) => index.result === 'busy' || index.result === 'down')
            .slice(0, 1)
            .map((index) => (
              <p key={index.name} className={TONES.danger}>
                {index.result === 'busy' ? t('core.indices.busy') : moduleText(`${index.texts}down`)}
              </p>
            ))}
        {!failed && one && now?.run?.missing && !used && <Late index={now} onUse={use} />}
        {!failed && one && now && used && <Total index={now} run={used} percent={percent} />}
        {!failed && !one && found && <Many found={found} />}
      </div>
    </section>
  );
}

function Late({ index, onUse }: { index: FoundIndex; onUse: (run: IndexRun) => void }) {
  const { back } = index;

  return (
    <>
      <p className={TONES.warning}>
        {t('core.indices.late', { name: index.name, month: formatMonth(index.run!.missing!) })}{' '}
        {!back && t('core.indices.late_wait')}
      </p>
      {back && (
        <Button onClick={() => onUse(back)}>{t('core.indices.use_until', { month: formatMonth(back.to) })}</Button>
      )}
    </>
  );
}

function Total({ index, run, percent }: { index: FoundIndex; run: IndexRun; percent?: string }) {
  if (Number(percent) !== Number(run.value)) return <p className={MUTED}>{t('core.indices.changed')}</p>;

  return (
    <>
      <p>
        <strong className="font-semibold">
          {t('core.indices.total', {
            percent: formatPercent(run.percent),
            from: short(run.from),
            to: short(run.to),
          })}
        </strong>{' '}
        <span className={MUTED}>{moduleText(`${index.texts}told`, { publisher: index.publisher })}</span>
      </p>
      <details>
        <summary className="cursor-pointer font-medium">{t('core.indices.see', { count: run.months.length })}</summary>
        <table className="mt-2 w-full max-w-xs tabular-nums">
          <thead className={`text-xs ${MUTED}`}>
            <tr>
              <th scope="col" className="py-1 text-start font-normal">
                {t('core.indices.month')}
              </th>
              <th scope="col" className="py-1 text-end font-normal">
                {t('core.indices.rate')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--border-subtle)]">
            {run.months.map(({ month, rate }) => (
              <tr key={month}>
                <td className="py-1">{short(month)}</td>
                <td className="py-1 text-end">{formatPercent(rate)}</td>
              </tr>
            ))}
            <tr className="font-semibold">
              <td className="py-1">{t('core.indices.together')}</td>
              <td className="py-1 text-end">{formatPercent(run.percent)}</td>
            </tr>
          </tbody>
        </table>
        <p className={`mt-2 text-xs ${MUTED}`}>{t('core.indices.multiply')}</p>
      </details>
    </>
  );
}

function Many({ found }: { found: FoundIndex[] }) {
  const answered = found.filter((index) => index.result === 'found' || index.result === 'late');

  return (
    <>
      {answered.length > 0 && (
        <ul className="space-y-1">
          {answered.map(({ name, last }) => (
            <li key={name}>
              {last ? t('core.indices.until', { name, month: formatMonth(last) }) : t('core.indices.none', { name })}
            </li>
          ))}
        </ul>
      )}
      {answered.some((index) => index.result === 'late') && (
        <p className={TONES.warning}>{t('core.indices.late_many')}</p>
      )}
    </>
  );
}
