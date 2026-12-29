import { Link } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { PortalLayout } from '../layouts/PortalLayout';
import { PORTAL } from '../portal/look';
import { MUTED } from '../records/look';

/** The same for a page that does not exist and for one that the person may not open. */
export default function PortalMissing() {
  return (
    <PortalLayout>
      <div className="mx-auto max-w-md space-y-3 py-12 text-center">
        <h1 className="text-xl font-semibold">{t('core.portal.missing')}</h1>
        <p className={`text-sm ${MUTED}`}>{t('core.portal.missing_help')}</p>
        <p>
          <Link href={PORTAL} className="text-sm underline underline-offset-4">
            {t('core.portal.back_home')}
          </Link>
        </p>
      </div>
    </PortalLayout>
  );
}
