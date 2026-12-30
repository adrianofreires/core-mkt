import { Link } from '@inertiajs/react';
import { ProgressBar, currencyName, formatMoney, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { NoteLine } from '../records/asks/OutlookView';
import { dayAs } from '../records/boards/days';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED } from '../records/look';
import type { Kind, Said, Tone } from '../records/types';

/** What the records of a kind add up to, in one currency: sdk.Sums. */
interface Sums {
  currency: string;
  currencies: string[];
  totals: { label: string; amount: number; about: Said }[];
  trend?: Trend;
  shares: Shares[];
  waiting: Waiting[];
}

interface Trend {
  label: string;
  points: { day: string; amount: number }[];
  steps: { label: string; amount: number }[];
}

interface Shares {
  label: string;
  parts: { label?: string; text?: string; amount: number; percent: number }[];
  note?: Said;
}

interface Waiting {
  id: string;
  title: string;
  of?: string;
  why: Said;
  tone?: Tone;
  to: string;
  href: string;
}

/** The page with the sums of the records of a module: sdk.Overview. */
export default function RecordOverview({ path, texts, module, sums }: Kind & { sums: Sums }) {
  const { currency, currencies, totals, trend, shares, waiting } = sums;
  useFresh(['sums'], module);

  return (
    <AgencyLayout
      title={moduleText(`${texts}overview_title`)}
      subtitle={moduleText(`${texts}overview_about`)}
      actions={currencies.length > 1 && <Currencies all={currencies} now={currency} path={path} />}
    >
      <div className="space-y-4 text-start">
        <Link href={path} className={`inline-block text-sm underline-offset-4 hover:underline ${MUTED}`}>
          {t('core.overview.back')}
        </Link>
        <dl className="grid gap-4 sm:grid-cols-3">
          {totals.map((total) => (
            <div key={total.label} className={`${CARD} p-4`}>
              <dt className={`text-xs ${MUTED}`}>{moduleText(total.label)}</dt>
              <dd className="mt-1 text-xl font-semibold tabular-nums">{formatMoney(total.amount, currency)}</dd>
              <dd className={`mt-0.5 text-xs ${MUTED}`}>{moduleText(total.about.key, total.about.values)}</dd>
            </div>
          ))}
        </dl>
        <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <div className="space-y-4">
            {trend && <TrendCard trend={trend} currency={currency} />}
            {shares.map((one) => (
              <SharesCard key={one.label} shares={one} currency={currency} />
            ))}
          </div>
          <div className="space-y-4">
            <section className={CARD}>
              <h2 className={`px-4 pt-4 pb-2 ${H2}`}>{t('core.overview.waiting')}</h2>
              {waiting.length === 0 && <p className={`px-4 pb-4 text-sm ${MUTED}`}>{t('core.overview.nothing')}</p>}
              <ul className="divide-y divide-[var(--border-subtle)]">
                {waiting.map((one) => (
                  <li key={`${one.id} ${one.why.key}`}>
                    <Link
                      href={one.href}
                      className="block space-y-0.5 px-4 py-3 text-sm -outline-offset-2 hover:bg-[var(--surface-subtle)]"
                    >
                      {one.of && <bdi className={`block text-xs break-words ${MUTED}`}>{one.of}</bdi>}
                      <bdi className="block font-medium break-words">{one.title}</bdi>
                      <NoteLine note={{ ...one.why, tone: one.tone }} />
                      <span className="block text-xs underline underline-offset-4">{moduleText(one.to)}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
            <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}overview_help`)}</p>
          </div>
        </div>
      </div>
    </AgencyLayout>
  );
}

function Currencies({ all, now, path }: { all: string[]; now: string; path: string }) {
  return (
    <nav
      aria-label={t('core.overview.currency')}
      className="inline-flex flex-wrap rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
    >
      {all.map((currency) => (
        <Link
          key={currency}
          href={`${path}/overview?currency=${currency}`}
          preserveScroll
          aria-current={currency === now ? 'true' : undefined}
          className={`inline-flex min-h-[34px] items-center rounded px-2.5 text-[13px] first-letter:uppercase max-md:min-h-11 ${
            currency === now ? 'bg-[var(--surface-subtle)] font-medium' : `hover:text-[var(--text-primary)] ${MUTED}`
          }`}
        >
          {currencyName(currency)}
        </Link>
      ))}
    </nav>
  );
}

const monthOf = (day: string) => dayAs(day, { month: 'short', year: 'numeric' });

function TrendCard({ trend: { label, points, steps }, currency }: { trend: Trend; currency: string }) {
  const most = Math.max(1, ...points.map(({ amount }) => amount));
  const last = points.length - 1;
  const signed = (amount: number) =>
    amount === 0 ? formatMoney(0, currency) : `${amount > 0 ? '+' : '−'} ${formatMoney(Math.abs(amount), currency)}`;

  return (
    <section className={`${CARD} space-y-4 p-4`}>
      <h2 className={H2}>{moduleText(label)}</h2>
      {/* The numbers are in the list below, which everybody can read. Time runs to the right in every language. */}
      <div aria-hidden="true" dir="ltr" className="rtl-physical-surface">
        <div className="flex h-40 items-stretch gap-1 border-b border-[var(--border-strong)]">
          {points.map(({ day, amount }, at) => (
            <div key={day} className="group relative flex min-w-0 flex-1 items-end justify-center">
              <div
                className="w-full max-w-8 rounded-t bg-[var(--accent-solid)] group-hover:opacity-80"
                style={{ height: `${(amount / most) * 100}%` }}
              />
              <span
                className={`pointer-events-none absolute top-0 z-10 hidden rounded-md border border-[var(--border-strong)] bg-[var(--surface-elevated)] px-2 py-1 text-xs whitespace-nowrap shadow-[var(--shadow-lg)] group-hover:block ${
                  at < 2 ? 'start-0' : at > last - 2 ? 'end-0' : ''
                }`}
              >
                <span className={`block ${MUTED}`}>{at === last ? t('core.overview.today') : monthOf(day)}</span>
                <span className="font-medium tabular-nums">{formatMoney(amount, currency)}</span>
              </span>
            </div>
          ))}
        </div>
        <div className="mt-1 flex gap-1">
          {points.map(({ day }) => (
            <span key={day} className={`min-w-0 flex-1 truncate text-center text-[10px] sm:text-xs ${MUTED}`}>
              {dayAs(day, { month: 'short' }).replace('.', '')}
            </span>
          ))}
        </div>
      </div>
      <details className="text-sm">
        <summary className="cursor-pointer">{t('core.overview.numbers')}</summary>
        <dl className="mt-2 space-y-1">
          {points.map(({ day, amount }, at) => (
            <div key={day} className="flex justify-between gap-3">
              <dt className={MUTED}>{at === last ? t('core.overview.today') : monthOf(day)}</dt>
              <dd className="tabular-nums">{formatMoney(amount, currency)}</dd>
            </div>
          ))}
        </dl>
      </details>
      <dl className="space-y-1.5 border-t border-[var(--border-subtle)] pt-3 text-sm">
        <div className="flex justify-between gap-3">
          <dt>{t('core.overview.in', { month: monthOf(points[0].day) })}</dt>
          <dd className="tabular-nums">{formatMoney(points[0].amount, currency)}</dd>
        </div>
        {steps.map((step) => (
          <div key={step.label} className="flex justify-between gap-3">
            <dt className={MUTED}>{moduleText(step.label)}</dt>
            <dd className="whitespace-nowrap tabular-nums">
              <bdi dir="ltr">{signed(step.amount)}</bdi>
            </dd>
          </div>
        ))}
        <div className="flex justify-between gap-3 font-semibold">
          <dt>{t('core.overview.today')}</dt>
          <dd className="tabular-nums">{formatMoney(points[last].amount, currency)}</dd>
        </div>
      </dl>
    </section>
  );
}

function SharesCard({ shares: { label, parts, note }, currency }: { shares: Shares; currency: string }) {
  return (
    <section className={`${CARD} space-y-3 p-4`}>
      <h2 className={H2}>{moduleText(label)}</h2>
      {parts.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.overview.no_amount')}</p>}
      <ul className="space-y-3">
        {parts.map((part, at) => (
          <li key={at} className="space-y-1 text-sm">
            <p className="flex flex-wrap justify-between gap-x-3">
              <bdi className="min-w-0 break-words">{part.text || moduleText(part.label ?? '')}</bdi>
              <span className="ms-auto tabular-nums">
                {formatMoney(part.amount, currency)} <span className={MUTED}>{part.percent}%</span>
              </span>
            </p>
            <ProgressBar value={part.percent} />
          </li>
        ))}
      </ul>
      {note && (
        <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">{moduleText(note.key, note.values)}</p>
      )}
    </section>
  );
}
