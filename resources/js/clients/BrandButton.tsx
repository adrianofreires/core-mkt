import { useState } from 'react';
import { Button, Drawer, t } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import type { Brand } from './brand';
import { BrandView } from './BrandView';

/** Shows the brand of the client over a task or a project of it. */
export function BrandButton({ address }: { address: string }) {
  const [brand, setBrand] = useState<Brand | false>();
  const [open, setOpen] = useState(false);
  const show = async () => {
    setOpen(true);
    setBrand(undefined);
    try {
      const answer = await fetch(address, { headers: { Accept: 'application/json' }, redirect: 'manual' });
      if (!answer.ok) throw new Error(`The brand answered ${answer.status}`);
      setBrand((await answer.json()) as Brand);
    } catch {
      setBrand(false);
    }
  };

  return (
    <>
      <Button onClick={() => void show()}>{t('core.client_brand.see')}</Button>
      {open && (
        <Drawer
          title={brand ? t('core.client_brand.of', { name: brand.client }) : t('core.client_brand.tab')}
          onClose={() => setOpen(false)}
        >
          {brand ? (
            <BrandView brand={brand} />
          ) : (
            <p role="status" className={`text-sm ${MUTED}`}>
              {t(brand === false ? 'core.client_brand.failed' : 'core.client_brand.loading')}
            </p>
          )}
        </Drawer>
      )}
    </>
  );
}
