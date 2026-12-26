import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, CheckboxField, TextField, t } from '../../../web/ui-kit';
import { DataScopeField, type DataScope } from '../components/DataScopeField';
import { useIdentityCheck } from '../components/IdentityCheck';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { DeleteRole, type RoleEntry } from '../settings/DeleteRole';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

const PATH = '/app/roles';

interface Permission {
  key: string;
  label: string;
  /** What it is about. */
  group: string;
  dangerous: boolean;
  held: boolean;
}

interface RoleProps {
  /** Null while creating one. */
  role: (RoleEntry & { dataScope: DataScope; permissions: string[] }) | null;
  permissions: Permission[];
  dataScopes: DataScope[];
  maxNameLength: number;
}

export default function Role({ role, permissions, dataScopes, maxNameLength }: RoleProps) {
  const { errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { value, dirty, set, reset } = useDraft({
    name: role?.name ?? '',
    dataScope: role?.dataScope ?? ('assigned_accounts' as DataScope),
    // Also those that the screen does not show. In one order, to know whether something changed.
    permissions: (role?.permissions ?? []).toSorted(),
  });
  const { attempt, dialog } = useIdentityCheck();
  const [deleting, setDeleting] = useState(false);
  const [busy, setBusy] = useState(false);
  const locked = role !== null && !role.editable;
  const groups = [...new Set(permissions.map((permission) => permission.group))];

  const allow = (keys: string[], allowed: boolean) => {
    const others = value.permissions.filter((key) => !keys.includes(key));
    set({ permissions: (allowed ? [...others, ...keys] : others).toSorted() });
  };
  const save = () =>
    attempt((onError) => {
      const options = { onError, onStart: () => setBusy(true), onFinish: () => setBusy(false) };
      if (role) router.put(`${PATH}/${role.id}`, value, options);
      else router.post(PATH, value, options);
    });

  return (
    <SettingsLayout title={role?.name ?? t('core.roles.create')}>
      {dialog}
      {deleting && role && <DeleteRole role={role} attempt={attempt} onClose={() => setDeleting(false)} />}
      <Link href={PATH} className={`inline-block text-sm underline underline-offset-4 ${MUTED}`}>
        {t('core.roles.back')}
      </Link>
      {locked && (
        <p className={`max-w-[65ch] text-sm ${MUTED}`}>
          {role.owner ? t('core.roles.owner_fixed') : t('core.roles.read_only')}
        </p>
      )}
      <Rows>
        <Row title={t('core.invitations.role')} about={role && t('core.roles.members', { count: role.members })}>
          <TextField
            label={t('core.roles.name')}
            autoComplete="off"
            autoFocus={!role}
            maxLength={maxNameLength}
            disabled={locked}
            value={value.name}
            onChange={(event) => set({ name: event.target.value })}
            error={errors.name}
          />
          <DataScopeField
            label={t('core.roles.default_scope')}
            hint={role && !locked ? t('core.roles.default_scope_help') : undefined}
            options={dataScopes}
            disabled={locked}
            value={value.dataScope}
            onChange={(dataScope) => set({ dataScope })}
            error={errors.dataScope}
          />
        </Row>
        {groups.map((group) => {
          const inside = permissions.filter((permission) => permission.group === group);
          const mine = inside.filter((permission) => permission.held).map((permission) => permission.key);
          const chosen = mine.filter((key) => value.permissions.includes(key)).length;

          return (
            <Row
              key={group}
              title={group}
              about={
                !locked &&
                mine.length > 1 && (
                  <label className="inline-flex min-h-8 cursor-pointer items-center gap-2">
                    <input
                      type="checkbox"
                      aria-label={t('core.roles.everything_in', { group })}
                      className="size-4 accent-[var(--accent-solid)]"
                      checked={chosen === mine.length}
                      ref={(input) => {
                        if (input) input.indeterminate = chosen > 0 && chosen < mine.length;
                      }}
                      onChange={() => allow(mine, chosen < mine.length)}
                    />
                    {t('core.roles.everything')}
                  </label>
                )
              }
            >
              {inside.map(({ key, label, dangerous, held }) => (
                <CheckboxField
                  key={key}
                  label={label}
                  hint={locked || held ? (dangerous ? t('core.roles.dangerous') : undefined) : t('core.roles.not_held')}
                  disabled={locked || !held}
                  checked={value.permissions.includes(key)}
                  onChange={(event) => allow([key], event.target.checked)}
                />
              ))}
            </Row>
          );
        })}
      </Rows>
      {role?.editable && (
        <Button variant="ghost" onClick={() => setDeleting(true)}>
          {t('core.roles.delete')}
        </Button>
      )}
      {!locked && <SaveBar dirty={dirty} ready={!!value.name.trim()} busy={busy} onSave={save} onCancel={reset} />}
    </SettingsLayout>
  );
}
