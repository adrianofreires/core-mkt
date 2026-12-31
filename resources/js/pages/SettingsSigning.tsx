import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  CheckboxField,
  IconAlert,
  IconCheck,
  Notice,
  SelectField,
  Switch,
  TextAreaField,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { LINK, MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

const PATH = '/app/settings/signing';

/** papers.SignSettings, without the codes. */
interface Signing {
  enabled: boolean;
  agency: boolean;
  witness: boolean;
  phrase: string;
  remind: number;
  days: number;
  visits: boolean;
  opens: boolean;
}

interface SettingsSigningProps {
  signing: Signing;
  /** What the server has of what a link needs. */
  mails: boolean;
  portal: boolean;
  files: boolean;
  maxPhrase: number;
  reminds: number[];
  days: number[];
}

/** How people sign the documents of the agency (EM-111). */
export default function SettingsSigning(props: SettingsSigningProps) {
  const { signing, mails, portal, files, maxPhrase, reminds, days } = props;
  const { errors, status } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { enabled, agency, witness, phrase, remind, visits, opens } = signing;
  const draft = useDraft({ enabled, agency, witness, phrase, remind, days: signing.days, visits, opens });
  const { value, set } = draft;
  const [busy, setBusy] = useState(false);
  const can = mails && portal;
  const save = () =>
    router.put(PATH, value, {
      preserveScroll: true,
      onStart: () => setBusy(true),
      onFinish: () => setBusy(false),
    });

  return (
    <SettingsLayout>
      {status && !draft.dirty && <Notice tone="positive">{status}</Notice>}
      {errors.enabled && <Notice tone="danger">{errors.enabled}</Notice>}
      <Rows>
        <Row title={t('core.sign.set_link')} about={t('core.sign.set_link_about')}>
          <div className="flex items-start justify-between gap-4 text-sm">
            <div>
              <p className="font-medium">{t('core.sign.set_enabled')}</p>
              <p className={`mt-0.5 text-xs ${MUTED}`}>{t('core.sign.set_enabled_help')}</p>
            </div>
            <Switch
              label={t('core.sign.set_enabled')}
              on={value.enabled}
              disabled={busy || (!can && !enabled)}
              onChange={(on) => set({ enabled: on })}
            />
          </div>
          <ul className="space-y-1.5 text-sm">
            <Check ok={mails} yes={t('core.sign.set_mails')} no={t('core.sign.set_mails_no')} />
            <Check ok={files} yes={t('core.sign.set_files')} no={t('core.sign.set_files_no')} />
            <Check ok={portal} yes={t('core.sign.set_portal')} no={t('core.sign.set_portal_no')} />
          </ul>
          <p className={`text-xs ${MUTED}`}>{t('core.sign.set_advice')}</p>
        </Row>
        <Row title={t('core.sign.set_who')} about={t('core.sign.set_who_about')}>
          <p className="text-sm">{t('core.sign.set_client')}</p>
          <CheckboxField
            label={t('core.sign.set_agency')}
            hint={t('core.sign.set_agency_help')}
            checked={value.agency}
            onChange={(event) => set({ agency: event.target.checked })}
          />
          <CheckboxField
            label={t('core.sign.set_witness')}
            hint={t('core.sign.set_witness_help')}
            checked={value.witness}
            onChange={(event) => set({ witness: event.target.checked })}
          />
        </Row>
        <Row title={t('core.sign.set_phrase')} about={t('core.sign.set_phrase_about')}>
          <TextAreaField
            label={t('core.sign.set_phrase')}
            hint={t('core.sign.set_phrase_help')}
            rows={3}
            maxLength={maxPhrase}
            placeholder={t('core.sign.phrase')}
            value={value.phrase}
            error={errors.phrase}
            onChange={(event) => set({ phrase: event.target.value })}
          />
        </Row>
        <Row title={t('core.sign.set_identity')}>
          <p className="text-sm">{t('core.sign.set_identity_about')}</p>
          <Link href="/app/settings/codes" className={`inline-flex min-h-8 items-center text-sm ${LINK}`}>
            {t('core.settings.codes')}
          </Link>
        </Row>
        <Row title={t('core.sign.set_reminders')} about={t('core.sign.set_reminders_about')}>
          <SelectField
            label={t('core.sign.set_remind')}
            value={String(value.remind)}
            error={errors.remind}
            onChange={(event) => set({ remind: Number(event.target.value) })}
          >
            {reminds.map((one) => (
              <option key={one} value={one}>
                {one ? t('core.sign.set_remind_every', { days: one }) : t('core.sign.set_remind_never')}
              </option>
            ))}
          </SelectField>
          <SelectField
            label={t('core.sign.set_days')}
            value={String(value.days)}
            error={errors.days}
            onChange={(event) => set({ days: Number(event.target.value) })}
          >
            {days.map((one) => (
              <option key={one} value={one}>
                {t('core.sign.set_days_of', { days: one })}
              </option>
            ))}
          </SelectField>
          <p className={`text-xs ${MUTED}`}>{t('core.sign.set_hears')}</p>
        </Row>
        <Row title={t('core.sign.set_reading')}>
          <CheckboxField
            label={t('core.sign.set_visits')}
            hint={t('core.sign.set_visits_help')}
            checked={value.visits}
            onChange={(event) => set({ visits: event.target.checked })}
          />
          <CheckboxField
            label={t('core.sign.set_opens')}
            hint={t('core.sign.set_opens_help')}
            checked={value.opens}
            onChange={(event) => set({ opens: event.target.checked })}
          />
        </Row>
      </Rows>
      <SaveBar dirty={draft.dirty} busy={busy} onSave={save} onCancel={draft.reset} />
    </SettingsLayout>
  );
}

const Check = ({ ok, yes, no }: { ok: boolean; yes: string; no: string }) => (
  <li className="flex items-start gap-2">
    {ok ? (
      <IconCheck className="mt-0.5 size-4 shrink-0 text-[var(--status-positive)]" />
    ) : (
      <IconAlert className="mt-0.5 size-4 shrink-0 text-[var(--status-warning)]" />
    )}
    <span>{ok ? yes : no}</span>
  </li>
);
