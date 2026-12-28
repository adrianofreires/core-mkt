import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, SelectField, t } from '../../../web/ui-kit';
import { ANCHOR } from '../clients/parts';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { DataScopeField, type DataScope } from '../components/DataScopeField';
import type { useIdentityCheck } from '../components/IdentityCheck';
import { CARD, H2, MUTED } from '../records/look';
import { useDraft } from '../settings/SectionLayout';
import { Turn } from './Turn';
import type { Allowed, Choice, Member } from './types';

export interface AccessProps {
  member: Member;
  /** Those that whoever looks may give. */
  roles: Choice[];
  dataScopes: DataScope[];
  /** What each role allows, by its ID. */
  allows: Record<string, Allowed[]>;
  canDuplicate: boolean;
  /** Of the page, which shows its dialog. */
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
}

const PANEL = `${CARD} flex flex-wrap items-center gap-x-6 gap-y-3 p-5`;

/** What the person may do, and whether they may sign in. */
export function Access({ member, roles, dataScopes, allows, canDuplicate, attempt }: AccessProps) {
  const path = `/app/team/${member.id}`;
  const { errors } = usePage<{ errors: Record<string, string> }>().props;
  const { value, dirty, set, reset } = useDraft({ role: member.roleId, dataScope: member.dataScope });
  const [asking, setAsking] = useState<'turn' | 'remove' | 'second_factor'>();
  const [busy, setBusy] = useState(false);
  const free = member.manageable;
  const current = { id: member.roleId, name: member.role, dataScope: member.dataScope, owner: false };
  // The role of someone out of reach is not among those that one may give.
  const options = roles.some((role) => role.id === member.roleId) ? roles : [current, ...roles];
  const chosen = options.find((role) => role.id === value.role) ?? current;
  const groups = allows[chosen.id] ?? [];

  const save = () =>
    attempt((onError) =>
      router.put(`${path}/access`, value, {
        preserveScroll: true,
        onError,
        onStart: () => setBusy(true),
        onFinish: () => setBusy(false),
      }),
    );

  return (
    <>
      {!free && (
        <p className="rounded-md bg-[var(--surface-subtle)] px-4 py-3 text-start text-sm">
          {member.self ? t('core.team.yourself') : t('core.team.out_of_reach')}
        </p>
      )}
      <section className={`${CARD} space-y-5 p-5`}>
        <h2 className={H2}>{t('core.member.role_and_clients')}</h2>
        <div className="grid items-start gap-5 sm:grid-cols-2">
          <SelectField
            label={t('core.invitations.role')}
            name="role"
            disabled={!free}
            value={value.role}
            error={errors.role}
            onChange={(event) => {
              const role = options.find(({ id }) => id === event.target.value);
              set({ role: event.target.value, dataScope: role?.dataScope ?? value.dataScope });
            }}
          >
            {(free ? options : [current]).map((role) => (
              <option key={role.id} value={role.id}>
                {role.name}
              </option>
            ))}
          </SelectField>
          {chosen.owner ? (
            <p className={`self-center text-sm ${MUTED}`}>{t('core.team.owner_scope')}</p>
          ) : (
            <DataScopeField
              label={t('core.team.data_scope')}
              options={dataScopes}
              disabled={!free}
              value={value.dataScope}
              hint={free && value.dataScope !== 'all' ? t('core.team.limited_scope') : undefined}
              error={errors.dataScope}
              onChange={(dataScope) => set({ dataScope })}
            />
          )}
        </div>
        <details key={chosen.id} open className="rounded-md border border-[var(--border-subtle)]">
          <summary className="cursor-pointer rounded-md px-4 py-2.5 text-sm font-medium break-words focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
            {t('core.member.role_allows', { role: chosen.name })}
          </summary>
          {groups.length > 0 ? (
            <div className="grid gap-x-8 gap-y-4 px-4 pt-1 pb-4 sm:grid-cols-2">
              {groups.map((group) => (
                <div key={group.name}>
                  <h3 className={`text-xs font-medium ${MUTED}`}>{group.name}</h3>
                  <ul className="mt-1 list-disc space-y-0.5 ps-4 text-[13px]">
                    {group.allows.map((one) => (
                      <li key={one}>{one}</li>
                    ))}
                  </ul>
                </div>
              ))}
            </div>
          ) : (
            <p className={`px-4 pt-1 pb-4 text-[13px] ${MUTED}`}>{t('core.member.role_allows_nothing')}</p>
          )}
        </details>
        {free && canDuplicate && (
          <p className="text-[13px]">
            {t('core.member.exception')}{' '}
            <Link href={`/app/roles/new?from=${chosen.id}&member=${member.id}`} className={ANCHOR}>
              {t('core.roles.duplicate_named', { name: chosen.name })}
            </Link>
          </p>
        )}
        {dirty && (
          <div className="flex flex-wrap justify-end gap-2 border-t border-[var(--border-subtle)] pt-4">
            <Button variant="ghost" disabled={busy} onClick={reset}>
              {t('core.form.cancel')}
            </Button>
            <Button variant="primary" disabled={busy} onClick={save}>
              {t('core.team.save')}
            </Button>
          </div>
        )}
      </section>
      <section className={PANEL}>
        <div className="min-w-0 flex-1 basis-64">
          <h2 className={H2}>{t('core.team.two_factor')}</h2>
          <p className={`text-[13px] ${MUTED}`}>
            {member.hasSecondFactor ? t('core.member.two_factor_on') : t('core.team.two_factor_off')}
          </p>
        </div>
        {free && member.hasSecondFactor && (
          <Button onClick={() => setAsking('second_factor')}>{t('core.team.reset_second_factor')}</Button>
        )}
      </section>
      {free && (
        <section className={PANEL}>
          <div className="min-w-0 flex-1 basis-64">
            <h2 className={H2}>{member.suspended ? t('core.team.suspended') : t('core.team.leave')}</h2>
            <p className={`text-[13px] ${MUTED}`}>
              {member.suspended ? t('core.member.inactive_help') : t('core.team.leave_help')}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setAsking('turn')}>
              {member.suspended ? t('core.team.reactivate') : t('core.team.suspend')}
            </Button>
            <Button variant="ghost" onClick={() => setAsking('remove')}>
              {t('core.team.remove')}
            </Button>
          </div>
        </section>
      )}
      {asking === 'turn' && (
        <Turn
          id={member.id}
          name={member.name}
          suspended={member.suspended}
          attempt={attempt}
          onClose={() => setAsking(undefined)}
        />
      )}
      {asking === 'remove' && (
        <ConfirmDialog
          title={t('core.team.remove_question', { name: member.name })}
          confirmLabel={t('core.team.remove')}
          onConfirm={() => attempt((onError) => router.delete(path, { onError }))}
          onClose={() => setAsking(undefined)}
        >
          <p className="text-sm">{t('core.member.remove_help')}</p>
        </ConfirmDialog>
      )}
      {asking === 'second_factor' && (
        <ConfirmDialog
          title={t('core.member.second_factor_question', { name: member.name })}
          confirmLabel={t('core.team.reset_second_factor')}
          onConfirm={() => attempt((onError) => router.delete(`${path}/two-factor`, { preserveScroll: true, onError }))}
          onClose={() => setAsking(undefined)}
        >
          <p className="text-sm">{t('core.team.two_factor_help')}</p>
        </ConfirmDialog>
      )}
    </>
  );
}
