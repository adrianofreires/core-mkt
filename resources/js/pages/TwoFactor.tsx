import { router, usePage } from '@inertiajs/react';
import { Button, Notice, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

const PATH = '/app/two-factor';

interface TwoFactorProps {
  enabled: boolean;
  /** The role does not allow turning it off. */
  required: boolean;
  recoveryCodesLeft: number;
}

export default function TwoFactor({ enabled, required, recoveryCodesLeft }: TwoFactorProps) {
  const { status, errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const { attempt, dialog } = useIdentityCheck();

  const setUp = () => attempt((onError) => router.post(PATH, {}, { onError }));

  return (
    <AgencyLayout title={t('core.two_factor.title')} subtitle={t('core.two_factor.description')}>
      <div className="max-w-3xl space-y-6">
        {dialog}
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {status && !errors.form && <Notice tone="positive">{status}</Notice>}
        <section className="space-y-4 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5 text-start">
          <div className="space-y-1">
            <p className="text-sm font-medium">{enabled ? t('core.two_factor.on') : t('core.two_factor.off')}</p>
            {enabled && (
              <p className="text-sm tabular-nums text-[var(--text-secondary)]">
                {t('core.two_factor.codes_left', { count: recoveryCodesLeft })}
              </p>
            )}
            {enabled && required && (
              <p className="text-sm text-[var(--text-secondary)]">{t('core.two_factor.required')}</p>
            )}
          </div>
          {enabled ? (
            <div className="flex flex-wrap gap-2">
              <Button onClick={() => attempt((onError) => router.post(`${PATH}/recovery-codes`, {}, { onError }))}>
                {t('core.two_factor.renew_codes')}
              </Button>
              <Button onClick={setUp}>{t('core.two_factor.replace')}</Button>
              {!required && (
                <Button variant="ghost" onClick={() => attempt((onError) => router.delete(PATH, { onError }))}>
                  {t('core.two_factor.disable')}
                </Button>
              )}
            </div>
          ) : (
            <Button variant="primary" onClick={setUp}>
              {t('core.two_factor.enable')}
            </Button>
          )}
        </section>
      </div>
    </AgencyLayout>
  );
}
