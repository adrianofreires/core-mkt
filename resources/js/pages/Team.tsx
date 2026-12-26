import { useState, type FormEvent } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  Dialog,
  Notice,
  SelectField,
  TextField,
  formatDateTime,
  formatMoney,
  formatNumber,
  t,
} from '../../../web/ui-kit';
import type { DataScope } from '../components/DataScopeField';
import { useIdentityCheck } from '../components/IdentityCheck';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { Item } from '../settings/parts';

const INVITATIONS = '/app/invitations';

export interface Member {
  id: string;
  name: string;
  email: string;
  roleId: string;
  role: string;
  dataScope: DataScope;
  suspended: boolean;
  hasSecondFactor: boolean;
  self: boolean;
  /** False for oneself, and for whoever has a role that allows more. */
  manageable: boolean;
  /** How many minutes the person works in a week. */
  week: number;
  /** What the agency charges for an hour, for whoever sees values. */
  rate?: number;
}

interface Invitation {
  id: string;
  email: string;
  role: string;
  sent: boolean;
  expired: boolean;
  expiresAt: string;
}

interface TeamProps {
  members: Member[];
  /** False when the installation cannot send e-mails. */
  available: boolean;
  /** Those that the person may give. */
  roles: { id: string; name: string }[];
  invitations: Invitation[];
}

const LIST = `${CARD} divide-y divide-[var(--border-subtle)]`;

export default function Team({ members, available, roles, invitations }: TeamProps) {
  const { user, agency } = usePage<SharedProps>().props;
  const [inviting, setInviting] = useState(false);
  const { attempt, dialog } = useIdentityCheck();

  return (
    <SettingsLayout
      help={t('core.team.description')}
      action={
        available && (
          <Button variant="primary" onClick={() => setInviting(true)}>
            {t('core.team.invite')}
          </Button>
        )
      }
    >
      {dialog}
      {inviting && <InviteDialog roles={roles} onClose={() => setInviting(false)} attempt={attempt} />}
      {!available && <Notice tone="warning">{t('core.auth.mail_unavailable')}</Notice>}
      {invitations.length > 0 && (
        <section className="space-y-2">
          <h3 className="text-sm font-medium">{t('core.invitations.open')}</h3>
          <ul className={LIST}>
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
        </section>
      )}
      <section className="space-y-2">
        {invitations.length > 0 && <h3 className="text-sm font-medium">{t('core.team.members')}</h3>}
        <ul className={LIST}>
          {members.map((member) => (
            <Item
              key={member.id}
              title={
                <span className="inline-flex items-center gap-2">
                  <Avatar name={member.name} />
                  <span>
                    <bdi>{member.name}</bdi>
                    {member.self && <span className={`font-normal ${MUTED}`}>{` (${t('core.team.you')})`}</span>}
                  </span>
                </span>
              }
              actions={
                <Link
                  href={`/app/team/${member.id}`}
                  aria-label={t('core.team.profile_named', { name: member.name })}
                  className={`rounded-md px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)] ${MUTED}`}
                >
                  {t('core.team.profile_open')}
                </Link>
              }
            >
              <p>
                <bdi>{member.email}</bdi>
              </p>
              <p>
                <bdi>{member.role}</bdi>
                {' · '}
                {t(`core.data_scope.${member.dataScope}`)}
                {!member.hasSecondFactor && ` · ${t('core.team.no_second_factor')}`}
              </p>
              <p>
                {t('core.hours.per_week', { hours: formatNumber(member.week / 60) })}
                {member.rate !== undefined &&
                  ` · ${member.rate ? t('core.hours.rate_plain', { rate: formatMoney(member.rate, agency.currency) }) : t('core.team.no_rate')}`}
              </p>
              {member.suspended && (
                <p className="font-medium text-[var(--status-warning)]">{t('core.team.suspended')}</p>
              )}
            </Item>
          ))}
        </ul>
      </section>
    </SettingsLayout>
  );
}

interface InviteDialogProps {
  roles: TeamProps['roles'];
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
