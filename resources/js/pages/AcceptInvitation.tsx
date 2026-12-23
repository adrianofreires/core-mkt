import type { FormEvent } from 'react';
import { useForm, usePage } from '@inertiajs/react';
import { Button, PasswordField, TextField, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CheckingLink, EntryLayout, useLinkToken } from '../layouts/EntryLayout';

const PATH = '/auth/agency/invitation';

interface AcceptInvitationProps {
  /** Missing when the link no longer works. */
  invitation: { email: string; known: boolean } | null;
  minCharacters: number;
}

export default function AcceptInvitation({ invitation, minCharacters }: AcceptInvitationProps) {
  const { agency } = usePage<SharedProps>().props;
  const opening = useLinkToken(PATH);
  const form = useForm({ name: '', password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(PATH);
  };

  if (opening) {
    return (
      <EntryLayout title={t('core.invitations.join_agency', { agency: agency.name })}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!invitation) {
    return (
      <EntryLayout title={t('core.auth.link_invalid')}>
        <p className="text-sm text-[var(--text-secondary)]">{t('core.invitations.link_invalid_help')}</p>
      </EntryLayout>
    );
  }

  return (
    <EntryLayout title={t('core.invitations.join_agency', { agency: agency.name })}>
      <form onSubmit={submit} className="space-y-4">
        <p className="text-sm break-words text-[var(--text-secondary)]">
          {t(invitation.known ? 'core.invitations.join_known_help' : 'core.invitations.join_help', {
            email: invitation.email,
          })}
        </p>
        {/* Lets password managers store the new password for the right account. */}
        <input type="email" name="email" autoComplete="username" value={invitation.email} readOnly hidden />
        {!invitation.known && (
          <TextField
            label={t('core.invitations.your_name')}
            name="name"
            autoComplete="name"
            autoFocus
            required
            maxLength={120}
            value={form.data.name}
            onChange={(event) => form.setData('name', event.target.value)}
            error={form.errors.name}
          />
        )}
        <PasswordField
          label={t('core.auth.password')}
          name="password"
          autoFocus={invitation.known}
          required
          minLength={minCharacters}
          hint={t('core.auth.password_hint', { min: minCharacters })}
          value={form.data.password}
          onChange={(event) => form.setData('password', event.target.value)}
          error={form.errors.password}
        />
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {t('core.invitations.join')}
        </Button>
      </form>
    </EntryLayout>
  );
}
