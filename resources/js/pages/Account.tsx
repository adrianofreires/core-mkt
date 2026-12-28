import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, TextField, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { AccountLayout, useDraft } from '../settings/SectionLayout';
import { LanguageField, TimeZoneField } from '../settings/fields';
import { Row, Rows, SaveBar } from '../settings/parts';
import { ContactFields, ProfilePhoto, SignatureField, draftOf, type ProfileDraft } from '../team/fields';
import type { Limits, StaffProfile } from '../team/types';

const PATH = '/app/account/profile';

interface AccountProps {
  /** What the agency where the person is now knows about them. */
  own: StaffProfile;
  limits: Limits;
  profile: { name: string; locale: string; timeZone: string };
  locales: string[];
  maxNameLength: number;
  /** False when the installation cannot send e-mails. */
  mailAvailable: boolean;
}

export default function Account({ own, limits, profile, locales, maxNameLength, mailAvailable }: AccountProps) {
  const { user, agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { value, dirty, set, reset } = useDraft({ ...profile, own: draftOf(own) });
  const part = {
    value: value.own,
    errors,
    limits,
    set: (some: Partial<ProfileDraft>) => set({ own: { ...value.own, ...some } }),
  };
  const [busy, setBusy] = useState(false);
  const options = { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) };

  return (
    <AccountLayout>
      <Rows>
        <Row title={t('core.account.you')} about={t('core.account.you_help')}>
          <TextField
            label={t('core.account.name')}
            autoComplete="name"
            maxLength={maxNameLength}
            value={value.name}
            error={errors.name ?? (value.name.trim() ? undefined : t('core.form.required'))}
            onChange={(event) => set({ name: event.target.value })}
          />
          <LanguageField
            label={t('core.home.language')}
            locales={locales}
            value={value.locale}
            error={errors.locale}
            onChange={(locale) => set({ locale })}
          />
          <TimeZoneField
            label={t('core.home.time_zone')}
            hint={t('core.account.time_zone_help')}
            value={value.timeZone}
            error={errors.timeZone}
            onChange={(timeZone) => set({ timeZone })}
          />
        </Row>
        <Row title={t('core.account.here')} about={t('core.account.here_help', { agency: agency.name })}>
          <ProfilePhoto {...part} name={value.name} saved={own.photo} />
          <ContactFields {...part} />
          <SignatureField {...part} />
        </Row>
        <Row title={t('core.account.entry')}>
          <p className="text-sm break-words">
            <bdi>{user.email}</bdi>
          </p>
          {mailAvailable && (
            <Button disabled={busy} onClick={() => router.post('/app/account/password', {}, options)}>
              {t('core.account.password')}
            </Button>
          )}
          <p className={`text-xs ${MUTED}`}>
            {mailAvailable ? t('core.account.password_help') : t('core.auth.mail_unavailable')}
          </p>
        </Row>
      </Rows>
      <SaveBar
        dirty={dirty}
        ready={!!value.name.trim()}
        busy={busy}
        onSave={() => router.put(PATH, { ...value }, { ...options, onSuccess: reset })}
        onCancel={reset}
      />
    </AccountLayout>
  );
}
