import { Button, formatDate, formatList, moduleText, t, type MessageKey } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import { PLACE, isContact, isPlace, others, type Detail, type Details, type Finding } from './country';
import { addressLines } from './types';

export const NAMES: Record<Detail, MessageKey> = {
  name: 'core.clients.name',
  legalName: 'core.clients.legal_name',
  email: 'core.clients.email',
  phone: 'core.clients.phone',
  postalCode: 'core.clients.postal_code',
  street: 'core.clients.street',
  number: 'core.clients.number',
  extra: 'core.clients.extra',
  district: 'core.clients.district',
  city: 'core.clients.city',
  region: 'core.clients.region',
};

interface FoundCompanyProps {
  found: Finding;
  /** What the answer filled in. */
  filled: Detail[];
  now: Details;
  /** The names that the pack gives to a field. */
  names: Partial<Record<Detail, string>>;
  onUse: (part: Partial<Details>) => void;
  onUndo: () => void;
}

/** What a service knows of a company: what went into the form, and what the person may still take. */
export function FoundCompany({ found, filled, now, names, onUse, onUndo }: FoundCompanyProps) {
  const nameOf = (name: Detail) => names[name] ?? t(NAMES[name]);
  const left = others(found, now);
  const single = left.filter((name) => !isPlace(name));
  const place = addressLines({ address: found, country: '' }).join(' · ');
  const item = (label: string, text: string, use: () => void, note?: string) => (
    <li key={label} className="flex items-center justify-between gap-3">
      <span className="min-w-0 break-words">
        <span className={MUTED}>{label}: </span>
        <bdi>{text}</bdi>
        {note && <span className={`block text-xs ${MUTED}`}>{note}</span>}
      </span>
      <Button aria-label={t('core.lookup.use_named', { field: label })} onClick={use}>
        {t('core.lookup.use')}
      </Button>
    </li>
  );

  return (
    <section
      aria-label={t('core.lookup.result')}
      className="space-y-3 rounded-md bg-[var(--surface-subtle)] px-4 py-3 text-start text-sm"
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="font-medium break-words">
            <bdi>{found.legalName}</bdi>
          </p>
          <p className={`text-xs ${MUTED}`}>
            {[
              found.status && t('core.lookup.status', { status: moduleText(found.status) }),
              found.day && t('core.lookup.day', { date: formatDate(found.day) }),
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        </div>
        {filled.length > 0 && (
          <Button variant="ghost" onClick={onUndo}>
            {t('core.lookup.undo')}
          </Button>
        )}
      </div>
      {found.warning && <p className="font-medium text-[var(--status-danger)]">{moduleText(found.warning)}</p>}
      {filled.length > 0 && <p>{t('core.lookup.filled', { fields: formatList(filled.map(nameOf)) })}</p>}
      {left.length > 0 && (
        <div className="space-y-2 border-t border-[var(--border-subtle)] pt-3">
          <p>{t('core.lookup.others')}</p>
          <ul className="space-y-2">
            {single.map((name) =>
              item(
                nameOf(name),
                found[name],
                () => onUse({ [name]: found[name] }),
                isContact(name) ? t('core.lookup.maybe_accountant') : undefined,
              ),
            )}
            {left.some(isPlace) &&
              item(t('core.clients.address'), place, () =>
                onUse(Object.fromEntries(PLACE.map((name) => [name, found[name]]))),
              )}
          </ul>
        </div>
      )}
    </section>
  );
}
