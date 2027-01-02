import { moduleText, t } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import { AutoChoice, type Auto } from '../settings/AutoChoice';
import { RemindChoice, type Reminding } from '../settings/RemindChoice';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/invoices';

interface SettingsInvoicesProps {
  /** The start of the keys of the texts of the module. */
  texts: string;
  /** Each one is null for who may not choose it. */
  creating: Auto | null;
  sending: Auto | null;
  reminding: Reminding | null;
  /** The server has pages for the clients, and sends e-mails. */
  maySend: boolean;
}

/** What the system does on its own with the invoices. */
export default function SettingsInvoices({ texts, creating, sending, reminding, maySend }: SettingsInvoicesProps) {
  return (
    <SettingsLayout help={t('core.invoices.help')}>
      {creating ? (
        <AutoChoice
          title={moduleText(`${texts}ready_auto`)}
          about={moduleText(`${texts}ready_auto_about`)}
          auto={creating}
          path={`${PATH}/creating`}
        />
      ) : (
        <p className={`text-sm ${MUTED}`}>{t('core.invoices.no_contracts')}</p>
      )}
      {sending && (
        <AutoChoice
          title={t('core.invoices.sending')}
          about={t('core.invoices.sending_about')}
          auto={sending}
          path={`${PATH}/sending`}
          needs={maySend ? undefined : t('core.invoices.sending_needs')}
        />
      )}
      {reminding && <RemindChoice reminding={reminding} path={`${PATH}/reminding`} maySend={maySend} />}
    </SettingsLayout>
  );
}
