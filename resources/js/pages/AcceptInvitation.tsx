import type { FormEvent } from 'react';
import { Link, useForm, usePage } from '@inertiajs/react';
import { Button, PasswordField, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CheckingLink, EntryLayout, entryLinkClass, useLinkToken } from '../layouts/EntryLayout';

interface AcceptInvitationProps {
  /** Missing when the link no longer works. */
  invitation: {
    email: string;
    known: boolean;
    /** Whose portal it is, for a contact. */
    client: string;
    /** They already enter the portal of another client, with a password. */
    hasPassword: boolean;
  } | null;
  minCharacters: number;
}

/** Where someone who was invited chooses their password: to the team, or to the portal of the clients. */
export default function AcceptInvitation({ invitation, minCharacters }: AcceptInvitationProps) {
  const { agency } = usePage<SharedProps>().props;
  const { portal, base } = useEntry();
  const path = `${base}/invitation`;
  const opening = useLinkToken(path);
  const form = useForm({ name: '', password: '' });
  const title = !portal
    ? t('core.invitations.join_agency', { agency: agency.name })
    : t(invitation?.hasPassword ? 'core.portal.accept_known_title' : 'core.portal.accept');

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(path);
  };

  if (opening) {
    return (
      <EntryLayout title={title}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!invitation) {
    return (
      <EntryLayout title={t('core.auth.link_invalid')}>
        <p className="text-sm text-[var(--text-secondary)]">
          {portal ? t('core.portal.link_invalid', { agency: agency.name }) : t('core.invitations.link_invalid_help')}
        </p>
        {portal && (
          <Link href={`${base}/login`} className={entryLinkClass}>
            {t('core.auth.sign_in')}
          </Link>
        )}
      </EntryLayout>
    );
  }

  const { email, known, client, hasPassword } = invitation;
  const help = portal
    ? hasPassword
      ? t('core.portal.accept_known_help', { email, client })
      : t('core.portal.accept_help', { email })
    : t(known ? 'core.invitations.join_known_help' : 'core.invitations.join_help', { email });
  const asksName = !known && !portal;

  return (
    <EntryLayout title={title}>
      <form onSubmit={submit} className="space-y-4">
        <p className="text-sm break-words text-[var(--text-secondary)]">{help}</p>
        {/* Lets password managers store the new password for the right account. */}
        <input type="email" name="email" autoComplete="username" value={email} readOnly hidden />
        {asksName && (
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
        {!hasPassword && (
          <PasswordField
            label={t('core.auth.password')}
            name="password"
            autoFocus={!asksName}
            required
            minLength={minCharacters}
            hint={t('core.auth.password_hint', { min: minCharacters })}
            value={form.data.password}
            onChange={(event) => form.setData('password', event.target.value)}
            error={form.errors.password}
          />
        )}
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {portal
            ? t(hasPassword ? 'core.portal.accept_known_action' : 'core.portal.accept_action')
            : t('core.invitations.join')}
        </Button>
      </form>
    </EntryLayout>
  );
}
