import { useState, type FormEvent } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, IconButton, IconPencil, IconTrash, Tag, TextField, isColor, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useIdentityCheck } from '../components/IdentityCheck';
import { CARD, INPUT, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { ColorField } from '../settings/fields';

const PATH = '/app/settings/tags';

interface UsedTag {
  id: string;
  name: string;
  color: string;
  /** How many records have it. */
  records: number;
}

interface SettingsTagsProps {
  tags: UsedTag[];
  suggested: string[];
  maxNameLength: number;
}

const plain = (text: string) => text.trim().replace(/\s+/g, ' ').toLocaleLowerCase();

export default function SettingsTags({ tags, suggested, maxNameLength }: SettingsTagsProps) {
  const { attempt, dialog } = useIdentityCheck();
  const [search, setSearch] = useState('');
  // Null while there is nothing to edit, and without an ID for a new one.
  const [editing, setEditing] = useState<Partial<UsedTag> | null>(null);
  const [removing, setRemoving] = useState<UsedTag | null>(null);
  const found = tags.filter((tag) => plain(tag.name).includes(plain(search)));

  return (
    <SettingsLayout
      help={t('core.tags.help')}
      action={<Button onClick={() => setEditing({})}>{t('core.tags.new')}</Button>}
    >
      {tags.length > 0 && (
        <input
          type="search"
          aria-label={t('core.tags.search')}
          placeholder={t('core.tags.search')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          className={`h-10 w-full max-md:h-11 sm:max-w-xs ${INPUT}`}
        />
      )}
      {found.length > 0 ? (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {found.map((tag) => (
            <li key={tag.id} className="flex min-h-12 items-center gap-3 py-1.5 ps-4 pe-2">
              <span className="flex min-w-0 flex-1 sm:flex-none sm:basis-60">
                <Tag name={tag.name} color={tag.color} />
              </span>
              <span className={`text-xs tabular-nums sm:flex-1 ${MUTED}`}>
                {t('core.tags.used', { count: tag.records })}
              </span>
              <span className="flex">
                <IconButton label={t('core.tags.change_named', { name: tag.name })} onClick={() => setEditing(tag)}>
                  <IconPencil />
                </IconButton>
                <IconButton label={t('core.tags.delete_named', { name: tag.name })} onClick={() => setRemoving(tag)}>
                  <IconTrash />
                </IconButton>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className={`text-sm ${MUTED}`}>{tags.length ? t('core.tags.none_found') : t('core.tags.none')}</p>
      )}
      {dialog}
      {editing && (
        <TagDialog
          tag={editing}
          others={tags.filter((tag) => tag.id !== editing.id)}
          suggested={suggested}
          maxNameLength={maxNameLength}
          onClose={() => setEditing(null)}
          attempt={attempt}
        />
      )}
      {removing && (
        <ConfirmDialog
          title={t('core.tags.delete_question', { name: removing.name })}
          confirmLabel={t('core.tags.delete')}
          onConfirm={() =>
            attempt((onError) => router.delete(`${PATH}/${removing.id}`, { preserveScroll: true, onError }))
          }
          onClose={() => setRemoving(null)}
        >
          <p className="text-sm">{t('core.tags.delete_help', { count: removing.records })}</p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
  );
}

interface TagDialogProps {
  tag: Partial<UsedTag>;
  others: UsedTag[];
  suggested: string[];
  maxNameLength: number;
  onClose: () => void;
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
}

function TagDialog({ tag, others, suggested, maxNameLength, onClose, attempt }: TagDialogProps) {
  const [name, setName] = useState(tag.name ?? '');
  const [color, setColor] = useState(tag.color ?? suggested[0]);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const twin = others.find((other) => plain(other.name) === plain(name));
  const joins = twin && tag.id;
  const ready = !!name.trim() && isColor(color) && (!twin || !!joins);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!ready || busy) return;
    const options = {
      preserveScroll: true,
      onStart: () => setBusy(true),
      onSuccess: onClose,
      onError: setErrors,
      onFinish: () => setBusy(false),
    };
    if (joins) {
      // This dialog stays open below the question of who the person is.
      attempt((onError) =>
        router.post(
          `${PATH}/${tag.id}/join`,
          { name, color },
          { ...options, onError: (all) => (setErrors(all), onError(all)) },
        ),
      );
    } else if (tag.id) router.put(`${PATH}/${tag.id}`, { name, color }, options);
    else router.post(PATH, { name, color }, options);
  };

  return (
    <Dialog title={tag.id ? t('core.tags.change') : t('core.tags.new')} onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <TextField
          label={t('core.tags.name')}
          autoFocus
          autoComplete="off"
          maxLength={maxNameLength}
          value={name}
          error={errors.name ?? (twin && !joins ? t('core.tags.name_taken') : undefined)}
          onChange={(event) => {
            setErrors({});
            setName(event.target.value);
          }}
        />
        {joins ? (
          <p role="status" className="text-sm">
            {t('core.tags.join_help', { name: tag.name ?? '', other: twin.name, count: tag.records ?? 0 })}
          </p>
        ) : (
          <>
            <ColorField
              label={t('core.brand.color')}
              value={color}
              error={errors.color}
              suggested={suggested}
              onChange={setColor}
            />
            <div className="space-y-1.5">
              <p className="flex">
                <Tag name={name.trim() || t('core.tags.example')} color={isColor(color) ? color : undefined} />
              </p>
              <p className={`text-xs ${MUTED}`}>{t('core.tags.color_help')}</p>
            </div>
          </>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!ready || busy}>
            {joins ? t('core.tags.join') : tag.id ? t('core.records.save') : t('core.tags.create')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
