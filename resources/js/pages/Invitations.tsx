import type { FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Button, Notice, SelectField, TextField, formatDateTime, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

const PATH = '/app/invitations';

interface Invitation {
  id: string;
  email: string;
  role: string;
  sent: boolean;
  expired: boolean;
  expiresAt: string;
}

interface InvitationsProps {
  /** False when the installation cannot send e-mails. */
  available: boolean;
  roles: { id: string; name: string }[];
  invitations: Invitation[];
}

export default function Invitations({ available, roles, invitations }: InvitationsProps) {
  const { user, errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const form = useForm({ email: '', role: '' });

  const { attempt, dialog } = useIdentityCheck();

  const submit = (event: FormEvent) => {
    event.preventDefault();
    attempt((onError) => form.post(PATH, { preserveScroll: true, onSuccess: () => form.reset('email'), onError }));
  };

  return (
    <AgencyLayout title={t('core.nav.invitations')} subtitle={t('core.invitations.description')}>
      <div className="max-w-3xl space-y-6">
        {dialog}
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {available ? (
          <form
            onSubmit={submit}
            className="flex flex-wrap items-start gap-4 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5"
          >
            <div className="min-w-56 flex-1">
              <TextField
                label={t('core.auth.email')}
                type="email"
                name="email"
                dir="ltr"
                autoComplete="off"
                required
                value={form.data.email}
                onChange={(event) => form.setData('email', event.target.value)}
                error={form.errors.email}
              />
            </div>
            <div className="min-w-40">
              <SelectField
                label={t('core.invitations.role')}
                name="role"
                required
                value={form.data.role}
                onChange={(event) => form.setData('role', event.target.value)}
                error={form.errors.role}
              >
                {/* No default: the first role is the owner's. */}
                <option value="" disabled>
                  {t('core.invitations.choose_role')}
                </option>
                {roles.map((role) => (
                  <option key={role.id} value={role.id}>
                    {role.name}
                  </option>
                ))}
              </SelectField>
            </div>
            <Button type="submit" variant="primary" className="mt-6.5" disabled={form.processing}>
              {t('core.invitations.invite')}
            </Button>
          </form>
        ) : (
          <Notice tone="warning">{t('core.auth.mail_unavailable')}</Notice>
        )}

        {invitations.length === 0 ? (
          <p className="text-start text-sm text-[var(--text-secondary)]">{t('core.invitations.empty')}</p>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
            {invitations.map(({ id, email, role, sent, expired, expiresAt }) => {
              const when = formatDateTime(expiresAt, user.timeZone);

              return (
                <li key={id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
                  <div className="min-w-0 space-y-1 text-start">
                    <p className="text-sm font-medium break-words">
                      <bdi>{email}</bdi>
                    </p>
                    <p className="text-xs tabular-nums text-[var(--text-secondary)]">
                      {role}
                      {' · '}
                      {expired
                        ? t('core.invitations.expired', { when })
                        : sent
                          ? t('core.invitations.expires', { when })
                          : t('core.invitations.not_sent')}
                    </p>
                  </div>
                  <div className="flex gap-2">
                    {available && (
                      <Button
                        aria-label={t('core.invitations.resend_named', { email })}
                        onClick={() =>
                          attempt((onError) => router.post(`${PATH}/${id}/resend`, {}, { preserveScroll: true, onError }))
                        }
                      >
                        {t('core.invitations.resend')}
                      </Button>
                    )}
                    <Button
                      variant="ghost"
                      aria-label={t('core.invitations.revoke_named', { email })}
                      onClick={() => router.delete(`${PATH}/${id}`, { preserveScroll: true })}
                    >
                      {t('core.invitations.revoke')}
                    </Button>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </AgencyLayout>
  );
}
