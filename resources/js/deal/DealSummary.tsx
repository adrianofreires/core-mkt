import { Fragment } from 'react';
import {
  charges,
  formatDate,
  formatMoney,
  formatNumber,
  monthly,
  sumOf,
  t,
  addMonths,
  type Charge,
  type Deal,
  type Span,
  totalOf,
} from '../../../web/ui-kit';
import { CARD, GROUP, H2, MUTED } from '../records/look';
import { counted, piecesOf } from './deal';

const FIRST = 6;

function about(charge: Charge): string {
  if (charge.of)
    return charge.of > 1
      ? t('core.deal.part', { number: charge.number ?? 0, of: charge.of })
      : t('core.deal.bill_once');

  return charge.partial ? t('core.deal.partial') : t('core.deal.regular');
}

/** What the agency will charge, calculated while somebody writes. It has the same rules as the server. */
export function DealSummary({ deal: typed, span, currency }: { deal: Deal; span: Span; currency: string }) {
  const deal = counted(typed);
  const month = sumOf(deal, 'month');
  const once = sumOf(deal, 'once');
  const shares = deal.lines.filter((line) => line.bill === 'share' && line.percent > 0);
  const others = [
    { key: 'core.deal.per_month', amount: sumOf(deal, 'month', 'others') },
    { key: 'core.deal.one_time', amount: sumOf(deal, 'once', 'others') },
  ] as const;
  const total = span.start ? totalOf(deal, span) : null;
  // Without an end there is no total, and the first ones are enough.
  const until = span.start ? addMonths(span.start, 12) : '';
  const regular = span.end ? monthly(deal, span) : [];
  const partial = regular.filter((charge) => charge.partial).length;
  const next = span.start ? charges(deal, span, until).slice(0, FIRST) : [];
  const money = (amount: number) => formatMoney(amount, currency);
  const line = (name: string, value: string, strong = false) => (
    <div
      className={`flex justify-between gap-3 ${strong ? 'border-t border-[var(--border-subtle)] pt-2 font-semibold' : ''}`}
    >
      <dt>{name}</dt>
      <dd className="tabular-nums">{value}</dd>
    </div>
  );

  return (
    <aside aria-labelledby="deal-summary" className={`${CARD} space-y-4 p-5 text-sm lg:sticky lg:top-4`}>
      <h2 id="deal-summary" className={H2}>
        {t('core.deal.summary')}
      </h2>
      {!month && !once && !shares.length && !others.some(({ amount }) => amount) ? (
        <p className={MUTED}>{t('core.deal.summary_empty')}</p>
      ) : (
        <>
          <dl className="space-y-2">
            {month > 0 && line(t(`core.deal.every_${deal.every}` as 'core.deal.every_1'), money(month * deal.every))}
            {once > 0 && line(t('core.deal.bill_once'), money(once))}
            {shares.map((share, at) => (
              <Fragment key={at}>
                {line(
                  t('core.deal.bill_share'),
                  t('core.deal.percent', { percent: formatNumber(share.percent / 100) }),
                )}
              </Fragment>
            ))}
            {total !== null &&
              total > 0 &&
              line(t('core.deal.total', { day: formatDate(span.end) }), money(total), true)}
          </dl>
          <div className={`space-y-1 text-xs ${MUTED}`}>
            {piecesOf(deal) > 0 && <p>{t('core.deal.pieces_sum', { count: piecesOf(deal) })}</p>}
            {regular.length > 0 && <p>{t('core.deal.count', { count: regular.length, partial })}</p>}
            {!span.end && span.start && month > 0 && <p>{t('core.deal.no_total')}</p>}
            {shares.length > 0 && <p>{t('core.deal.shares_out')}</p>}
          </div>
          {others.some(({ amount }) => amount) && (
            <div className="space-y-1 rounded-md bg-[var(--surface-subtle)] p-3 text-xs">
              <p>{t('core.deal.others_out')}</p>
              {others.map(
                ({ key, amount }) =>
                  amount > 0 && (
                    <p key={key} className="font-semibold tabular-nums">
                      {t(key, { amount: money(amount) })}
                    </p>
                  ),
              )}
            </div>
          )}
          {next.length > 0 && (
            <div className="space-y-2">
              <h3 className={GROUP}>{t('core.deal.first_charges')}</h3>
              <ol className="space-y-1.5 text-xs tabular-nums">
                {next.map((charge, at) => (
                  <li key={at} className="flex gap-3">
                    <span>{charge.due ? formatDate(charge.due) : '—'}</span>
                    <span className={`flex-1 ${MUTED}`}>{about(charge)}</span>
                    <span>{money(charge.amount)}</span>
                  </li>
                ))}
              </ol>
              <p className={`text-xs ${MUTED}`}>{t('core.deal.forecast')}</p>
            </div>
          )}
        </>
      )}
    </aside>
  );
}
