import { useState, type FormEvent } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Notice, TextField, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { DataScopeField, type DataScope } from '../components/DataScopeField';
import { useIdentityCheck } from '../components/IdentityCheck';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

const PATH = '/app/roles';

interface RoleProps {
  /** Null while creating one. */
  role: { id: string; name: string; editable: boolean; dataScope: DataScope; permissions: string[] } | null;
  permissions: { key: string; label: string; dangerous: boolean; held: boolean }[];
  dataScopes: DataScope[];
  maxNameLength: number;
}

export default function Role({ role, permissions, dataScopes, maxNameLength }: RoleProps) {
  const { errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const form = useForm<{ name: string; dataScope: DataScope; permissions: string[] }>({
    name: role?.name ?? '',
    dataScope: role?.dataScope ?? 'assigned_accounts',
    permissions: role?.permissions ?? [],
  });
  const { attempt, dialog } = useIdentityCheck();
  const [deleting, setDeleting] = useState(false);
  const locked = role !== null && !role.editable;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    attempt((onError) => (role ? form.put(`${PATH}/${role.id}`, { onError }) : form.post(PATH, { onError })));
  };

  const toggle = (key: string, allowed: boolean) =>
    form.setData(
      'permissions',
      allowed ? [...form.data.permissions, key] : form.data.permissions.filter((other) => other !== key),
    );

  return (
    <AgencyLayout title={role?.name ?? t('core.roles.create')} subtitle={t('core.roles.description')}>
      <div className="max-w-3xl space-y-6">
        {dialog}
        {deleting && role && (
          <ConfirmDialog
            title={t('core.roles.delete_question', { name: role.name })}
            confirmLabel={t('core.roles.delete')}
            onConfirm={() => attempt((onError) => router.delete(`${PATH}/${role.id}`, { onError }))}
            onClose={() => setDeleting(false)}
          />
        )}
        <Link href={PATH} className="block text-start text-sm text-[var(--text-secondary)] underline">
          {t('core.roles.back')}
        </Link>
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {locked && <p className="text-start text-sm text-[var(--text-secondary)]">{t('core.roles.read_only')}</p>}

        <form
          onSubmit={submit}
          className="space-y-5 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5"
        >
          <TextField
            label={t('core.roles.name')}
            name="name"
            autoComplete="off"
            required
            maxLength={maxNameLength}
            disabled={locked}
            value={form.data.name}
            onChange={(event) => form.setData('name', event.target.value)}
            error={form.errors.name}
          />
          <div className="space-y-1.5">
            <DataScopeField
              label={t('core.roles.default_scope')}
              options={dataScopes}
              disabled={locked}
              value={form.data.dataScope}
              onChange={(scope) => form.setData('dataScope', scope)}
              error={form.errors.dataScope}
            />
            {role && !locked && (
              <p className="text-start text-xs text-[var(--text-secondary)]">{t('core.roles.default_scope_help')}</p>
            )}
          </div>
          <fieldset disabled={locked} className="space-y-3">
            <legend className="mb-3 text-start text-sm font-medium">{t('core.roles.permissions')}</legend>
            {permissions.map(({ key, label, dangerous, held }) => (
              <CheckboxField
                key={key}
                label={label}
                hint={held ? (dangerous ? t('core.roles.dangerous') : undefined) : t('core.roles.not_held')}
                disabled={!held}
                checked={form.data.permissions.includes(key)}
                onChange={(event) => toggle(key, event.target.checked)}
              />
            ))}
          </fieldset>
          {!locked && (
            <div className="flex flex-wrap gap-2">
              <Button type="submit" variant="primary" disabled={form.processing}>
                {t('core.roles.save')}
              </Button>
              {role && (
                <Button variant="ghost" onClick={() => setDeleting(true)}>
                  {t('core.roles.delete')}
                </Button>
              )}
            </div>
          )}
        </form>
      </div>
    </AgencyLayout>
  );
}
