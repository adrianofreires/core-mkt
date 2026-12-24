import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, Notice, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useIdentityCheck } from '../components/IdentityCheck';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

interface Module {
  id: string;
  name: string;
  description: string;
  version: string;
  enabled: boolean;
}

export default function Modules({ modules }: { modules: Module[] }) {
  const { status, errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const { attempt, dialog } = useIdentityCheck();
  const [disabling, setDisabling] = useState<Module | null>(null);

  const address = (module: Module) => `/app/modules/${module.id}/activation`;

  return (
    <AgencyLayout title={t('core.nav.modules')} subtitle={t('core.modules.description')}>
      <div className="max-w-3xl space-y-6">
        {dialog}
        {disabling && (
          <ConfirmDialog
            title={t('core.modules.disable_question', { name: disabling.name })}
            confirmLabel={t('core.modules.disable')}
            onConfirm={() => attempt((onError) => router.delete(address(disabling), { onError }))}
            onClose={() => setDisabling(null)}
          >
            <p className="text-start text-sm text-[var(--text-secondary)]">{t('core.modules.disable_help')}</p>
          </ConfirmDialog>
        )}
        {errors.form ? (
          <Notice tone="danger">{errors.form}</Notice>
        ) : (
          status && <Notice tone="positive">{status}</Notice>
        )}
        <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
          {modules.map((module) => (
            <li key={module.id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
              <div className="min-w-0 flex-1 basis-64 space-y-1 text-start">
                <p className="text-sm font-medium break-words">{module.name}</p>
                <p className="text-sm break-words text-[var(--text-secondary)]">{module.description}</p>
                <p className="text-xs tabular-nums text-[var(--text-secondary)]">
                  {module.enabled ? t('core.modules.on') : t('core.modules.off')}
                  {' · '}
                  <bdi>{module.version}</bdi>
                </p>
              </div>
              {module.enabled ? (
                <Button
                  variant="ghost"
                  aria-label={t('core.modules.disable_named', { name: module.name })}
                  onClick={() => setDisabling(module)}
                >
                  {t('core.modules.disable')}
                </Button>
              ) : (
                <Button
                  aria-label={t('core.modules.enable_named', { name: module.name })}
                  onClick={() => attempt((onError) => router.post(address(module), {}, { onError }))}
                >
                  {t('core.modules.enable')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      </div>
    </AgencyLayout>
  );
}
