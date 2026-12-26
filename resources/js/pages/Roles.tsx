import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { IconButton, IconPencil, IconTrash, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { CARD, LINK, MUTED } from '../records/look';
import { DeleteRole, type RoleEntry } from '../settings/DeleteRole';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/roles';

interface RolesProps {
  roles: RoleEntry[];
  /** How many permissions exist. */
  permissions: number;
}

export default function Roles({ roles, permissions }: RolesProps) {
  const { attempt, dialog } = useIdentityCheck();
  const [deleting, setDeleting] = useState<RoleEntry | null>(null);

  return (
    <SettingsLayout
      help={t('core.roles.description')}
      action={
        <Link href={`${PATH}/new`} className={LINK}>
          {t('core.roles.create')}
        </Link>
      }
    >
      {dialog}
      {deleting && <DeleteRole role={deleting} attempt={attempt} onClose={() => setDeleting(null)} />}
      <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
        {roles.map((role) => (
          <li key={role.id} className="flex min-h-16 items-center gap-2 py-2 ps-5 pe-3">
            <Link
              href={`${PATH}/${role.id}`}
              className="min-w-0 flex-1 rounded-md py-1 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <bdi className="block text-sm font-medium break-words">{role.name}</bdi>
              <span className={`block text-xs tabular-nums ${MUTED}`}>
                {t('core.roles.members', { count: role.members })}
                {' · '}
                {role.owner
                  ? t('core.roles.allows_all')
                  : t('core.roles.allows', { count: role.allows, total: permissions })}
              </span>
            </Link>
            {role.editable && (
              <>
                <IconButton
                  label={t('core.roles.edit_named', { name: role.name })}
                  onClick={() => router.visit(`${PATH}/${role.id}`)}
                >
                  <IconPencil />
                </IconButton>
                <IconButton label={t('core.roles.delete_named', { name: role.name })} onClick={() => setDeleting(role)}>
                  <IconTrash />
                </IconButton>
              </>
            )}
          </li>
        ))}
      </ul>
    </SettingsLayout>
  );
}
