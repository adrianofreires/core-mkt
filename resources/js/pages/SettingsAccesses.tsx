import { Link, router, usePage } from '@inertiajs/react';
import { SelectField, formatList, t } from '../../../web/ui-kit';
import { AccessLines } from '../clients/AccessLines';
import { passwordDay, type Line, type Viewer } from '../clients/vault';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, H2, LINK, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/accesses';

/** A password that someone who may no longer see it knows: accesses.Known. */
interface Known {
  access: string;
  name: string;
  client: string;
  clientName: string;
  since: string;
  people: string[];
}

interface SettingsAccessesProps {
  /** The server uses the vault. Without it, there is nothing else here. */
  on: boolean;
  exposed?: Known[];
  lines?: Line[];
  more?: boolean;
  people?: Viewer[];
  clients?: Viewer[];
  filter?: { person: string; client: string; after: string };
}

/** The passwords to change, and who saw each one. */
export default function SettingsAccesses(props: SettingsAccessesProps) {
  const { timeZone } = usePage<SharedProps>().props.user;
  const { on, exposed = [], lines = [], more, people = [], clients = [] } = props;
  const filter = props.filter ?? { person: '', client: '', after: '' };
  if (!on) {
    return (
      <SettingsLayout>
        <section className={`${CARD} space-y-3 p-5 text-sm`}>
          <h3 className={H2}>{t('core.vault.off')}</h3>
          <p>{t('core.vault.off_why')}</p>
          <p className={MUTED}>{t('core.vault.off_who')}</p>
        </section>
      </SettingsLayout>
    );
  }
  const address = (part: Partial<typeof filter>) => {
    const query = new URLSearchParams(Object.entries({ ...filter, after: '', ...part }).filter(([, value]) => value));

    return query.size ? `${PATH}?${query}` : PATH;
  };
  const choose = (name: 'person' | 'client', label: string, all: string, choices: Viewer[]) => (
    <SelectField
      label={label}
      value={filter[name]}
      onChange={(event) => router.visit(address({ [name]: event.target.value }), { preserveScroll: true })}
    >
      <option value="">{all}</option>
      {choices.map(({ id, name: text }) => (
        <option key={id} value={id}>
          {text}
        </option>
      ))}
    </SelectField>
  );

  return (
    <SettingsLayout>
      <section aria-labelledby="to-change" className={CARD}>
        <div className="border-b border-[var(--border-subtle)] px-5 py-3">
          <h3 id="to-change" className={H2}>
            {t('core.vault.to_change')}
          </h3>
          <p className={`text-[13px] ${MUTED}`}>{t('core.vault.to_change_help')}</p>
        </div>
        {exposed.length > 0 ? (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {exposed.map((one) => (
              <li key={one.access} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3 text-sm">
                <p className="min-w-0 flex-1 basis-52 break-words">
                  <span className="font-medium">
                    {t('core.access.of_client', { access: one.name, client: one.clientName })}
                  </span>
                  <span className={`block text-[13px] ${MUTED}`}>
                    {t('core.vault.known_by', {
                      names: formatList(one.people),
                      count: one.people.length,
                      date: passwordDay(one.since, timeZone),
                    })}
                  </span>
                </p>
                <Link href={`/app/clients/${one.client}/accesses`} className={LINK}>
                  {t('core.vault.open')}
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <p className={`px-5 py-6 text-center text-sm ${MUTED}`}>{t('core.vault.nothing_to_change')}</p>
        )}
      </section>
      <section aria-labelledby="record" className={CARD}>
        <div className="space-y-3 border-b border-[var(--border-subtle)] px-5 py-3">
          <div>
            <h3 id="record" className={H2}>
              {t('core.vault.record')}
            </h3>
            <p className={`text-[13px] ${MUTED}`}>
              {t('core.access.log_help')} {t('core.vault.what_you_see')}
            </p>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            {choose('person', t('core.vault.person'), t('core.vault.all_people'), people)}
            {choose('client', t('core.vault.client'), t('core.vault.all_clients'), clients)}
          </div>
        </div>
        {lines.length > 0 ? (
          <AccessLines lines={lines} told />
        ) : (
          <p className={`px-5 py-6 text-center text-sm ${MUTED}`}>
            {filter.person || filter.client || filter.after ? t('core.vault.nothing') : t('core.vault.empty')}
          </p>
        )}
        {(more || filter.after) && (
          <div className="flex justify-center gap-2 border-t border-[var(--border-subtle)] p-3">
            {filter.after && (
              <Link href={address({})} className={LINK}>
                {t('core.vault.newest')}
              </Link>
            )}
            {more && (
              <Link href={address({ after: lines.at(-1)!.id })} className={LINK}>
                {t('core.vault.older')}
              </Link>
            )}
          </div>
        )}
      </section>
    </SettingsLayout>
  );
}
