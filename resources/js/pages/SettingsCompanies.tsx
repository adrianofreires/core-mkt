import { Link } from '@inertiajs/react';
import { Tag, formatList, moduleText, t } from '../../../web/ui-kit';
import { CARD, MUTED, PRIMARY_LINK } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { COMPANIES, Lacking } from '../settings/companies';

interface Line {
  id: string;
  name: string;
  legalName: string;
  document: string;
  /** The key of the name of the document. */
  label: string;
  default: boolean;
  archived: boolean;
  missing: number;
  signing: string[];
}

/** The companies of an agency that has more than one. */
export default function SettingsCompanies({ companies }: { companies: Line[] }) {
  const list = (some: Line[]) => (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {some.map((one) => (
        <li key={one.id}>
          <Link
            href={`${COMPANIES}/${one.id}`}
            className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-5 py-4 text-start hover:bg-[var(--surface-subtle)]"
          >
            <span className="min-w-0 space-y-1">
              <span className="flex flex-wrap items-center gap-2 text-sm font-medium">
                <bdi className="min-w-0 break-words">{one.name}</bdi>
                {one.default && <Tag name={t('core.companies.default')} />}
                {one.missing > 0 && !one.archived && (
                  <Lacking>{t('core.companies.missing', { count: one.missing })}</Lacking>
                )}
              </span>
              {one.legalName !== one.name && (
                <bdi className={`block text-xs break-words ${MUTED}`}>{one.legalName}</bdi>
              )}
              {one.document && (
                <span className={`block text-xs tabular-nums ${MUTED}`}>
                  {moduleText(one.label)} <bdi>{one.document}</bdi>
                </span>
              )}
            </span>
            <span className={`text-xs ${MUTED}`}>
              {one.signing.length > 0
                ? t('core.companies.signed_by', {
                    names: formatList(one.signing),
                    count: one.signing.length,
                  })
                : t('core.companies.nobody_signs')}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
  const archived = companies.filter((one) => one.archived);

  return (
    <SettingsLayout
      help={t('core.companies.list_help')}
      action={
        <Link href={`${COMPANIES}/new`} className={PRIMARY_LINK}>
          {t('core.companies.create')}
        </Link>
      }
    >
      {list(companies.filter((one) => !one.archived))}
      {archived.length > 0 && (
        <section className="space-y-2 text-start">
          <h3 className={`text-sm font-medium ${MUTED}`}>{t('core.companies.archived_ones')}</h3>
          {list(archived)}
        </section>
      )}
    </SettingsLayout>
  );
}
