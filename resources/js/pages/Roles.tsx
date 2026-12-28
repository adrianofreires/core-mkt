import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { IconCopy, IconEye, IconMore, IconPencil, IconTrash, Menu, t } from '../../../web/ui-kit';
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
            <Menu
              label={t('core.roles.options_of', { name: role.name })}
              icon={<IconMore />}
              choices={[
                {
                  id: 'open',
                  label: role.editable ? t('core.roles.edit') : t('core.roles.see'),
                  icon: role.editable ? <IconPencil /> : <IconEye />,
                  onSelect: () => router.visit(`${PATH}/${role.id}`),
                },
                {
                  id: 'duplicate',
                  label: t('core.roles.duplicate'),
                  icon: <IconCopy />,
                  onSelect: () => router.visit(`${PATH}/new?from=${role.id}`),
                },
                ...(role.editable
                  ? [
                      {
                        id: 'delete',
                        label: t('core.roles.delete'),
                        icon: <IconTrash />,
                        onSelect: () => setDeleting(role),
                      },
                    ]
                  : []),
              ]}
            />
          </li>
        ))}
      </ul>
      <p className={`max-w-[65ch] text-xs ${MUTED}`}>{t('core.roles.no_exceptions')}</p>
    </SettingsLayout>
  );
}
