import { useState } from 'react';
import { usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  IconArrow,
  countryName,
  currencyName,
  currentLocale,
  formatDateTime,
  formatList,
  languageName,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import type { Cell } from '../records/types';
import { zoneOf } from '../settings/zones';

/** A field before and after. An empty one has no values, and only tags have more than one. */
export interface PastField {
  field:
    | 'kind'
    | 'name'
    | 'legal_name'
    | 'document'
    | 'job_title'
    | 'email'
    | 'phone'
    | 'website'
    | 'groups'
    | 'country'
    | 'postal_code'
    | 'street'
    | 'number'
    | 'extra'
    | 'district'
    | 'city'
    | 'region'
    | 'locale'
    | 'currency'
    | 'time_zone'
    | 'channels'
    | 'tags';
  from: string[];
  to: string[];
}

export interface Past {
  id: string;
  at: string;
  /** Empty when their user no longer exists. */
  person: string;
  deed:
    | 'created'
    | 'changed'
    | 'archived'
    | 'restored'
    | 'logo_changed'
    | 'logo_removed'
    | 'assigned'
    | 'unassigned'
    | 'contact_created'
    | 'contact_changed'
    | 'contact_removed'
    | 'main_changed'
    | 'photo_changed'
    | 'photo_removed'
    | 'access_stored'
    | 'access_changed'
    | 'access_password_changed'
    | 'access_audience_changed'
    | 'access_deleted'
    | 'access_asked'
    | 'access_ask_canceled'
    | 'access_shown'
    | 'access_hidden'
    | 'access_invited'
    | 'access_erased'
    | 'access_uninvited'
    | 'file_added'
    | 'file_deleted'
    | 'file_restored'
    | 'brand_logos'
    | 'brand_rules'
    | 'brand_colors'
    | 'brand_fonts'
    | 'brand_style'
    | 'brand_voice'
    | 'brand_more'
    | 'portal_invited'
    | 'portal_renewed'
    | 'portal_canceled'
    | 'portal_uncanceled'
    | 'portal_areas'
    | 'portal_mails'
    | 'portal_suspended'
    | 'portal_restored'
    | 'portal_factor_reset'
    | 'company_asked'
    | 'company_canceled'
    | 'company_answered'
    | 'company_confirmed'
    | 'channel_shown'
    | 'channel_hidden'
    | 'channels_opened'
    | 'channels_closed';
  /** Of the contact, which has none once it left, of who works with the client, or of the access. */
  names?: string[];
  fields?: PastField[];
  /** The custom ones. Those with a long text have no values here. */
  custom?: { name: string; from?: Cell; to?: Cell }[];
}

export interface History {
  changes: Past[];
  /** There are others before these. */
  older: boolean;
}

// How many show before the person asks for the rest.
const FIRST = 5;
// Stands for the names in a sentence, which are in another weight.
const NAMES = '\u0000';

/** Who changed what in a client and in its contacts. */
export function ClientHistory({ history: { changes, older } }: { history: History }) {
  const { user } = usePage<SharedProps>().props;
  const [all, setAll] = useState(false);

  return (
    <section
      aria-labelledby="history"
      className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] text-start"
    >
      <div className="p-5 pb-3">
        <h2 id="history" className="text-sm font-semibold">
          {t('core.history.title')}
        </h2>
        <p className={`mt-1 text-sm ${MUTED}`}>{t('core.history.help')}</p>
      </div>
      {changes.length === 0 ? (
        <p className={`px-5 pb-5 text-sm ${MUTED}`}>{t('core.history.empty')}</p>
      ) : (
        <ol className="divide-y divide-[var(--border-subtle)] border-t border-[var(--border-subtle)]">
          {changes.slice(0, all ? undefined : FIRST).map((past) => (
            <Row key={past.id} past={past} timeZone={user.timeZone} />
          ))}
        </ol>
      )}
      {all && older && (
        <p className={`border-t border-[var(--border-subtle)] px-5 py-3 text-xs ${MUTED}`}>
          {t('core.history.older', { count: changes.length })}
        </p>
      )}
      {changes.length > FIRST && (
        <div className="border-t border-[var(--border-subtle)] p-2 text-center">
          <Button variant="ghost" aria-expanded={all} onClick={() => setAll(!all)}>
            {t(all ? 'core.history.less' : 'core.history.more')}
          </Button>
        </div>
      )}
    </section>
  );
}

function Row({ past, timeZone }: { past: Past; timeZone: string }) {
  const person = past.person || t('core.notices.someone');
  const [before, after] = sentence(past).split(NAMES);

  return (
    <li className="flex gap-3 px-5 py-3">
      <Avatar name={person} team />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4">
          <p className="min-w-0 text-sm break-words">
            <bdi className="font-medium">{person}</bdi> {before}
            {after !== undefined && <bdi className="font-medium">{formatList(past.names ?? [])}</bdi>}
            {after}
          </p>
          <time dateTime={past.at} className={`shrink-0 text-xs tabular-nums ${MUTED}`}>
            {moment(past.at, timeZone)}
          </time>
        </div>
        {(past.fields || past.custom) && (
          <dl className="mt-1.5 space-y-1 text-sm">
            {past.fields?.map(({ field, from, to }) => (
              <div key={field} className="flex flex-wrap gap-x-4">
                <dt className={`w-full sm:w-32 ${MUTED}`}>{fieldName(field)}</dt>
                <dd className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">
                  <Value field={field} values={from} old />
                  <IconArrow className="size-3.5 shrink-0 text-[var(--text-tertiary)] rtl:rotate-180" />
                  <span className="sr-only">{t('core.records.changed_to')}</span>
                  <Value field={field} values={to} />
                </dd>
              </div>
            ))}
            {past.custom?.map(({ name, from, to }) => (
              <div key={name} className="flex flex-wrap gap-x-4">
                <dt className={`w-full break-words sm:w-32 ${MUTED}`}>{name}</dt>
                <dd className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">
                  {from && to ? (
                    <>
                      <span className={MUTED}>
                        <RecordCell cell={from} statuses={[]} compact />
                      </span>
                      <IconArrow className="size-3.5 shrink-0 text-[var(--text-tertiary)] rtl:rotate-180" />
                      <span className="sr-only">{t('core.records.changed_to')}</span>
                      <RecordCell cell={to} statuses={[]} compact />
                    </>
                  ) : (
                    t('core.fields.rewritten')
                  )}
                </dd>
              </div>
            ))}
          </dl>
        )}
      </div>
    </li>
  );
}

function Value({ field, values, old = false }: { field: PastField['field']; values: string[]; old?: boolean }) {
  if (values.length === 0) return <span className="text-[var(--text-tertiary)]">{t('core.history.nothing')}</span>;

  return <bdi className={`min-w-0 break-words ${old ? MUTED : ''}`}>{valueText(field, values)}</bdi>;
}

/** What the person did, with NAMES where the names go. */
export function sentence({ deed, names }: Past): string {
  const values = { names: NAMES };
  switch (deed) {
    case 'created':
      return t('core.history.created');
    case 'changed':
      return t('core.history.changed');
    case 'archived':
      return t('core.history.archived');
    case 'restored':
      return t('core.history.restored');
    case 'logo_changed':
      return t('core.history.logo_changed');
    case 'logo_removed':
      return t('core.history.logo_removed');
    case 'assigned':
      return t('core.history.assigned', values);
    case 'unassigned':
      return t('core.history.unassigned', values);
    case 'contact_changed':
      return t('core.history.contact_changed', values);
    case 'contact_created':
      return names?.length ? t('core.history.contact_created', values) : t('core.history.contact_created_gone');
    case 'contact_removed':
      return t('core.history.contact_removed');
    case 'main_changed':
      return names?.length ? t('core.history.main_changed', values) : t('core.history.main_changed_gone');
    case 'photo_changed':
      return names?.length ? t('core.history.photo_changed', values) : t('core.history.photo_changed_gone');
    case 'photo_removed':
      return names?.length ? t('core.history.photo_removed', values) : t('core.history.photo_removed_gone');
    case 'access_stored':
      return t('core.history.access_stored', values);
    case 'access_changed':
      return t('core.history.access_changed', values);
    case 'access_password_changed':
      return t('core.history.access_password_changed', values);
    case 'access_audience_changed':
      return t('core.history.access_audience_changed', values);
    case 'access_asked':
      return t('core.history.access_asked', values);
    case 'access_ask_canceled':
      return t('core.history.access_ask_canceled', values);
    case 'access_shown':
      return t('core.history.access_shown', values);
    case 'access_hidden':
      return t('core.history.access_hidden', values);
    case 'access_invited':
      return t('core.history.access_invited', values);
    case 'access_erased':
      return t('core.history.access_erased', values);
    case 'access_uninvited':
      return t('core.history.access_uninvited', values);
    case 'access_deleted':
      return t('core.history.access_deleted', values);
    case 'file_added':
      return t('core.history.file_added');
    case 'file_deleted':
      return t('core.history.file_deleted');
    case 'file_restored':
      return t('core.history.file_restored');
    case 'brand_logos':
      return t('core.history.brand_logos');
    case 'brand_rules':
      return t('core.history.brand_rules');
    case 'brand_colors':
      return t('core.history.brand_colors');
    case 'brand_fonts':
      return t('core.history.brand_fonts');
    case 'brand_style':
      return t('core.history.brand_style');
    case 'brand_voice':
      return t('core.history.brand_voice');
    case 'brand_more':
      return t('core.history.brand_more');
    case 'company_asked':
      return t('core.history.company_asked');
    case 'company_canceled':
      return t('core.history.company_canceled');
    case 'company_answered':
      return t('core.history.company_answered');
    case 'company_confirmed':
      return t('core.history.company_confirmed');
    case 'channel_shown':
      return t('core.history.channel_shown');
    case 'channel_hidden':
      return t('core.history.channel_hidden');
    case 'channels_opened':
      return t('core.history.channels_opened');
    case 'channels_closed':
      return t('core.history.channels_closed');
    default:
      return names?.length ? t(`core.history.${deed}`, values) : t('core.history.portal_gone');
  }
}

function fieldName(field: PastField['field']): string {
  switch (field) {
    case 'job_title':
      return t('core.contacts.job_title');
    case 'tags':
      return t('core.settings.tags');
    case 'channels':
      return t('core.channel.tab');
    case 'groups':
      return t('core.client.groups');
    default:
      return t(`core.clients.${field}`);
  }
}

export function valueText(field: PastField['field'], values: string[]): string {
  if (field === 'country') return countryName(values[0]);
  if (field === 'locale') return languageName(values[0]);
  if (field === 'currency') return currencyName(values[0]);
  if (field === 'time_zone') return zoneOf(values[0]).city;
  if (field === 'kind')
    return t(values[0] === 'person' ? 'core.clients.kind_person' : 'core.clients.kind_organization');

  return values.join(', ');
}

/** Today and yesterday have a name, and the other days have a date. */
export function moment(at: string, timeZone: string, now = new Date()): string {
  const day = (when: Date) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(when);
  const when = new Date(at);
  const time = new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone }).format(when);
  if (day(when) === day(now)) return t('core.history.today', { time });
  if (day(when) === day(new Date(now.getTime() - 24 * 60 * 60_000))) return t('core.history.yesterday', { time });

  return formatDateTime(when, timeZone);
}
