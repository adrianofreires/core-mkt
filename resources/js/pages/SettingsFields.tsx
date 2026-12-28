import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, IconMore, Menu, TabLinks, moduleText, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useIdentityCheck } from '../components/IdentityCheck';
import { fieldsOf } from '../records/CustomInputs';
import { CARD, MUTED } from '../records/look';
import { FieldDrawer } from '../settings/FieldDrawer';
import {
  FIELDS,
  kindName,
  type CustomField,
  type Limits,
  type LocalKind,
  type Register,
  type Samples,
} from '../settings/custom';
import { SettingsLayout } from '../settings/SectionLayout';

interface SettingsFieldsProps {
  /** The kind of record whose fields are here. */
  of: string;
  registers: Register[];
  fields: CustomField[];
  samples: Samples;
  /** The kinds of the Country Packs that the agency uses. */
  locals: LocalKind[];
  limits: Limits;
}

export default function SettingsFields({ of, registers, fields, samples, locals, limits }: SettingsFieldsProps) {
  const [editing, setEditing] = useState<CustomField | 'new' | null>(null);
  const [stopping, setStopping] = useState<CustomField | null>(null);
  const [removing, setRemoving] = useState<CustomField | null>(null);
  const { attempt, dialog } = useIdentityCheck();
  const register = registers.find((one) => one.key === of);
  const live = fields.filter((one) => !one.off);
  const off = fields.filter((one) => one.off);
  const place = (field: CustomField, after: string) =>
    router.put(`${FIELDS}/${field.id}/place`, { after }, { preserveScroll: true });
  const turn = (field: CustomField, enabled: boolean) =>
    router.put(`${FIELDS}/${field.id}/enabled`, { enabled }, { preserveScroll: true });
  const remove = (field: CustomField) =>
    attempt((onError) => router.delete(`${FIELDS}/${field.id}`, { preserveScroll: true, onError }));
  const about = (field: CustomField) =>
    [
      kindName(field.kind),
      field.secret && t('core.fields.secret_short'),
      field.required && t('core.fields.required'),
      field.restricted && t('core.fields.restricted_short'),
      field.inList && t('core.fields.in_list_short'),
      field.used ? t('core.fields.used', { count: field.used }) : t('core.fields.used_none'),
    ]
      .filter(Boolean)
      .join(' · ');

  return (
    <SettingsLayout
      help={t('core.fields.settings_help')}
      action={live.length > 0 && <Button onClick={() => setEditing('new')}>{t('core.fields.new')}</Button>}
    >
      <TabLinks
        label={t('core.fields.registers')}
        current={of}
        linkComponent={Link}
        tabs={registers.map((one) => ({
          id: one.key,
          label: moduleText(one.label),
          href: fieldsOf(one.key),
          count: one.count || undefined,
        }))}
      />
      {live.length > 0 ? (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {live.map((field, i) => (
            <li key={field.id} className="flex items-center gap-2 py-2.5 ps-4 pe-2">
              <div className="min-w-0 flex-1 text-sm">
                <button
                  type="button"
                  onClick={() => setEditing(field)}
                  className="rounded text-start font-medium break-words hover:underline"
                >
                  <bdi>{field.name}</bdi>
                </button>
                <p className={`text-xs ${MUTED}`}>{about(field)}</p>
              </div>
              <Menu
                label={t('core.fields.menu', { field: field.name })}
                icon={<IconMore />}
                choices={[
                  { id: 'edit', label: t('core.fields.edit'), onSelect: () => setEditing(field) },
                  ...(i > 0
                    ? [
                        {
                          id: 'up',
                          label: t('core.fields.up'),
                          onSelect: () => place(field, live[i - 2]?.id ?? ''),
                        },
                      ]
                    : []),
                  ...(i < live.length - 1
                    ? [{ id: 'down', label: t('core.fields.down'), onSelect: () => place(field, live[i + 1]!.id) }]
                    : []),
                  field.used
                    ? { id: 'stop', label: t('core.fields.stop'), onSelect: () => setStopping(field) }
                    : { id: 'delete', label: t('core.fields.delete'), onSelect: () => setRemoving(field) },
                ]}
              />
            </li>
          ))}
        </ul>
      ) : (
        <div className="space-y-3 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] px-5 py-10 text-center">
          <p className="text-sm font-medium">
            {t('core.fields.none', { records: register ? moduleText(register.label) : '' })}
          </p>
          <p className={`mx-auto max-w-[45ch] text-sm ${MUTED}`}>
            {register?.example ? moduleText(register.example) : t('core.fields.none_help')}
          </p>
          <Button variant="primary" onClick={() => setEditing('new')}>
            {t('core.fields.new')}
          </Button>
        </div>
      )}
      {off.length > 0 && (
        <section className="space-y-2 text-start">
          <h3 className={`text-xs font-medium ${MUTED}`}>{t('core.fields.stopped')}</h3>
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {off.map((field) => (
              <li key={field.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 ps-4 pe-2 text-sm">
                <div className="min-w-0 flex-1">
                  <bdi className={`block break-words ${MUTED}`}>{field.name}</bdi>
                  <p className={`text-xs ${MUTED}`}>
                    {[kindName(field.kind), t('core.fields.stopped_values', { count: field.used })].join(' · ')}
                  </p>
                </div>
                <Button variant="ghost" onClick={() => turn(field, true)}>
                  {t('core.fields.use_again')}
                </Button>
                <Button variant="ghost" onClick={() => setRemoving(field)}>
                  {t('core.fields.delete')}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {dialog}
      {editing && (
        <FieldDrawer
          field={editing === 'new' ? undefined : editing}
          of={of}
          registers={registers}
          live={live}
          samples={samples}
          locals={locals}
          limits={limits}
          onClose={() => setEditing(null)}
        />
      )}
      {stopping && (
        <ConfirmDialog
          title={t('core.fields.stop_question', { field: stopping.name })}
          confirmLabel={t('core.fields.stop')}
          onConfirm={() => turn(stopping, false)}
          onClose={() => setStopping(null)}
        >
          <p className="text-sm">{t('core.fields.stop_help', { count: stopping.used })}</p>
        </ConfirmDialog>
      )}
      {removing && (
        <ConfirmDialog
          title={t('core.fields.delete_question', { field: removing.name })}
          confirmLabel={t('core.fields.delete_confirm')}
          onConfirm={() => remove(removing)}
          onClose={() => setRemoving(null)}
        >
          <p className="text-sm">{t('core.fields.delete_help', { count: removing.used })}</p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
  );
}
