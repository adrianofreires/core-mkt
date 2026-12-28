import type { ReactNode } from 'react';
import { Tag, t } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import type { Option } from '../records/types';

export const ANCHOR =
  'rounded underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

/** The round image of a person, larger than an Avatar. */
export function Face({ name, image, big = false }: { name: string; image: string; big?: boolean }) {
  const look = `${big ? 'size-16' : 'size-10 text-xs'} shrink-0 rounded-full border border-[var(--border-subtle)] bg-[var(--surface-subtle)]`;
  if (image) return <img src={image} alt="" className={`${look} object-cover`} />;

  return (
    <span aria-hidden="true" className={`${look} inline-flex items-center justify-center font-medium ${MUTED}`}>
      {name
        .trim()
        .split(/\s+/)
        .slice(0, 2)
        .map((word) => word.slice(0, 1).toLocaleUpperCase())
        .join('') || '?'}
    </span>
  );
}

export function Mail({ to }: { to: string }) {
  return (
    <a href={`mailto:${to}`} className={`${ANCHOR} break-all`}>
      <bdi>{to}</bdi>
    </a>
  );
}

export function Phone({ number }: { number: string }) {
  return (
    <a href={`tel:${number.replace(/[^+\d]/g, '')}`} className={`${ANCHOR} tabular-nums`}>
      <bdi dir="ltr">{number}</bdi>
    </a>
  );
}

/** How to talk with someone. */
export function Reach({ email, phone }: { email: string; phone: string }) {
  if (!email && !phone) return null;

  return (
    <p className="mt-0.5 flex flex-wrap gap-x-4 gap-y-0.5">
      {email && <Mail to={email} />}
      {phone && <Phone number={phone} />}
    </p>
  );
}

export function Tags({ names, all }: { names: string[]; all: Option[] }) {
  if (names.length === 0) return null;

  return (
    <p className="flex flex-wrap gap-1.5">
      {names.map((name) => (
        <Tag key={name} name={name} color={all.find((tag) => tag.value === name)?.color} />
      ))}
    </p>
  );
}

/** Names and what they are, one per line. An empty one says so. */
export function Facts({ rows }: { rows: [name: string, value: ReactNode][] }) {
  return (
    <dl className="space-y-2.5 text-sm">
      {rows.map(([name, value]) => (
        <div key={name} className="flex flex-wrap gap-x-4">
          <dt className={`w-full sm:w-44 ${MUTED}`}>{name}</dt>
          <dd className="min-w-0 flex-1 break-words tabular-nums">
            {value || <span className={MUTED}>{t('core.fields.no_value')}</span>}
          </dd>
        </div>
      ))}
    </dl>
  );
}
