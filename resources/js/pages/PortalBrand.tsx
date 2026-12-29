import { usePage } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { BrandView } from '../clients/BrandView';
import { isEmpty, type Brand } from '../clients/brand';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_H1 } from '../portal/look';
import { CARD } from '../records/look';

/** The brand of the client, to read and to download. */
export default function PortalBrand({ brand }: { brand: Brand }) {
  const { agency, portal } = usePage<PortalProps>().props;

  return (
    <PortalLayout>
      <div className="space-y-6">
        <h1 className={PORTAL_H1}>{t('core.portal.brand_of', { client: portal.client })}</h1>
        {isEmpty(brand) ? (
          <section className={`${CARD} p-6 text-sm`}>{t('core.portal.brand_empty', { agency: agency.name })}</section>
        ) : (
          <BrandView brand={brand} />
        )}
      </div>
    </PortalLayout>
  );
}
