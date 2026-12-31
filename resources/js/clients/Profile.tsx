import { useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  CheckboxField,
  Dialog,
  countryName,
  currencyName,
  formatDate,
  formatDateTime,
  formatList,
  languageName,
  moduleText,
  t,
} from '../../../web/ui-kit';
import type { DataScope } from '../components/DataScopeField';
import { LogoField } from '../components/LogoField';
import type { SharedProps } from '../layouts/AgencyLayout';
import { useCurrencies } from '../money/money';
import type { Checked } from '../portal/company';
import { CustomCard } from '../records/CustomCard';
import { CARD, H2, MUTED } from '../records/look';
import type { CustomValue, Option } from '../records/types';
import { timeIn, zoneOf } from '../settings/zones';
import { ANCHOR, Facts, Mail, Phone, Tags } from './parts';
import { addressLines, type Client, type Papers, type Ways } from './types';

export interface Colleague {
  id: string;
  name: string;
  email: string;
  dataScope: DataScope;
  assigned: boolean;
}

interface ProfileProps {
  client: Client;
  agency: Ways;
  /** Those of the agency, for their colors. */
  tags: Option[];
  custom: CustomValue[];
  /** The names of who works with the client. */
  workers: string[];
  /** Only for whoever may choose them. */
  team?: Colleague[];
  missing: string[];
  /** What its country calls the document. */
  papers: Papers | null;
  checked: Checked | null;
  path: string;
  canEdit: boolean;
}

/** The first tab: who the client is. */
export function Profile(props: ProfileProps) {
  const { client, agency, tags, custom, workers, team, missing, papers, checked, path, canEdit } = props;
  const { user } = usePage<SharedProps>().props;
  const [choosing, setChoosing] = useState(false);
  const lines = addressLines(client);
  // Always there, because the team asks for them. Any other empty one shows only when the agency requires it.
  const always = [t('core.client.groups'), t('core.clients.address'), ...missing];
  const facts: [string, ReactNode][] = [
    [t('core.clients.kind'), t(`core.clients.kind_${client.kind}`)],
    [t('core.clients.legal_name'), client.legalName && <bdi>{client.legalName}</bdi>],
    [papers ? moduleText(papers.label) : t('core.clients.document'), client.document && <bdi>{client.document}</bdi>],
    [t('core.clients.email'), client.email && <Mail to={client.email} />],
    [t('core.clients.phone'), client.phone && <Phone number={client.phone} />],
    [
      t('core.clients.website'),
      client.website && (
        <a href={client.website} target="_blank" rel="noreferrer" className={`${ANCHOR} break-all`}>
          <bdi>{client.website.replace(/^https?:\/\//, '').replace(/\/$/, '')}</bdi>
        </a>
      ),
    ],
    [
      t('core.clients.address'),
      lines.length > 0 &&
        lines.map((line) => (
          <bdi key={line} className="block">
            {line}
          </bdi>
        )),
    ],
    // An address already ends with it.
    [t('core.clients.country'), lines.length === 0 && client.country && countryName(client.country)],
    [t('core.client.groups'), client.groupNames.length > 0 && <bdi>{formatList(client.groupNames)}</bdi>],
    [t('core.client.since'), formatDate(client.since.slice(0, 10))],
  ];
  const own = (value: string, same: string, text: string, now = '') => (
    <>
      {text}
      {value ? now : <span className={MUTED}>, {same}</span>}
    </>
  );
  const currencies = useCurrencies();
  const zone = client.timeZone || agency.timeZone;

  return (
    <>
      <section className={`${CARD} space-y-4 p-5`}>
        <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
          <h2 className={H2}>{t('core.clients.details')}</h2>
          {checked && (
            <p className={`text-[13px] ${MUTED}`}>
              {t('core.company.checked_there', {
                name: checked.by || t('core.notices.someone'),
                when: formatDateTime(checked.at, user.timeZone),
              })}
            </p>
          )}
        </div>
        {canEdit && <LogoField path={path} name={client.name} logo={client.logo} />}
        <Facts rows={facts.filter(([name, value]) => value || always.includes(name))} />
        <Tags names={client.tags} all={tags} />
      </section>
      <section className={`${CARD} space-y-4 p-5`}>
        <div>
          <h2 className={H2}>{t('core.client.ways')}</h2>
          <p className={`text-[13px] ${MUTED}`}>{t('core.client.ways_help')}</p>
        </div>
        <Facts
          rows={[
            [
              t('core.clients.locale'),
              own(client.locale, t('core.client.same_language'), languageName(client.locale || agency.locale)),
            ],
            ...(currencies.length > 1 || (client.currency && client.currency !== agency.currency)
              ? [
                  [
                    t('core.clients.currency'),
                    own(
                      client.currency,
                      t('core.client.same_currency'),
                      currencyName(client.currency || agency.currency),
                    ),
                  ] as [string, ReactNode],
                ]
              : []),
            [
              t('core.clients.time_zone'),
              own(
                client.timeZone,
                t('core.client.same_time'),
                zoneOf(zone).city,
                `, ${t('core.client.time_now', { time: timeIn(zone) })}`,
              ),
            ],
          ]}
        />
      </section>
      <CustomCard values={custom} />
      <section className={`${CARD} space-y-3 p-5`}>
        <div className="flex items-center justify-between gap-2">
          <h2 className={H2}>{t('core.client.team')}</h2>
          {team && (
            <Button variant="ghost" onClick={() => setChoosing(true)}>
              {t('core.client.change_team')}
            </Button>
          )}
        </div>
        {workers.length > 0 ? (
          <ul className="flex flex-wrap gap-x-6 gap-y-2 text-sm">
            {workers.map((name, index) => (
              <li key={index} className="flex min-w-0 items-center gap-2">
                <Avatar name={name} team />
                <bdi className="min-w-0 break-words">{name}</bdi>
              </li>
            ))}
          </ul>
        ) : (
          <p className={`text-sm ${MUTED}`}>{t('core.client.nobody')}</p>
        )}
      </section>
      {choosing && team && <TeamDialog path={path} team={team} onClose={() => setChoosing(false)} />}
    </>
  );
}

function TeamDialog({ path, team, onClose }: { path: string; team: Colleague[]; onClose: () => void }) {
  const [chosen, setChosen] = useState(() => team.filter(({ assigned }) => assigned).map(({ id }) => id));
  const [busy, setBusy] = useState(false);
  const hints: Partial<Record<DataScope, string>> = {
    all: t('core.clients.team_sees_all'),
    own_only: t('core.clients.team_own_only'),
  };

  return (
    <Dialog title={t('core.client.team')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          router.put(
            `${path}/team`,
            { team: chosen },
            {
              preserveScroll: true,
              onStart: () => setBusy(true),
              onSuccess: onClose,
              onFinish: () => setBusy(false),
            },
          );
        }}
        className="space-y-4"
      >
        <p className={`text-sm ${MUTED}`}>{t('core.clients.team_help')}</p>
        <div className="max-h-80 space-y-3 overflow-y-auto">
          {team.map(({ id, name, dataScope }) => (
            <CheckboxField
              key={id}
              label={name}
              hint={hints[dataScope]}
              checked={chosen.includes(id)}
              onChange={(event) =>
                setChosen(event.target.checked ? [...chosen, id] : chosen.filter((one) => one !== id))
              }
            />
          ))}
        </div>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {t('core.records.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
