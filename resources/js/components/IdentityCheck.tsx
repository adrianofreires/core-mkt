import { useState, type FormEvent, type ReactNode } from 'react';
import { useForm, usePage } from '@inertiajs/react';
import { Button, Dialog, Notice, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from '../layouts/AgencyLayout';

type Errors = Record<string, unknown>;

/** A request to the server that passes onError on to Inertia. */
type Visit = (onError: (errors: Errors) => void) => void;

/**
 * For sensitive actions, which the server refuses with the error "identity" until the person confirms
 * who they are. attempt() then asks for it and repeats the action. The page renders the dialog.
 */
export function useIdentityCheck(): { attempt: (visit: Visit) => void; dialog: ReactNode } {
  const [waiting, setWaiting] = useState<Visit | null>(null);

  const attempt = (visit: Visit) =>
    visit((errors) => {
      if (errors.identity) setWaiting(() => visit);
    });

  const dialog = waiting && (
    <IdentityDialog
      onClose={() => setWaiting(null)}
      onConfirmed={() => {
        setWaiting(null);
        attempt(waiting);
      }}
    />
  );

  return { attempt, dialog };
}

function IdentityDialog({ onClose, onConfirmed }: { onClose: () => void; onConfirmed: () => void }) {
  const { identity } = useEntry();
  const { user } = usePage<SharedProps>().props;
  const field = user.hasSecondFactor ? 'code' : 'password';
  const form = useForm<{ code: string; password: string; form?: string }>({ code: '', password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(identity, { preserveScroll: true, onSuccess: onConfirmed, onError: () => form.reset(field) });
  };

  return (
    <Dialog title={t('core.identity.title')} onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <p className="text-sm text-[var(--text-secondary)]">
          {user.hasSecondFactor ? t('core.identity.code_help') : t('core.identity.password_help')}
        </p>
        {form.errors.form && <Notice tone="danger">{form.errors.form}</Notice>}
        <TextField
          label={user.hasSecondFactor ? t('core.two_factor.app_code') : t('core.auth.password')}
          type={user.hasSecondFactor ? 'text' : 'password'}
          name={field}
          dir="ltr"
          autoComplete={user.hasSecondFactor ? 'one-time-code' : 'current-password'}
          autoFocus
          required
          value={form.data[field]}
          onChange={(event) => form.setData(field, event.target.value)}
          error={form.errors[field]}
        />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.identity.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={form.processing}>
            {t('core.identity.confirm')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
