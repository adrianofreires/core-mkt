import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useIdentityCheck } from '../components/IdentityCheck';
import { CARD, LINK } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { Item } from '../settings/parts';

interface Module {
  id: string;
  name: string;
  description: string;
  version: string;
  enabled: boolean;
  /** The page with its options, or empty. */
  settings: string;
  /** What the module says that turning it off does, or empty. */
  disableHelp: string;
}

export default function Modules({ modules }: { modules: Module[] }) {
  const { attempt, dialog } = useIdentityCheck();
  const [disabling, setDisabling] = useState<Module | null>(null);

  const address = (module: Module) => `/app/modules/${module.id}/activation`;

  return (
    <SettingsLayout title={t('core.nav.modules')} help={t('core.modules.description')}>
      {dialog}
      {disabling && (
        <ConfirmDialog
          title={t('core.modules.disable_question', { name: disabling.name })}
          confirmLabel={t('core.modules.disable')}
          onConfirm={() => attempt((onError) => router.delete(address(disabling), { onError }))}
          onClose={() => setDisabling(null)}
        >
          <p className="text-start text-sm text-[var(--text-secondary)]">
            {disabling.disableHelp || t('core.modules.disable_help')}
          </p>
        </ConfirmDialog>
      )}
      <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
        {modules.map((module) => (
          <Item
            key={module.id}
            title={module.name}
            actions={
              module.enabled ? (
                <span className="flex items-center gap-1">
                  {module.settings && (
                    <Link
                      href={module.settings}
                      aria-label={t('core.modules.configure_named', { name: module.name })}
                      className={LINK}
                    >
                      {t('core.modules.configure')}
                    </Link>
                  )}
                  <Button
                    variant="ghost"
                    aria-label={t('core.modules.disable_named', { name: module.name })}
                    onClick={() => setDisabling(module)}
                  >
                    {t('core.modules.disable')}
                  </Button>
                </span>
              ) : (
                <Button
                  aria-label={t('core.modules.enable_named', { name: module.name })}
                  onClick={() => attempt((onError) => router.post(address(module), {}, { onError }))}
                >
                  {t('core.modules.enable')}
                </Button>
              )
            }
          >
            <p>{module.description}</p>
            <p>
              {module.enabled ? t('core.modules.on') : t('core.modules.off')}
              {' · '}
              <bdi>{module.version}</bdi>
            </p>
          </Item>
        ))}
      </ul>
    </SettingsLayout>
  );
}
