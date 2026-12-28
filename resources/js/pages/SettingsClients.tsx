import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { CheckboxField, SelectField, countryName, currentLocale, t, type MessageKey } from '../../../web/ui-kit';
import { ANCHOR } from '../clients/parts';
import { fieldsOf } from '../records/CustomInputs';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';
import type { SharedProps } from '../layouts/AgencyLayout';

const PATH = '/app/settings/clients';

/** clients.Demands, in the same order. */
const DEMANDS: [name: string, label: MessageKey][] = [
  ['document', 'core.clients.document'],
  ['email', 'core.clients.email'],
  ['phone', 'core.clients.phone'],
  ['address', 'core.client_rules.address'],
  ['group', 'core.client_rules.group'],
];

interface SettingsClientsProps {
  rules: { kind: string; country: string; required: string[] | null };
  countries: string[];
  /** How many active clients do not meet each demand. */
  lacking: Record<string, number>;
  /** The agency has some group. */
  grouped: boolean;
}

/** How a new client starts, and what it has to have. */
export default function SettingsClients({ rules, countries, lacking, grouped }: SettingsClientsProps) {
  const { user } = usePage<SharedProps>().props;
  const { value, dirty, set, reset } = useDraft({ ...rules, required: rules.required ?? [] });
  const [busy, setBusy] = useState(false);
  const save = () =>
    router.put(
      PATH,
      { ...value },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: reset,
        onFinish: () => setBusy(false),
      },
    );

  return (
    <SettingsLayout help={t('core.client_rules.help')}>
      <Rows>
        <Row title={t('core.client_rules.start')} about={t('core.client_rules.start_help')}>
          <SelectField
            label={t('core.clients.kind')}
            value={value.kind}
            onChange={(event) => set({ kind: event.target.value })}
          >
            <option value="organization">{t('core.clients.kind_organization')}</option>
            <option value="person">{t('core.clients.kind_person')}</option>
          </SelectField>
          <SelectField
            label={t('core.clients.country')}
            value={value.country}
            onChange={(event) => set({ country: event.target.value })}
          >
            <option value="">{t('core.clients.no_country')}</option>
            {countries
              .map((code) => ({ code, name: countryName(code) }))
              .toSorted((a, b) => a.name.localeCompare(b.name, currentLocale()))
              .map(({ code, name }) => (
                <option key={code} value={code}>
                  {name}
                </option>
              ))}
          </SelectField>
        </Row>
        <Row title={t('core.client_rules.required')} about={t('core.client_rules.required_help')}>
          {DEMANDS.map(([name, label]) => {
            const on = value.required.includes(name);
            const off = name === 'group' && !grouped && !on;

            return (
              <CheckboxField
                key={name}
                label={t(label)}
                disabled={off}
                hint={
                  off
                    ? t('core.client_rules.no_groups')
                    : on && lacking[name] > 0
                      ? t('core.client_rules.lacking', { count: lacking[name] })
                      : undefined
                }
                checked={on}
                onChange={(event) =>
                  set({
                    required: DEMANDS.map(([one]) => one).filter((one) =>
                      one === name ? event.target.checked : value.required.includes(one),
                    ),
                  })
                }
              />
            );
          })}
        </Row>
      </Rows>
      {user.changesFields && (
        <p className="text-sm">
          {t('core.fields.missing_something')}{' '}
          <Link href={fieldsOf('core.client')} className={ANCHOR}>
            {t('core.fields.title')}
          </Link>
        </p>
      )}
      <SaveBar dirty={dirty} busy={busy} onSave={save} onCancel={reset} />
    </SettingsLayout>
  );
}
