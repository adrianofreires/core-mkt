import { Link, router } from '@inertiajs/react';
import { Button, Dialog, formatList, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { useIdentityCheck } from '../components/IdentityCheck';
import { LINK } from '../records/look';

export interface RoleEntry {
  id: string;
  name: string;
  members: number;
  editable: boolean;
  /** How many of the permissions on the screen it has. */
  allows: number;
  /** The role that always allows everything. */
  owner: boolean;
  /** The people who have it, and the e-mails that were invited with it. */
  holders: string[];
  invited: string[];
}

interface DeleteRoleProps {
  role: RoleEntry;
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
  onClose: () => void;
}

// The page of the team has all of them.
const SHOWN = 5;

/** Asks before a role goes away, or says who has to get another one first. */
export function DeleteRole({ role, attempt, onClose }: DeleteRoleProps) {
  const users = [...role.holders, ...role.invited.map((email) => t('core.roles.invitation_of', { email }))];
  if (users.length === 0) {
    return (
      <ConfirmDialog
        title={t('core.roles.delete_question', { name: role.name })}
        confirmLabel={t('core.roles.delete')}
        onConfirm={() => attempt((onError) => router.delete(`/app/roles/${role.id}`, { onError }))}
        onClose={onClose}
      >
        <p className="text-sm">{t('core.roles.delete_help')}</p>
      </ConfirmDialog>
    );
  }
  const names =
    users.length > SHOWN
      ? t('core.form.and_more', { names: users.slice(0, SHOWN).join(', '), count: users.length - SHOWN })
      : formatList(users);

  return (
    <Dialog title={t('core.roles.used_title', { name: role.name })} onClose={onClose}>
      <p className="text-sm break-words">{t('core.roles.used_help', { names })}</p>
      <div className="flex flex-wrap items-center justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.shell.close_menu')}
        </Button>
        <Link href="/app/team" className={LINK}>
          {t('core.roles.open_team')}
        </Link>
      </div>
    </Dialog>
  );
}
