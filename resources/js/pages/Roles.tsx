import { Link, usePage } from '@inertiajs/react';
import { Notice, t } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

interface RolesProps {
  roles: { id: string; name: string; members: number; editable: boolean }[];
}

export default function Roles({ roles }: RolesProps) {
  const { status } = usePage<SharedProps>().props;

  return (
    <AgencyLayout
      title={t('core.nav.roles')}
      subtitle={t('core.roles.description')}
      actions={
        <Link
          href="/app/roles/new"
          className="rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]"
        >
          {t('core.roles.create')}
        </Link>
      }
    >
      <div className="max-w-3xl space-y-6">
        {status && <Notice tone="positive">{status}</Notice>}
        <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
          {roles.map(({ id, name, members }) => (
            <li key={id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
              <div className="min-w-0 space-y-1 text-start">
                <p className="text-sm font-medium break-words">
                  <bdi>{name}</bdi>
                </p>
                <p className="text-xs tabular-nums text-[var(--text-secondary)]">
                  {t('core.roles.members', { count: members })}
                </p>
              </div>
              <Link
                href={`/app/roles/${id}`}
                aria-label={t('core.roles.open_named', { name })}
                className="rounded-md px-3 py-2 text-sm font-medium text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]"
              >
                {t('core.roles.open')}
              </Link>
            </li>
          ))}
        </ul>
      </div>
    </AgencyLayout>
  );
}
