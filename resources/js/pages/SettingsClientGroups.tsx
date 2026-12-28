import { useState, type FormEvent } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, Dialog, IconMore, Menu, TextField, t } from '../../../web/ui-kit';
import { ANCHOR } from '../clients/parts';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { CARD, INPUT, MUTED } from '../records/look';
import { plain } from '../records/filters';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/client-groups';

interface Group {
  id: string;
  name: string;
  /** How many active clients are in it. */
  clients: number;
}

interface SettingsClientGroupsProps {
  groups: Group[];
  maxNameLength: number;
}

/** The groups of clients: a short list that only who runs the agency changes. */
export default function SettingsClientGroups({ groups, maxNameLength }: SettingsClientGroupsProps) {
  const [name, setName] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [renaming, setRenaming] = useState<Group>();
  const [removing, setRemoving] = useState<Group>();
  const taken = (text: string, but?: string) =>
    groups.some((group) => group.id !== but && plain(group.name.trim()) === plain(text.trim()))
      ? t('core.groups.name_taken')
      : undefined;
  const wrong = taken(name) ?? errors.name;

  const add = (event: FormEvent) => {
    event.preventDefault();
    if (!name.trim() || taken(name)) return;
    router.post(PATH, { name }, { preserveScroll: true, onSuccess: () => setName(''), onError: setErrors });
  };

  return (
    <SettingsLayout help={t('core.groups.help')}>
      {groups.length > 0 ? (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {groups.map((group) => (
            <li key={group.id} className="flex min-h-14 items-center gap-3 py-1.5 ps-4 pe-2 text-sm">
              <bdi className="min-w-0 flex-1 font-medium break-words">{group.name}</bdi>
              {group.clients > 0 ? (
                <Link href={`/app/clients?group=${group.id}`} className={`${ANCHOR} text-[13px] tabular-nums`}>
                  {t('core.client.count', { count: group.clients })}
                </Link>
              ) : (
                <span className={`text-[13px] ${MUTED}`}>{t('core.groups.empty')}</span>
              )}
              <Menu
                label={t('core.groups.options', { name: group.name })}
                icon={<IconMore />}
                choices={[
                  {
                    id: 'rename',
                    label: t('core.records.rename'),
                    onSelect: () => setRenaming(group),
                  },
                  {
                    id: 'delete',
                    label: t('core.groups.delete'),
                    onSelect: () => setRemoving(group),
                  },
                ]}
              />
            </li>
          ))}
        </ul>
      ) : (
        <div className={`${CARD} px-5 py-8 text-center`}>
          <p className="text-sm font-medium">{t('core.groups.none')}</p>
          <p className={`mx-auto mt-1 max-w-[45ch] text-sm ${MUTED}`}>{t('core.groups.none_help')}</p>
        </div>
      )}
      <form onSubmit={add} className="space-y-1.5">
        <div className="flex max-w-md gap-2">
          <input
            aria-label={t('core.groups.new')}
            placeholder={t('core.groups.new')}
            aria-invalid={!!wrong}
            aria-describedby={wrong ? 'group-error' : undefined}
            autoComplete="off"
            maxLength={maxNameLength}
            value={name}
            onChange={(event) => {
              setErrors({});
              setName(event.target.value);
            }}
            className={`flex-1 placeholder:text-[var(--text-secondary)] ${INPUT}`}
          />
          <Button type="submit" disabled={!name.trim() || !!taken(name)}>
            {t('core.form.add_tag')}
          </Button>
        </div>
        {wrong && (
          <p id="group-error" role="alert" className="text-xs text-[var(--status-danger)]">
            {wrong}
          </p>
        )}
      </form>
      <p className={`max-w-[65ch] text-xs ${MUTED}`}>{t('core.groups.or_tag')}</p>
      {renaming && (
        <RenameGroup
          group={renaming}
          maxNameLength={maxNameLength}
          taken={(text) => taken(text, renaming.id)}
          onClose={() => setRenaming(undefined)}
        />
      )}
      {removing && (
        <ConfirmDialog
          title={t('core.groups.delete_question', { name: removing.name })}
          confirmLabel={t('core.groups.delete')}
          onConfirm={() => router.delete(`${PATH}/${removing.id}`, { preserveScroll: true })}
          onClose={() => setRemoving(undefined)}
        >
          <p className="text-sm">{t('core.groups.delete_help', { count: removing.clients })}</p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
  );
}

interface RenameGroupProps {
  group: Group;
  maxNameLength: number;
  taken: (name: string) => string | undefined;
  onClose: () => void;
}

function RenameGroup({ group, maxNameLength, taken, onClose }: RenameGroupProps) {
  const [name, setName] = useState(group.name);
  const [error, setError] = useState<string>();
  const wrong = taken(name) ?? error;

  return (
    <Dialog title={t('core.groups.rename')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (!name.trim() || taken(name)) return;
          router.put(
            `${PATH}/${group.id}`,
            { name },
            { preserveScroll: true, onSuccess: onClose, onError: (errors) => setError(errors.name) },
          );
        }}
        className="space-y-4"
      >
        <TextField
          label={t('core.clients.name')}
          autoFocus
          autoComplete="off"
          maxLength={maxNameLength}
          value={name}
          error={wrong}
          onChange={(event) => {
            setError(undefined);
            setName(event.target.value);
          }}
        />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!name.trim() || !!taken(name)}>
            {t('core.records.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
