import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconCopy,
  IconMore,
  IconPencil,
  IconPlus,
  IconTrash,
  Menu,
  ModuleIcon,
  TabLinks,
  formatList,
  moduleText,
  t,
  type ModuleIconName,
} from '../../../web/ui-kit';
import { saidOf } from '../records/Keeping';
import { CARD, INPUT, MUTED, PRIMARY_LINK } from '../records/look';
import type { Kind, Template } from '../records/types';
import { SettingsLayout } from '../settings/SectionLayout';

interface Shelf {
  name: string;
  icon: ModuleIconName;
  count: number;
  /** The start of the address that creates a record with one. */
  use?: string;
}

interface TemplatesProps extends Kind {
  shelves: Shelf[];
  shelf: string;
  list: Template[];
  /** Where this page is. */
  address: string;
  /** Where the paper of the documents is, for whoever changes it. */
  letterhead: string;
}

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

/** The templates of a module: sdk.Library. */
export default function Templates({ texts, shelves, shelf: open, list, address, letterhead }: TemplatesProps) {
  const [search, setSearch] = useState('');
  const [deleting, setDeleting] = useState<Template>();
  const [busy, setBusy] = useState(false);
  const shelf = shelves.find(({ name }) => name === open)!;
  const named = (suffix = '') => moduleText(`${texts}shelf_${open}${suffix}`);
  const found = list.filter((one) => plain(one.name).includes(plain(search.trim())));

  return (
    <SettingsLayout help={moduleText(`${texts}templates_help`)}>
      <TabLinks
        label={t('core.templates.kinds')}
        linkComponent={Link}
        current={open}
        tabs={shelves.map(({ name, count }) => ({
          id: name,
          label: moduleText(`${texts}shelf_${name}`),
          count,
          href: `${address}?shelf=${name}`,
        }))}
      />
      <div className="flex flex-wrap items-center gap-2">
        {list.length > 0 && (
          <input
            type="search"
            aria-label={t('core.templates.search')}
            placeholder={t('core.templates.search')}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            className={`h-10 flex-1 max-md:h-11 sm:max-w-xs ${INPUT}`}
          />
        )}
        <Link href={`${address}/${open}/new`} className={`ms-auto ${PRIMARY_LINK}`}>
          {named('_new')}
        </Link>
      </div>
      {found.length > 0 ? (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {found.map((one) => (
            <li
              key={one.id}
              className="relative flex items-center gap-3 py-2.5 ps-4 pe-2 first:rounded-t-[inherit] last:rounded-b-[inherit] hover:bg-[var(--surface-subtle)]"
            >
              <ModuleIcon name={shelf.icon} className={`size-4 shrink-0 ${MUTED}`} />
              <span className="min-w-0 flex-1">
                <Link
                  href={`${address}/${open}/edit/${one.id}`}
                  className="text-sm font-medium break-words after:absolute after:inset-0"
                >
                  <bdi>{one.name}</bdi>
                </Link>
                <span className={`block text-xs tabular-nums ${MUTED}`}>{saidOf(one.details)}</span>
              </span>
              {one.colors && (
                <span className="flex gap-1 max-sm:hidden" aria-hidden="true">
                  {one.colors.map((color, at) => (
                    <span key={at} className="size-2.5 rounded-full" style={{ backgroundColor: color }} />
                  ))}
                </span>
              )}
              <span className="relative z-10 flex has-[[aria-expanded=true]]:z-20">
                <Menu
                  label={t('core.templates.actions', { name: one.name })}
                  icon={<IconMore />}
                  choices={[
                    ...(shelf.use
                      ? [
                          {
                            id: 'use',
                            label: named('_use'),
                            icon: <IconPlus />,
                            onSelect: () => router.visit(shelf.use + one.id),
                          },
                        ]
                      : []),
                    {
                      id: 'edit',
                      label: t('core.records.edit'),
                      icon: <IconPencil />,
                      onSelect: () => router.visit(`${address}/${open}/edit/${one.id}`),
                    },
                    {
                      id: 'copy',
                      label: t('core.templates.copy'),
                      icon: <IconCopy />,
                      onSelect: () => router.post(`${address}/${open}/${one.id}/copy`, {}, { preserveScroll: true }),
                    },
                    {
                      id: 'delete',
                      label: t('core.records.delete'),
                      icon: <IconTrash />,
                      onSelect: () => setDeleting(one),
                    },
                  ]}
                />
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className={`text-sm ${MUTED}`}>{list.length > 0 ? t('core.templates.none_found') : named('_none')}</p>
      )}
      {letterhead && (
        <p className="text-sm">
          <Link href={letterhead} className="underline underline-offset-4">
            {t('core.paper.open_look')}
          </Link>
        </p>
      )}
      {deleting && (
        <Dialog
          title={t('core.templates.delete_question', { name: deleting.name })}
          onClose={() => setDeleting(undefined)}
        >
          <p className="text-sm">{t('core.templates.delete_help')}</p>
          {deleting.users && (
            <p className="text-sm">
              {t('core.templates.delete_users', { count: deleting.users.length, names: formatList(deleting.users) })}
            </p>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setDeleting(undefined)}>
              {t('core.form.cancel')}
            </Button>
            <Button
              variant="danger"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                router.delete(`${address}/${open}/${deleting.id}`, {
                  onSuccess: () => setDeleting(undefined),
                  onFinish: () => setBusy(false),
                });
              }}
            >
              {t('core.records.delete')}
            </Button>
          </div>
        </Dialog>
      )}
    </SettingsLayout>
  );
}
