import { Link, router } from '@inertiajs/react';
import { ProgressBar, currencyName, formatMoney, moduleText, t } from '../../../web/ui-kit';
import { PageLinks } from '../hours/PageLinks';
import type { Page } from '../hours/types';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { NoteLine } from '../records/asks/OutlookView';
import { dayAs } from '../records/boards/days';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../records/look';
import { TONES } from '../records/RecordCell';
import {
  ChoiceField,
  Says,
  SignedMoney,
  StatementCard,
  type Say,
  type Statement,
  type SumsChoice,
} from '../records/Statements';
import type { Kind, Said, Tone } from '../records/types';

/** What the records of a kind add up to, in one currency: sdk.Sums. */
interface Sums {
  currency: string;
  currencies: string[];
  start?: Say;
  choices?: SumsChoice[];
  says?: Say[];
  totals: { label: string; amount: number; about: Said; tone?: Tone; go?: { label: Said; href: string } }[];
  note?: Said;
  statements?: Statement[];
  trend?: Trend;
  shares: Shares[];
  waiting: Waiting[];
  waiting_label?: string;
  waiting_note?: Said;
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
  amount?: number;
  to: string;
  href: string;
}

interface RecordOverviewProps extends Kind {
  sums: Sums;
  /** The lists that share a page of the menu with this one, and its name. */
  pages?: Page[];
  heading?: string;
}

/** The page with the sums of the records of a module: sdk.Overview. */
export default function RecordOverview({ sums, pages, heading, ...kind }: RecordOverviewProps) {
  const { path, texts, module } = kind;
  const { currency, currencies, start, choices = [], says = [], totals, note, statements = [] } = sums;
  useFresh(['sums'], module);
  const ways = statements.flatMap((one) => one.ways ?? []);
  // The address of the page with something else chosen. What is usual stays out of it.
  const at = (changed: Record<string, string>) => {
    const chosen = Object.fromEntries([...choices, ...ways].map(({ name, value }) => [name, value]));
    const now = { ...chosen, currency: currencies.length > 1 ? currency : '', ...changed };
    const query = new URLSearchParams(Object.entries(now).filter(([, value]) => value)).toString();

    return `${path}/overview${query && `?${query}`}`;
  };
  const picker = currencies.length > 1 && (
    <Segments
      label={t('core.overview.currency')}
      all={currencies.map((one) => ({ value: one, name: currencyName(one), href: at({ currency: one }) }))}
      now={currency}
    />
  );
  const statement = (one: Statement) => (
    <StatementCard
      key={one.label.key}
      statement={one}
      currency={currency}
      waysAs={({ name, label, options, value }) => (
        <Segments
          label={moduleText(label)}
          all={options.map((option) => ({
            value: option.value,
            name: option.text || moduleText(option.label ?? ''),
            href: at({ [name]: option.value }),
          }))}
          now={value}
        />
      )}
    />
  );

  return (
    <AgencyLayout
      title={moduleText(heading ?? `${texts}overview_title`)}
      subtitle={moduleText(`${texts}overview_about`)}
      actions={
        pages && !start && kind.creates && !kind.inline ? (
          <Link href={`${path}/new`} className={PRIMARY_LINK}>
            {moduleText(`${texts}create`)}
          </Link>
        ) : (
          !pages && picker
        )
      }
    >
      <div className="space-y-4 text-start">
        {pages ? (
          <PageLinks pages={pages} current={`${path}/overview`} />
        ) : (
          <Link href={path} className={`inline-block text-sm underline-offset-4 hover:underline ${MUTED}`}>
            {t('core.overview.back')}
          </Link>
        )}
        {start ? (
          <section className={`${CARD} space-y-4 p-6`}>
            <p className="max-w-prose text-sm">{moduleText(start.text.key, start.text.values)}</p>
            {start.go && (
              <Link href={start.go.href} className={`inline-block ${PRIMARY_LINK}`}>
                {moduleText(start.go.label.key, start.go.label.values)}
              </Link>
            )}
          </section>
        ) : (
          <>
            {(choices.length > 0 || (pages && picker)) && (
              <div className="flex flex-wrap items-end gap-3">
                {choices.map((choice) => (
                  <ChoiceField
                    key={choice.name}
                    choice={choice}
                    onChange={(value) => router.get(at({ [choice.name]: value }), {}, { preserveScroll: true })}
                  />
                ))}
                {pages && picker}
              </div>
            )}
            {says.length > 0 && <Says says={says} />}
            <dl className={`grid gap-4 ${totals.length === 4 ? 'sm:grid-cols-2 xl:grid-cols-4' : 'sm:grid-cols-3'}`}>
              {totals.map((total) => (
                <div key={total.label} className={`${CARD} p-4`}>
                  <dt className={`text-xs ${MUTED}`}>{moduleText(total.label)}</dt>
                  <dd className="mt-1 text-xl font-semibold tabular-nums">
                    {total.go ? (
                      <Link href={total.go.href} className="underline-offset-4 hover:underline">
                        {formatMoney(total.amount, currency)}
                      </Link>
                    ) : (
                      formatMoney(total.amount, currency)
                    )}
                  </dd>
                  <dd className={`mt-0.5 text-xs ${TONES[total.tone ?? '']}`}>
                    {moduleText(total.about.key, total.about.values)}
                  </dd>
                </div>
              ))}
            </dl>
            {note && <p className={`text-xs ${MUTED}`}>{moduleText(note.key, note.values)}</p>}
            <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
              <div className="space-y-4">
                {statements.filter((one) => !one.aside).map(statement)}
                {sums.trend && <TrendCard trend={sums.trend} currency={currency} />}
                {sums.shares.map((one) => (
                  <SharesCard key={one.label} shares={one} currency={currency} />
                ))}
              </div>
              <div className="space-y-4">
                <WaitingCard sums={sums} />
                {statements.filter((one) => one.aside).map(statement)}
                <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}overview_help`)}</p>
              </div>
            </div>
          </>
        )}
      </div>
    </AgencyLayout>
  );
}

function WaitingCard({ sums }: { sums: Sums }) {
  const { waiting, waiting_label: label, waiting_note: note, currency } = sums;

  return (
    <section className={CARD}>
      <h2 className={`px-4 pt-4 pb-2 ${H2}`}>{label ? moduleText(label) : t('core.overview.waiting')}</h2>
      {waiting.length === 0 && <p className={`px-4 pb-4 text-sm ${MUTED}`}>{t('core.overview.nothing')}</p>}
      <ul className="divide-y divide-[var(--border-subtle)]">
        {waiting.map((one) => (
          <li key={`${one.id} ${one.why.key}`}>
            <Link
              href={one.href}
              className="block space-y-0.5 px-4 py-3 text-sm -outline-offset-2 hover:bg-[var(--surface-subtle)]"
            >
              {one.of && <bdi className={`block text-xs break-words ${MUTED}`}>{one.of}</bdi>}
              <span className="flex items-start justify-between gap-x-3 font-medium">
                <bdi className="min-w-0 break-words">{one.title}</bdi>
                {one.amount !== undefined && (
                  <span className="shrink-0 whitespace-nowrap tabular-nums">
                    <SignedMoney amount={one.amount} currency={currency} />
                  </span>
                )}
              </span>
              <NoteLine note={{ ...one.why, tone: one.tone }} />
              <span className="block text-xs underline underline-offset-4">{moduleText(one.to)}</span>
            </Link>
          </li>
        ))}
      </ul>
      {note && (
        <p className={`border-t border-[var(--border-subtle)] px-4 py-3 text-xs ${MUTED}`}>
          {moduleText(note.key, note.values)}
        </p>
      )}
    </section>
  );
}

/** A few links side by side, of which one is on. */
function Segments({
  label,
  all,
  now,
}: {
  label: string;
  all: { value: string; name: string; href: string }[];
  now: string;
}) {
  return (
    <nav
      aria-label={label}
      className="inline-flex flex-wrap rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
    >
      {all.map(({ value, name, href }) => (
        <Link
          key={value}
          href={href}
          preserveScroll
          aria-current={value === now ? 'true' : undefined}
          className={`inline-flex min-h-[34px] items-center rounded px-2.5 text-[13px] first-letter:uppercase max-md:min-h-11 ${
            value === now ? 'bg-[var(--surface-subtle)] font-medium' : `hover:text-[var(--text-primary)] ${MUTED}`
          }`}
        >
          {name}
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
