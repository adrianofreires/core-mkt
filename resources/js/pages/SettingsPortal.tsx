import { useState, type FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Notice, Switch, TextAreaField, TextField, moduleText, t } from '../../../web/ui-kit';
import type { Area } from '../clients/portal';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, H2, MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { SaveBar } from '../settings/parts';

const PATH = '/app/settings/portal';

interface SettingsPortalProps {
  /** Only the server changes it. */
  mode: 'off' | 'test' | 'on';
  address: string;
  /** Missing while the portal is closed. */
  portal:
    | ({
        areas: Area[];
        secondFactor: boolean;
        message: string;
        email: string;
        phone: string;
        links: boolean;
        announcements: boolean;
        invite: string;
      } & Rules)
    | null;
  allAreas?: Area[];
  limits?: { message: number; phone: number; invite: number };
  fields?: PortalField[];
  /** The e-mails about contracts that go. */
  mails?: Record<ContractMail, boolean>;
}

interface PortalField {
  id: string;
  name: string;
  /** The key of the name of its records. */
  label: string;
  on: boolean;
  restricted: boolean;
  /** The clients only write it. */
  secret: boolean;
}

const CONTRACT_MAILS = ['client_document', 'client_amount', 'client_ending'] as const;
type ContractMail = (typeof CONTRACT_MAILS)[number];
type Rules = { replies: boolean; uploads: boolean; names: boolean };

/** What the clients of the agency see in their portal. */
export default function SettingsPortal({
  mode,
  address,
  portal,
  allAreas = [],
  limits,
  fields = [],
  mails,
}: SettingsPortalProps) {
  return (
    <SettingsLayout>
      <section className={`${CARD} space-y-3 p-5 text-sm`}>
        <h3 className={H2}>{t('core.portal_settings.state')}</h3>
        <Notice tone={mode === 'on' ? 'positive' : 'warning'}>{t(`core.portal_settings.state_${mode}`)}</Notice>
        {mode !== 'on' && <p className={MUTED}>{t('core.portal_settings.who')}</p>}
        {address && (
          <dl className="border-t border-[var(--border-subtle)] pt-3">
            <dt className={`text-xs ${MUTED}`}>{t('core.portal_settings.address')}</dt>
            <dd className="mt-0.5 font-mono text-[13px] break-all">
              <bdi dir="ltr">{address}</bdi>
            </dd>
          </dl>
        )}
      </section>
      {portal && limits && mails && (
        <Choices portal={portal} allAreas={allAreas} limits={limits} fields={fields} mails={mails} />
      )}
    </SettingsLayout>
  );
}

type ChoicesProps = Required<Pick<SettingsPortalProps, 'allAreas' | 'limits' | 'fields' | 'mails'>> & {
  portal: NonNullable<SettingsPortalProps['portal']>;
};

function Choices({ portal, allAreas, limits, fields, mails }: ChoicesProps) {
  const { errors, agency } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { message, email, phone, replies, uploads, names } = portal;
  const { value, dirty, set, reset } = useDraft({ message, email, phone });
  const [busy, setBusy] = useState(false);
  const options = { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) };

  return (
    <>
      <section className={`${CARD} p-5`}>
        <h3 className={H2}>{t('core.portal_settings.areas')}</h3>
        <p className={`mt-1 text-sm ${MUTED}`}>{t('core.portal_settings.areas_help')}</p>
        <ul className="mt-4 divide-y divide-[var(--border-subtle)] border-t border-[var(--border-subtle)]">
          {allAreas.map((area) => (
            <li key={area} className="space-y-3 py-3">
              <div className="flex items-start gap-4">
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-medium">{t(`core.portal_settings.area_${area}`)}</p>
                  <p className={`text-[13px] ${MUTED}`}>{t(`core.portal_settings.area_${area}_about`)}</p>
                </div>
                <Switch
                  label={t(`core.portal_settings.area_${area}`)}
                  on={portal.areas.includes(area)}
                  disabled={busy}
                  onChange={(on) => router.put(`${PATH}/areas/${area}`, { on }, options)}
                />
              </div>
              {area === 'projects' && (
                <div className="space-y-3 border-s border-[var(--border-strong)] ps-4">
                  {(['replies', 'uploads', 'names'] as const).map((rule) => (
                    <CheckboxField
                      key={rule}
                      label={t(`core.portal_settings.${rule}`)}
                      hint={t(`core.portal_settings.${rule}_help`, { agency: agency.name })}
                      disabled={busy || !portal.areas.includes(area)}
                      checked={portal[rule]}
                      onChange={(event) =>
                        router.put(`${PATH}/rules`, { replies, uploads, names, [rule]: event.target.checked }, options)
                      }
                    />
                  ))}
                </div>
              )}
              {area === 'contracts' && !portal.areas.includes(area) && (
                <p className={`text-[13px] ${MUTED}`}>{t('core.portal_settings.contracts_off')}</p>
              )}
              {area === 'contracts' && portal.areas.includes(area) && (
                <fieldset className="space-y-3 border-s border-[var(--border-strong)] ps-4">
                  <legend className="float-start mb-1 w-full text-sm font-medium">
                    {t('core.portal_settings.contract_mails')}
                    <span className={`block text-[13px] font-normal ${MUTED}`}>
                      {t('core.portal_settings.contract_mails_help')}
                    </span>
                  </legend>
                  {CONTRACT_MAILS.map((mail) => (
                    <div key={mail} className="clear-both">
                      <CheckboxField
                        label={t(`core.portal_settings.mail_${mail}`)}
                        hint={t(`core.portal_settings.mail_${mail}_help`)}
                        disabled={busy}
                        checked={mails[mail]}
                        onChange={(event) => router.put(`${PATH}/mails/${mail}`, { on: event.target.checked }, options)}
                      />
                    </div>
                  ))}
                </fieldset>
              )}
              {area === 'accesses' && <Invite account={portal.invite} max={limits.invite} />}
              {area === 'approvals' && (
                <div className="border-s border-[var(--border-strong)] ps-4">
                  <CheckboxField
                    label={t('core.portal_settings.links')}
                    hint={t('core.portal_settings.links_help')}
                    disabled={busy || !portal.areas.includes(area)}
                    checked={portal.links}
                    onChange={(event) => router.put(`${PATH}/links`, { on: event.target.checked }, options)}
                  />
                </div>
              )}
            </li>
          ))}
        </ul>
      </section>
      <section className={`${CARD} flex items-start gap-4 p-5`}>
        <div className="min-w-0 flex-1">
          <h3 className={H2}>{t('core.portal_settings.announcements')}</h3>
          <p className={`mt-1 text-sm ${MUTED}`}>{t('core.portal_settings.announcements_about')}</p>
        </div>
        <Switch
          label={t('core.portal_settings.announcements')}
          on={portal.announcements}
          disabled={busy}
          onChange={(on) => router.put(`${PATH}/announcements`, { on }, options)}
        />
      </section>
      <section className={`${CARD} p-5`}>
        <CheckboxField
          label={t('core.portal_settings.factor')}
          hint={t('core.portal_settings.factor_help')}
          checked={portal.secondFactor}
          disabled={busy}
          onChange={(event) => router.put(`${PATH}/second-factor`, { on: event.target.checked }, options)}
        />
      </section>
      <section className={`${CARD} space-y-4 p-5`}>
        <div>
          <h3 className={H2}>{t('core.portal_settings.fields')}</h3>
          <p className={`mt-1 text-sm ${MUTED}`}>
            {t(fields.length > 0 ? 'core.portal_settings.fields_help' : 'core.portal_settings.no_fields')}
          </p>
        </div>
        {fields.map((field) => (
          <CheckboxField
            key={field.id}
            label={field.name}
            hint={t(`core.portal_settings.field_${field.restricted ? 'restricted' : field.secret ? 'secret' : 'of'}`, {
              records: moduleText(field.label),
            })}
            disabled={busy || field.restricted}
            checked={field.on && !field.restricted}
            onChange={(event) => router.put(`${PATH}/fields/${field.id}`, { on: event.target.checked }, options)}
          />
        ))}
      </section>
      <section className={`${CARD} space-y-4 p-5`}>
        <h3 className={H2}>{t('core.portal_settings.welcome')}</h3>
        <TextAreaField
          label={t('core.portal_settings.message')}
          hint={t('core.portal_settings.message_help')}
          rows={3}
          maxLength={limits.message}
          value={value.message}
          error={errors.message}
          onChange={(event) => set({ message: event.target.value })}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('core.portal_settings.email')}
            type="email"
            dir="ltr"
            autoComplete="off"
            maxLength={254}
            value={value.email}
            error={errors.email}
            onChange={(event) => set({ email: event.target.value })}
          />
          <TextField
            label={t('core.portal_settings.phone')}
            type="tel"
            dir="ltr"
            autoComplete="off"
            maxLength={limits.phone}
            value={value.phone}
            error={errors.phone}
            onChange={(event) => set({ phone: event.target.value })}
          />
        </div>
        <p className={`text-xs ${MUTED}`}>{t('core.portal_settings.contact_help')}</p>
      </section>
      <p className={`px-1 text-xs ${MUTED}`}>{t('core.portal_settings.elsewhere')}</p>
      <SaveBar
        dirty={dirty}
        busy={busy}
        onSave={() => router.put(`${PATH}/welcome`, { ...value }, { ...options, onSuccess: reset })}
        onCancel={reset}
      />
    </>
  );
}

/** The account that a client invites when a service gives access without a password. */
function Invite({ account, max }: { account: string; max: number }) {
  const form = useForm({ invite: account });
  const save = (event: FormEvent) => {
    event.preventDefault();
    form.put(`${PATH}/invite`, { preserveScroll: true, preserveState: true, onSuccess: () => form.setDefaults() });
  };

  return (
    <form noValidate onSubmit={save} className="space-y-3 border-s border-[var(--border-strong)] ps-4">
      <TextField
        label={t('core.portal_settings.invite')}
        hint={t('core.portal_settings.invite_help')}
        dir="ltr"
        autoComplete="off"
        maxLength={max}
        value={form.data.invite}
        error={form.errors.invite}
        onChange={(event) => form.setData('invite', event.target.value)}
      />
      {form.data.invite !== account && (
        <Button type="submit" disabled={form.processing}>
          {t('core.records.save')}
        </Button>
      )}
    </form>
  );
}
