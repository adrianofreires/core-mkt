import { Link, usePage } from '@inertiajs/react';
import { Notice, t } from '../../../web/ui-kit';
import type { DataScope } from '../components/DataScopeField';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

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
}

export default function Team({ members }: { members: Member[] }) {
  const { status } = usePage<SharedProps>().props;

  return (
    <AgencyLayout
      title={t('core.nav.team')}
      subtitle={t('core.team.description')}
      actions={
        <Link
          href="/app/invitations"
          className="rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]"
        >
          {t('core.team.invite')}
        </Link>
      }
    >
      <div className="max-w-3xl space-y-6">
        {status && <Notice tone="positive">{status}</Notice>}
        <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
          {members.map((member) => (
            <li key={member.id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
              <div className="min-w-0 space-y-1 text-start">
                <p className="text-sm font-medium break-words">
                  <bdi>{member.name}</bdi>
                  {member.self && <span className="text-[var(--text-secondary)]">{` (${t('core.team.you')})`}</span>}
                </p>
                <p className="text-xs break-words text-[var(--text-secondary)]">
                  <bdi>{member.email}</bdi>
                </p>
                <p className="text-xs text-[var(--text-secondary)]">
                  <bdi>{member.role}</bdi>
                  {' · '}
                  {t(`core.data_scope.${member.dataScope}`)}
                  {!member.hasSecondFactor && ` · ${t('core.team.no_second_factor')}`}
                </p>
                {member.suspended && (
                  <p className="text-xs font-medium text-[var(--status-warning)]">{t('core.team.suspended')}</p>
                )}
              </div>
              {member.manageable && (
                <Link
                  href={`/app/team/${member.id}`}
                  aria-label={t('core.team.change_named', { name: member.name })}
                  className="rounded-md px-3 py-2 text-sm font-medium text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]"
                >
                  {t('core.team.change')}
                </Link>
              )}
            </li>
          ))}
        </ul>
      </div>
    </AgencyLayout>
  );
}
