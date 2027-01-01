import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { CheckboxField, Notice, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { LINK } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

const PATH = '/app/settings/codes';

interface SettingsCodesProps {
  /** papers.Codes. */
  codes: { codeOpen: boolean; codeSign: boolean; codePiece: boolean };
  /** People sign by a link. */
  enabled: boolean;
}

/** Where somebody without an account types a code from their e-mail (EM-111). */
export default function SettingsCodes({ codes, enabled }: SettingsCodesProps) {
  const { status } = usePage<SharedProps>().props;
  const { value, dirty, set, reset } = useDraft(codes);
  const [busy, setBusy] = useState(false);
  const save = () =>
    router.put(PATH, value, {
      preserveScroll: true,
      onStart: () => setBusy(true),
      onFinish: () => setBusy(false),
    });

  return (
    <SettingsLayout>
      {status && !dirty && <Notice tone="positive">{status}</Notice>}
      <Rows>
        <Row title={t('core.sign.codes_documents')}>
          {!enabled && (
            <>
              <p className="text-sm">{t('core.sign.codes_off')}</p>
              <Link href="/app/settings/signing" className={`inline-flex min-h-8 items-center ${LINK}`}>
                {t('core.settings.signing')}
              </Link>
            </>
          )}
          <CheckboxField
            label={t('core.sign.codes_open')}
            hint={t('core.sign.codes_open_help')}
            checked={value.codeOpen}
            onChange={(event) => set({ codeOpen: event.target.checked })}
          />
          <CheckboxField
            label={t('core.sign.codes_sign')}
            hint={t('core.sign.codes_sign_help')}
            checked={value.codeSign}
            onChange={(event) => set({ codeSign: event.target.checked })}
          />
          {!value.codeOpen && !value.codeSign && <Notice tone="warning">{t('core.sign.codes_none')}</Notice>}
        </Row>
        <Row title={t('core.sign.codes_pieces')}>
          <CheckboxField
            label={t('core.sign.codes_piece')}
            hint={t('core.sign.codes_piece_help')}
            checked={value.codePiece}
            onChange={(event) => set({ codePiece: event.target.checked })}
          />
          {!value.codePiece && <Notice tone="warning">{t('core.sign.codes_piece_none')}</Notice>}
        </Row>
        <Row title={t('core.sign.codes_always')} about={t('core.sign.codes_always_about')}>
          <ul className="list-disc space-y-1 ps-5 text-sm">
            <li>{t('core.sign.codes_always_portal')}</li>
            <li>{t('core.sign.codes_always_team')}</li>
          </ul>
        </Row>
      </Rows>
      <SaveBar dirty={dirty} busy={busy} onSave={save} onCancel={reset} />
    </SettingsLayout>
  );
}
