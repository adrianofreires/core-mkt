import { useState, type FormEvent } from 'react';
import { Link, router, useForm } from '@inertiajs/react';
import { Button, Notice, SelectField, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { DataScopeField, type DataScope } from '../components/DataScopeField';
import { useIdentityCheck } from '../components/IdentityCheck';
import { SettingsLayout } from '../settings/SectionLayout';
import type { Member } from './Team';

interface TeamMemberProps {
  member: Member;
  roles: { id: string; name: string; dataScope: DataScope; owner: boolean }[];
  dataScopes: DataScope[];
}

const SECTION = 'space-y-4 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5 text-start';

export default function TeamMember({ member, roles, dataScopes }: TeamMemberProps) {
  const path = `/app/team/${member.id}`;
  const form = useForm({ role: member.roleId, dataScope: member.dataScope });
  const { attempt, dialog } = useIdentityCheck();
  const [removing, setRemoving] = useState(false);
  const isOwner = roles.some((role) => role.id === form.data.role && role.owner);

  const chooseRole = (id: string) => {
    const role = roles.find((candidate) => candidate.id === id);
    form.setData({ role: id, dataScope: role?.dataScope ?? form.data.dataScope });
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    attempt((onError) => form.put(path, { onError }));
  };

  return (
    <SettingsLayout title={member.name} help={member.email}>
      {dialog}
      {removing && (
        <ConfirmDialog
          title={t('core.team.remove_question', { name: member.name })}
          confirmLabel={t('core.team.remove')}
          onConfirm={() => attempt((onError) => router.delete(path, { onError }))}
          onClose={() => setRemoving(false)}
        />
      )}
      <Link href={path} className="block text-start text-sm text-[var(--text-secondary)] underline">
        {t('core.team.back_profile')}
      </Link>
      {member.suspended && <Notice tone="warning">{t('core.team.suspended')}</Notice>}

      {!member.manageable ? (
        <p className="text-start text-sm text-[var(--text-secondary)]">
          {member.self ? t('core.team.yourself') : t('core.team.out_of_reach')}
        </p>
      ) : (
        <>
          <form onSubmit={submit} className={SECTION}>
            <SelectField
              label={t('core.invitations.role')}
              name="role"
              required
              value={form.data.role}
              onChange={(event) => chooseRole(event.target.value)}
              error={form.errors.role}
            >
              {roles.map((role) => (
                <option key={role.id} value={role.id}>
                  {role.name}
                </option>
              ))}
            </SelectField>
            {isOwner ? (
              <p className="text-sm text-[var(--text-secondary)]">{t('core.team.owner_scope')}</p>
            ) : (
              <>
                <DataScopeField
                  label={t('core.team.data_scope')}
                  options={dataScopes}
                  value={form.data.dataScope}
                  onChange={(scope) => form.setData('dataScope', scope)}
                  error={form.errors.dataScope}
                />
                {form.data.dataScope !== 'all' && (
                  <p className="text-xs text-[var(--text-secondary)]">{t('core.team.limited_scope')}</p>
                )}
              </>
            )}
            <Button type="submit" variant="primary" disabled={form.processing || !form.isDirty}>
              {t('core.team.save')}
            </Button>
          </form>

          <section className={SECTION}>
            <h3 className="text-sm font-semibold">{t('core.team.two_factor')}</h3>
            {member.hasSecondFactor ? (
              <>
                <p className="text-sm text-[var(--text-secondary)]">{t('core.team.two_factor_help')}</p>
                <Button onClick={() => attempt((onError) => router.delete(`${path}/two-factor`, { onError }))}>
                  {t('core.team.reset_second_factor')}
                </Button>
              </>
            ) : (
              <p className="text-sm text-[var(--text-secondary)]">{t('core.team.two_factor_off')}</p>
            )}
          </section>

          <section className={SECTION}>
            <h3 className="text-sm font-semibold">{t('core.team.leave')}</h3>
            <p className="text-sm text-[var(--text-secondary)]">{t('core.team.leave_help')}</p>
            <div className="flex flex-wrap gap-2">
              {member.suspended ? (
                <Button onClick={() => attempt((onError) => router.delete(`${path}/suspension`, { onError }))}>
                  {t('core.team.reactivate')}
                </Button>
              ) : (
                <Button onClick={() => attempt((onError) => router.post(`${path}/suspension`, {}, { onError }))}>
                  {t('core.team.suspend')}
                </Button>
              )}
              <Button variant="ghost" onClick={() => setRemoving(true)}>
                {t('core.team.remove')}
              </Button>
            </div>
          </section>
        </>
      )}
    </SettingsLayout>
  );
}
