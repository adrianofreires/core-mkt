import { useRef } from 'react';
import { router, useForm } from '@inertiajs/react';
import { Avatar, Button, t } from '../../../web/ui-kit';

// The server refuses a larger file too.
const MAX_MEGABYTES = 2;

/** Chooses the image of a client, which is saved at once. */
export function LogoField({ path, name, logo }: { path: string; name: string; logo: string }) {
  const input = useRef<HTMLInputElement>(null);
  const form = useForm<{ logo: File | null }>({ logo: null });

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-3">
        <Avatar name={name} image={logo} square />
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg"
          aria-label={t('core.clients.logo')}
          hidden
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (!file) return;
            form.transform(() => ({ logo: file }));
            form.post(`${path}/logo`, { forceFormData: true, preserveScroll: true });
          }}
        />
        <Button disabled={form.processing} onClick={() => input.current?.click()}>
          {t('core.clients.logo_choose')}
        </Button>
        {logo && (
          <Button variant="ghost" onClick={() => router.delete(`${path}/logo`, { preserveScroll: true })}>
            {t('core.clients.logo_remove')}
          </Button>
        )}
      </div>
      {form.errors.logo ? (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {form.errors.logo}
        </p>
      ) : (
        <p className="text-xs text-[var(--text-secondary)]">{t('core.clients.logo_help', { max: MAX_MEGABYTES })}</p>
      )}
    </div>
  );
}
