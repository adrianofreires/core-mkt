import { useState, type FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Button, Dialog, Notice, SelectField, TextField, formatDateTime, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { PageLinks } from '../hours/PageLinks';
import type { Page } from '../hours/types';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import { Item } from '../settings/parts';

const INVITATIONS = '/app/invitations';

interface Invitation {
  id: string;
  email: string;
  role: string;
  sent: boolean;
  expired: boolean;
  expiresAt: string;
}

interface InvitationsProps {
  pages: Page[];
  /** False when the installation cannot send e-mails. */
  available: boolean;
  /** Those that the person may give. */
  roles: { id: string; name: string }[];
  invitations: Invitation[];
}

/** Who was invited to the team and has not come yet. */
export default function Invitations({ pages, available, roles, invitations }: InvitationsProps) {
  const { url, props } = usePage<SharedProps & { errors: { form?: string } }>();
  const { user, errors, status } = props;
  const [inviting, setInviting] = useState(available && new URLSearchParams(url.split('?')[1]).has('new'));
  const { attempt, dialog } = useIdentityCheck();

  return (
    <AgencyLayout
      title={t('core.member.title')}
      subtitle={t('core.member.description')}
      actions={
        available && (
          <Button variant="primary" onClick={() => setInviting(true)}>
            {t('core.team.invite')}
          </Button>
        )
      }
    >
      <div className="space-y-4">
        {dialog}
        {inviting && <InviteDialog roles={roles} onClose={() => setInviting(false)} attempt={attempt} />}
        <PageLinks current={INVITATIONS} pages={pages} />
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {status && !errors.form && <Notice tone="positive">{status}</Notice>}
        {!available && <Notice tone="warning">{t('core.auth.mail_unavailable')}</Notice>}
        {invitations.length === 0 && (
          <p className={`${CARD} px-5 py-12 text-center text-sm ${MUTED}`}>{t('core.member.no_invitations')}</p>
        )}
        {invitations.length > 0 && (
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {invitations.map(({ id, email, role, sent, expired, expiresAt }) => {
              const when = formatDateTime(expiresAt, user.timeZone);

              return (
                <Item
                  key={id}
                  title={<bdi>{email}</bdi>}
                  actions={
                    <span className="flex gap-1">
                      {available && (
                        <Button
                          variant="ghost"
                          aria-label={t('core.invitations.resend_named', { email })}
                          onClick={() =>
                            attempt((onError) =>
                              router.post(`${INVITATIONS}/${id}/resend`, {}, { preserveScroll: true, onError }),
                            )
                          }
                        >
                          {t('core.invitations.resend')}
                        </Button>
                      )}
                      <Button
                        variant="ghost"
                        aria-label={t('core.invitations.revoke_named', { email })}
                        onClick={() => router.delete(`${INVITATIONS}/${id}`, { preserveScroll: true })}
                      >
                        {t('core.invitations.revoke')}
                      </Button>
                    </span>
                  }
                >
                  <p>
                    <bdi>{role}</bdi>
                    {' · '}
                    {expired
                      ? t('core.invitations.expired', { when })
                      : sent
                        ? t('core.invitations.expires', { when })
                        : t('core.invitations.not_sent')}
                  </p>
                </Item>
              );
            })}
          </ul>
        )}
        <p className={`max-w-[65ch] text-start text-xs ${MUTED}`}>{t('core.member.password_help')}</p>
      </div>
    </AgencyLayout>
  );
}

interface InviteDialogProps {
  roles: InvitationsProps['roles'];
  onClose: () => void;
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
}

function InviteDialog({ roles, onClose, attempt }: InviteDialogProps) {
  const form = useForm({ email: '', role: '' });
  const submit = (event: FormEvent) => {
    event.preventDefault();
    attempt((onError) => form.post(INVITATIONS, { preserveScroll: true, onSuccess: onClose, onError }));
  };

  return (
    <Dialog title={t('core.team.invite')} onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <TextField
          label={t('core.auth.email')}
          type="email"
          name="email"
          dir="ltr"
          autoComplete="off"
          autoFocus
          required
          value={form.data.email}
          onChange={(event) => form.setData('email', event.target.value)}
          error={form.errors.email}
        />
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
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={form.processing}>
            {t('core.invitations.invite')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
