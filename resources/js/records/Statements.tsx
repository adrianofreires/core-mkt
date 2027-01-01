import type { ReactNode } from 'react';
import { Link } from '@inertiajs/react';
import { SelectField, formatMoney, moduleText, t } from '../../../web/ui-kit';
import { NoteLine } from './asks/OutlookView';
import { CARD, H2, MUTED } from './look';
import type { Option, Said, Tone } from './types';

/** Something that the person chooses: sdk.SumsChoice. The usual option has no value, and stays out of the address. */
export interface SumsChoice {
  name: string;
  label: string;
  options: Option[];
  value: string;
  buttons?: boolean;
}

export interface Go {
  label: Said;
  href: string;
}

/** A sentence, and where it leads: sdk.Say. */
export interface Say {
  text: Said;
  tone?: Tone;
  go?: Go;
}

interface SumLine {
  label?: Said;
  text?: string;
  about?: Said;
  amount: number;
  less?: boolean;
  signed?: boolean;
  part?: boolean;
  strong?: boolean;
  go?: Go;
}

/** A sum that the person can follow line by line: sdk.Statement. */
export interface Statement {
  label: Said;
  ways?: SumsChoice;
  about?: Said;
  lines: SumLine[];
  why?: Statement;
  aside?: boolean;
}

const said = (text: Said) => moduleText(text.key, text.values);

const TEXT_LINK = 'underline underline-offset-4 max-md:inline-flex max-md:min-h-11 max-md:items-center';

export function ChoiceField({ choice, onChange }: { choice: SumsChoice; onChange: (value: string) => void }) {
  return (
    <div className="min-w-0 max-sm:w-full sm:max-w-64">
      <SelectField
        label={moduleText(choice.label)}
        name={choice.name}
        value={choice.value}
        onChange={(event) => onChange(event.target.value)}
        className="max-md:min-h-11"
      >
        {choice.options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.text || moduleText(option.label ?? '')}
          </option>
        ))}
      </SelectField>
    </div>
  );
}

/** A few links side by side, of which one is on. */
export function Segments({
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

/** What matters now, the most important first. */
export function Says({ says, title = t('core.overview.now') }: { says: Say[]; title?: string }) {
  return (
    <section className={`${CARD} p-4`}>
      <h2 className={H2}>{title}</h2>
      <ul className="mt-2 divide-y divide-[var(--border-subtle)]">
        {says.map((say, at) => (
          <li key={at} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 py-2.5 text-sm last:pb-0">
            {say.tone ? <NoteLine note={{ ...say.text, tone: say.tone }} /> : <p>{said(say.text)}</p>}
            {say.go && (
              <Link href={say.go.href} className={`text-xs ${TEXT_LINK}`}>
                {said(say.go.label)}
              </Link>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** An amount whose sign says what it does to a sum. */
export function SignedMoney({ amount, currency, plus = false }: { amount: number; currency: string; plus?: boolean }) {
  return (
    <bdi dir="ltr">
      {amount < 0 && (
        <>
          <span aria-hidden="true">− </span>
          <span className="sr-only">{t('core.overview.minus')} </span>
        </>
      )}
      {plus && amount > 0 && '+ '}
      {formatMoney(Math.abs(amount), currency)}
    </bdi>
  );
}

function Lines({ lines, currency }: { lines: SumLine[]; currency: string }) {
  return (
    <dl className="text-sm">
      {lines.map((line, at) => (
        <div
          key={at}
          className={`flex items-start justify-between gap-x-4 px-4 ${
            line.part ? 'py-1 ps-7' : 'border-t border-[var(--border-subtle)] py-2.5'
          } ${line.strong ? 'font-semibold' : ''}`}
        >
          <dt className="min-w-0 break-words">
            <bdi className={line.part ? MUTED : ''}>{line.text || (line.label && said(line.label))}</bdi>
            {line.about && <span className={`block text-xs font-normal ${MUTED}`}>{said(line.about)}</span>}
            {line.go && (
              <Link href={line.go.href} className={`mt-0.5 inline-block text-xs font-normal ${TEXT_LINK}`}>
                {said(line.go.label)}
              </Link>
            )}
          </dt>
          <dd className={`shrink-0 whitespace-nowrap tabular-nums ${line.part ? MUTED : ''}`}>
            <SignedMoney amount={line.less ? -line.amount : line.amount} currency={currency} plus={line.signed} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

interface StatementCardProps {
  statement: Statement;
  currency: string;
  /** Draws the other ways of doing the sum. */
  waysAs?: (ways: SumsChoice) => ReactNode;
}

export function StatementCard({ statement: { label, ways, about, lines, why }, currency, waysAs }: StatementCardProps) {
  return (
    <section className={CARD}>
      <div className="space-y-2.5 p-4">
        <h2 className={H2}>{said(label)}</h2>
        {ways && waysAs?.(ways)}
        {about && <p className={`text-sm ${MUTED}`}>{said(about)}</p>}
      </div>
      <Lines lines={lines} currency={currency} />
      {why && (
        <details className="border-t border-[var(--border-subtle)] text-sm">
          <summary className="cursor-pointer px-4 py-3 -outline-offset-2">{said(why.label)}</summary>
          {why.about && <p className={`px-4 pb-3 ${MUTED}`}>{said(why.about)}</p>}
          <Lines lines={why.lines} currency={currency} />
        </details>
      )}
    </section>
  );
}
