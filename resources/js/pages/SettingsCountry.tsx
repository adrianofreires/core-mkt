import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { CheckboxField, moduleText, t } from '../../../web/ui-kit';
import { CARD, H2, LINK, MUTED } from '../records/look';
import { SETTINGS, SettingsLayout, useDraft } from '../settings/SectionLayout';
import { SaveBar } from '../settings/parts';

interface SettingsCountryProps {
  module: string;
  /** What people may search outside, when the agency lets them. */
  switches: { kind: string; label: string; hint?: string }[];
  /** Those that it lets. */
  on: string[];
  /** The start of the keys of the warnings that the module gives about the law. */
  laws: string[];
  /** The first clients whose document does not check, of a total. */
  wrong: { id: string; name: string; document: string }[];
  total: number;
}

/** The settings of a Country Pack. */
export default function SettingsCountry({ module, switches, on, laws, wrong, total }: SettingsCountryProps) {
  const { value, dirty, set, reset } = useDraft({ on });
  const [busy, setBusy] = useState(false);
  const save = () =>
    router.put(
      `${SETTINGS}/country/${module}`,
      { on: value.on },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: reset,
        onFinish: () => setBusy(false),
      },
    );

  return (
    <SettingsLayout help={moduleText(`${module}.module.settings_about`)}>
      {switches.length > 0 && (
        <section className={`${CARD} space-y-4 p-5 text-start`}>
          <div>
            <h3 className={H2}>{t('core.country.lookups')}</h3>
            <p className={`text-[13px] ${MUTED}`}>{moduleText(`${module}.module.lookups_about`)}</p>
          </div>
          {switches.map(({ kind, label, hint }) => (
            <CheckboxField
              key={kind}
              label={moduleText(label)}
              hint={hint && moduleText(hint)}
              checked={value.on.includes(kind)}
              onChange={(event) =>
                set({
                  on: switches
                    .map((one) => one.kind)
                    .filter((one) => (one === kind ? event.target.checked : value.on.includes(one))),
                })
              }
            />
          ))}
          <p className={`text-xs ${MUTED}`}>{moduleText(`${module}.module.lookups_note`)}</p>
        </section>
      )}
      {laws.length > 0 && (
        <section className={`${CARD} space-y-3 p-5 text-start`}>
          <div>
            <h3 className={H2}>{t('core.country.laws')}</h3>
            <p className={`text-[13px] ${MUTED}`}>{t('core.country.laws_about')}</p>
          </div>
          <ul className="divide-y divide-[var(--border-subtle)] text-sm">
            {laws.map((law) => (
              <li key={law} className="py-2">
                <span className="font-medium">{moduleText(law)}</span>
                <span className={`block text-xs ${MUTED}`}>{moduleText(`${law}_about`)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <section className={`${CARD} space-y-3 p-5 text-start`}>
        <h3 className={H2}>{t('core.country.wrong')}</h3>
        {total > 0 ? (
          <>
            <p className={`text-[13px] ${MUTED}`}>{t('core.country.wrong_help')}</p>
            <ul className="divide-y divide-[var(--border-subtle)] text-sm">
              {wrong.map(({ id, name, document }) => (
                <li key={id} className="flex flex-wrap items-center justify-between gap-2 py-2">
                  <span className="min-w-0 break-words">
                    <bdi className="font-medium">{name}</bdi> <bdi className={`tabular-nums ${MUTED}`}>{document}</bdi>
                  </span>
                  <Link
                    href={`/app/clients/${id}/edit`}
                    aria-label={t('core.country.fix_named', { name })}
                    className={LINK}
                  >
                    {t('core.clients.fix')}
                  </Link>
                </li>
              ))}
            </ul>
            {total > wrong.length && (
              <p className={`text-xs ${MUTED}`}>{t('core.country.more', { count: total - wrong.length })}</p>
            )}
          </>
        ) : (
          <p className={`text-sm ${MUTED}`}>{t('core.country.wrong_none')}</p>
        )}
      </section>
      <SaveBar dirty={dirty} busy={busy} onSave={save} onCancel={reset} />
    </SettingsLayout>
  );
}
