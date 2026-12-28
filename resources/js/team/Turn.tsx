import { useEffect, useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, Dialog, formatNumber, moduleText, t } from '../../../web/ui-kit';
import { ANCHOR } from '../clients/parts';
import type { useIdentityCheck } from '../components/IdentityCheck';

interface Work {
  label: string;
  count: number;
  path: string;
}

/** Passwords of clients that the person knows. */
interface Passwords {
  known: { access: string; name: string; clientName: string }[];
  /** All of them, also those that whoever looks may not see. */
  count: number;
}

interface TurnProps {
  id: string;
  name: string;
  suspended: boolean;
  /** Of the page, which outlives this dialog. */
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
  onClose: () => void;
}

/** Asks before someone loses their access, or gets it back. */
export function Turn({ id, name, suspended, attempt, onClose }: TurnProps) {
  const path = `/app/team/${id}`;
  const [open, setOpen] = useState<Work[]>([]);
  const [passwords, setPasswords] = useState<Passwords | null>(null);
  useEffect(() => {
    if (suspended) return;
    const gone = new AbortController();
    fetch(`${path}/open-work`, { headers: { Accept: 'application/json' }, signal: gone.signal })
      .then((response) =>
        response.ok ? (response.json() as Promise<{ open: Work[]; passwords: Passwords | null }>) : null,
      )
      .then((answer) => {
        if (!answer) return;
        setOpen(answer.open);
        setPasswords(answer.passwords);
      })
      .catch(() => {}); // It only helps: nothing depends on it.

    return () => gone.abort();
  }, [path, suspended]);

  const turn = () => {
    onClose();
    attempt((onError) => {
      const options = { preserveScroll: true, onError };
      if (suspended) router.delete(`${path}/suspension`, options);
      else router.post(`${path}/suspension`, {}, options);
    });
  };

  return (
    <Dialog
      title={suspended ? t('core.member.turn_on_question', { name }) : t('core.member.turn_off_question', { name })}
      onClose={onClose}
    >
      <p className="text-sm">{suspended ? t('core.member.turn_on_help') : t('core.member.turn_off_help')}</p>
      {open.length > 0 && (
        <div className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
          <p>{t('core.member.still_open')}</p>
          <ul className="mt-1 space-y-1">
            {open.map((one) => (
              <li key={one.path}>
                <Link href={one.path} className={`${ANCHOR} tabular-nums`}>
                  {moduleText(one.label)} ({formatNumber(one.count)})
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}
      {passwords && (
        <div className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
          <p>{t('core.member.knows_passwords', { count: passwords.count })}</p>
          <ul className="mt-1 list-disc space-y-1 ps-5">
            {passwords.known.map((one) => (
              <li key={one.access} className="break-words">
                {t('core.access.of_client', { access: one.name, client: one.clientName })}
              </li>
            ))}
            {passwords.count > passwords.known.length && (
              <li>{t('core.member.unseen_passwords', { count: passwords.count - passwords.known.length })}</li>
            )}
          </ul>
        </div>
      )}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button variant={suspended ? 'primary' : 'danger'} onClick={turn}>
          {suspended ? t('core.team.reactivate') : t('core.team.suspend')}
        </Button>
      </div>
    </Dialog>
  );
}
