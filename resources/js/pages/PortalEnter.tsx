import { t } from '../../../web/ui-kit';
import { EntryLayout, useLinkToken } from '../layouts/EntryLayout';

/** Where someone of the agency arrives to see the portal as a client. */
export default function PortalEnter() {
  const opening = useLinkToken('/auth/portal/enter');

  return (
    <EntryLayout title={opening ? t('core.portal.preview') : t('core.auth.link_invalid')}>
      <p role="status" className="text-sm text-[var(--text-secondary)]">
        {opening ? t('core.portal.preview_opening') : t('core.portal.preview_invalid')}
      </p>
    </EntryLayout>
  );
}
