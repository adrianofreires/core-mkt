import { moduleText, t } from '../../../web/ui-kit';
import { CARD, H2, MUTED } from './look';
import type { PanelProps } from './panels';
import { RecordCell } from './RecordCell';
import { Shifts } from './asks/OutlookView';
import { TurnButtons } from './asks/Turns';
import type { Grid } from './types';

const AMOUNTS = ['money', 'number', 'decimal'];

/** A table that nobody changes, such as the services and the charges of a contract: sdk.PanelTable. */
export function TablePanel({ panel, start }: Pick<PanelProps, 'panel' | 'start'>) {
  const { columns, rows, foot = [], open } = panel.table ?? { columns: [], rows: [] };
  // A column of amounts goes to the end, with its title.
  const side = (at: number) =>
    rows.some(({ cells }) => AMOUNTS.includes(cells[at]?.kind)) ? 'text-end' : 'text-start';
  // On a phone, what is between the first column and the last one goes below them, on a line of its own.
  const stacks = columns.length > 2;
  const last = columns.findLastIndex(({ wide }) => !wide);
  const phone = (at: number) => {
    if (columns[at]?.wide) return 'max-sm:hidden';
    if (!stacks) return '';
    if (at === 0) return 'max-sm:min-w-0 max-sm:flex-1';

    return at < last
      ? 'max-sm:order-1 max-sm:basis-full max-sm:px-5 max-sm:pt-0 max-sm:text-xs max-sm:text-[var(--text-secondary)]'
      : 'max-sm:pe-5';
  };

  return (
    <section className={`${CARD} overflow-hidden`}>
      <h2 className={`${H2} px-5 pt-5 pb-3`}>{moduleText(panel.label)}</h2>
      {rows.length === 0 ? (
        <p className={`px-5 pb-5 text-sm ${MUTED}`}>{moduleText(panel.empty ?? '')}</p>
      ) : (
        <table className={`w-full text-sm ${stacks ? 'max-sm:block' : ''}`}>
          <thead className={stacks ? 'max-sm:hidden' : undefined}>
            <tr className={`border-b border-[var(--border-subtle)] text-xs ${MUTED}`}>
              {columns.map((column, at) => (
                <th
                  key={at}
                  scope="col"
                  className={`px-3 py-2 font-medium first:ps-5 last:pe-5 ${side(at)} ${phone(at)}`}
                >
                  {moduleText(column.label)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className={`divide-y divide-[var(--border-subtle)] ${stacks ? 'max-sm:block' : ''}`}>
            {rows.map((row, line) => (
              <tr key={line} className={`align-top ${stacks ? 'max-sm:flex max-sm:flex-wrap' : ''}`}>
                {row.cells.map((cell, at) => (
                  <td
                    key={at}
                    className={`px-3 py-3 first:ps-5 ${at === row.cells.length - 1 ? 'pe-5' : ''} ${side(at)} ${phone(at)}`}
                  >
                    <RecordCell cell={cell} statuses={[]} />
                    {at === 0 && (row.details || row.shifts) && <Details row={row} open={open} />}
                    {at === 0 && !!row.turns?.length && (
                      <div className="mt-2 max-sm:hidden">
                        <TurnButtons turns={row.turns} start={start} />
                      </div>
                    )}
                  </td>
                ))}
                {!!row.turns?.length && (
                  <td className="px-5 pb-3 sm:hidden max-sm:order-2 max-sm:basis-full">
                    <TurnButtons turns={row.turns} start={start} />
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {foot.length > 0 && (
        <dl className="space-y-1 border-t border-[var(--border-subtle)] px-5 py-3 text-sm">
          {foot.map(({ label, cell }) => (
            <div key={label} className="flex justify-between gap-4 font-medium">
              <dt>{moduleText(label)}</dt>
              <dd>
                <RecordCell cell={cell} statuses={[]} />
              </dd>
            </div>
          ))}
        </dl>
      )}
      {panel.hint && rows.length > 0 && (
        <p className={`border-t border-[var(--border-subtle)] px-5 py-3 text-xs ${MUTED}`}>{moduleText(panel.hint)}</p>
      )}
      {!!panel.turns?.length && (
        <div className="border-t border-[var(--border-subtle)] px-5 py-3">
          <TurnButtons turns={panel.turns} start={start} />
        </div>
      )}
    </section>
  );
}

function Details({ row: { details = [], shifts }, open }: { row: Grid['rows'][number]; open?: boolean }) {
  return (
    <details className="mt-1" open={open}>
      <summary className={`cursor-pointer text-xs underline underline-offset-4 ${MUTED}`}>
        {t('core.deal.details')}
      </summary>
      {details.length > 0 && (
        <dl className="mt-2 space-y-2">
          {details.map(({ label, cell }) => (
            <div key={label}>
              <dt className={`text-xs ${MUTED}`}>{moduleText(label)}</dt>
              <dd>
                <RecordCell cell={cell} statuses={[]} />
              </dd>
            </div>
          ))}
        </dl>
      )}
      {!!shifts?.length && (
        <div className="mt-3 max-w-md">
          <Shifts list={shifts} />
        </div>
      )}
    </details>
  );
}
