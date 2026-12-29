import { useState, type ReactNode } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import { Button, IconLock, TextField, formatDateTime, t } from '../../../web/ui-kit';
import { PhotoField } from '../components/PhotoField';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_ACCOUNT, PORTAL_H1 } from '../portal/look';
import { WhatToReceive, type MailChoice } from '../portal/notices';
import { BrowserNotices } from '../push/parts';
import type { Browsers } from '../push/push';
import { CARD, H2, LINK, MUTED } from '../records/look';
import { LanguageField, TimeZoneField } from '../settings/fields';

interface Own {
  /** The address of the image, or empty. */
  photo: string;
  profile: { name: string; locale: string; timeZone: string };
  locales: string[];
  maxNameLength: number;
  mailAvailable: boolean;
  secondFactorRequired: boolean;
  mails: MailChoice[];
  push: Browsers;
  devices: { id: string; browser: string; system: string; lastActiveAt: string; current: boolean }[];
}

/** What each contact takes care of. Whoever sees the portal as a client gets none of it. */
export default function PortalAccount({ own }: { own: Own | null }) {
  return (
    <PortalLayout>
      {own ? (
        <div className="mx-auto max-w-2xl space-y-4">
          <h1 className={`mb-6 ${PORTAL_H1}`}>{t('core.account.title')}</h1>
          <Profile own={own} />
          <section aria-labelledby="browser" className={`${CARD} space-y-4 p-5`}>
            <h2 id="browser" className={H2}>
              {t('core.push.here')}
            </h2>
            <BrowserNotices browsers={own.push} only={['own']} />
          </section>
          <Receives own={own} />
          <Security own={own} />
        </div>
      ) : (
        <div className="mx-auto max-w-md space-y-3 py-12 text-center">
          <IconLock className="mx-auto size-5" />
          <h1 className="text-xl font-semibold">{t('core.portal.account_hidden')}</h1>
          <p className={`text-sm ${MUTED}`}>{t('core.portal.account_hidden_help')}</p>
        </div>
      )}
    </PortalLayout>
  );
}

function Profile({ own }: { own: Own }) {
  const form = useForm({ ...own.profile, photo: '', removePhoto: false });

  return (
    <form
      className={`${CARD} space-y-4 p-5`}
      onSubmit={(event) => {
        event.preventDefault();
        form.put(PORTAL_ACCOUNT, {
          preserveScroll: true,
          onSuccess: () => {
            form.setData((now) => ({ ...now, photo: '', removePhoto: false }));
            form.setDefaults();
          },
        });
      }}
    >
      <h2 className={H2}>{t('core.account.profile')}</h2>
      <PhotoField
        name={form.data.name}
        image={form.data.photo || (form.data.removePhoto ? '' : own.photo)}
        error={form.errors.photo}
        onChange={(photo) => form.setData((now) => ({ ...now, photo, removePhoto: !photo }))}
      />
      <TextField
        label={t('core.clients.name')}
        name="name"
        autoComplete="name"
        required
        maxLength={own.maxNameLength}
        value={form.data.name}
        error={form.errors.name}
        onChange={(event) => form.setData('name', event.target.value)}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <LanguageField
          label={t('core.home.language')}
          locales={own.locales}
          value={form.data.locale}
          error={form.errors.locale}
          onChange={(locale) => form.setData('locale', locale)}
        />
        <TimeZoneField
          label={t('core.home.time_zone')}
          value={form.data.timeZone}
          error={form.errors.timeZone}
          onChange={(timeZone) => form.setData('timeZone', timeZone)}
        />
      </div>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" disabled={form.processing || !form.isDirty}>
          {t('core.records.save')}
        </Button>
      </div>
    </form>
  );
}

/** What goes by e-mail and to the browsers. The notices themselves are always in the bell. */
function Receives({ own }: { own: Own }) {
  const { user } = usePage<PortalProps>().props;

  return (
    <section aria-labelledby="receives" className={`${CARD} p-5`}>
      <h2 id="receives" className={H2}>
        {t('core.push.receive')}
      </h2>
      <p className={`mt-1 text-sm break-words ${MUTED}`}>
        {t('core.push.receive_help', { email: user.email })}
        {own.push.devices.length === 0 && ` ${t('core.push.receive_first')}`}
      </p>
      {own.mails.length > 0 ? (
        <WhatToReceive choices={own.mails} browsers={own.push} path={`${PORTAL_ACCOUNT}/mails`} />
      ) : (
        <p className="mt-4 text-sm">{t('core.heard.nothing')}</p>
      )}
      <p className={`border-t border-[var(--border-subtle)] pt-4 text-xs ${MUTED}`}>{t('core.heard.always')}</p>
    </section>
  );
}

function Security({ own }: { own: Own }) {
  const { user, errors } = usePage<PortalProps & { errors: { form?: string } }>().props;
  const [busy, setBusy] = useState(false);
  const options = { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) };
  const others = own.devices.filter((device) => !device.current);

  return (
    <section className={`${CARD} divide-y divide-[var(--border-subtle)] text-sm`}>
      <h2 className={`${H2} px-5 py-4`}>{t('core.portal.security')}</h2>
      <Line title={t('core.clients.email')}>
        <bdi className="break-all">{user.email}</bdi>
        <span className="block">{t('core.portal.email_help')}</span>
      </Line>
      <Line
        title={t('core.auth.password')}
        action={
          own.mailAvailable && (
            <Button disabled={busy} onClick={() => router.post(`${PORTAL_ACCOUNT}/password`, {}, options)}>
              {t('core.portal.change')}
            </Button>
          )
        }
      >
        {t(own.mailAvailable ? 'core.portal.password_help' : 'core.auth.mail_unavailable')}
        {errors.form && (
          <span role="alert" className="block text-[var(--status-danger)]">
            {errors.form}
          </span>
        )}
      </Line>
      <Line
        title={t('core.two_factor.title')}
        action={
          <Link href="/portal/two-factor" className={LINK}>
            {t(user.hasSecondFactor ? 'core.portal.factor_change' : 'core.portal.factor_turn_on')}
          </Link>
        }
      >
        {t(user.hasSecondFactor ? 'core.portal.factor_on' : 'core.portal.factor_off')}
        {user.hasSecondFactor && own.secondFactorRequired && (
          <span className="block">{t('core.portal.factor_required')}</span>
        )}
      </Line>
      <Line
        title={t('core.portal.devices')}
        action={
          others.length > 0 && (
            <Button disabled={busy} onClick={() => router.delete(`${PORTAL_ACCOUNT}/sessions`, options)}>
              {t('core.portal.end_others')}
            </Button>
          )
        }
      >
        {own.devices.map((device) => (
          <span key={device.id} className="block tabular-nums">
            {[device.browser, device.system].filter(Boolean).join(' · ') || t('core.sessions.unknown_device')}
            {', '}
            {device.current
              ? t('core.portal.this_device')
              : t('core.sessions.last_active', { when: formatDateTime(device.lastActiveAt, user.timeZone) })}
          </span>
        ))}
      </Line>
    </section>
  );
}

function Line({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-3 px-5 py-4">
      <div className="min-w-0 flex-1 basis-52">
        <h3 className="font-medium">{title}</h3>
        <div className={MUTED}>{children}</div>
      </div>
      {action}
    </div>
  );
}
