import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { CheckboxField, Notice, Switch, TextAreaField, TextField, t } from '../../../web/ui-kit';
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
  portal: { areas: Area[]; secondFactor: boolean; message: string; email: string; phone: string } | null;
  allAreas?: Area[];
  limits?: { message: number; phone: number };
}

/** What the clients of the agency see in their portal. */
export default function SettingsPortal({ mode, address, portal, allAreas = [], limits }: SettingsPortalProps) {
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
      {portal && limits && <Choices portal={portal} allAreas={allAreas} limits={limits} />}
    </SettingsLayout>
  );
}

type ChoicesProps = Required<Pick<SettingsPortalProps, 'allAreas' | 'limits'>> & {
  portal: NonNullable<SettingsPortalProps['portal']>;
};

function Choices({ portal, allAreas, limits }: ChoicesProps) {
  const { errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { message, email, phone } = portal;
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
            <li key={area} className="flex items-start gap-4 py-3">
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
            </li>
          ))}
        </ul>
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
