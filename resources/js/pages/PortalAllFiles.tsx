import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, IconFilter, IconSearch, IconUpload, SelectField, TextField, moduleText, t } from '../../../web/ui-kit';
import { Pending, Upload } from '../files/Files';
import { useEverySending, type Stored } from '../files/files';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_FILES, PORTAL_H1 } from '../portal/look';
import { SendDrawer, type Destinations } from '../portal/SendDrawer';
import { Shelf, type Shelved, type Source } from '../portal/shelf';
import { None } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, LINK, MUTED } from '../records/look';

const KINDS = {
  image: 'core.files.group_image',
  media: 'core.files.group_media',
  pdf: 'core.files.kind_pdf',
  document: 'core.files.group_document',
  design: 'core.files.group_design',
  archive: 'core.files.group_archive',
} as const;

interface PortalAllFilesProps {
  asked: { search: string; from: string; kind: string; by: string; after: string };
  files: {
    list: Shelved[];
    more: boolean;
    /** What the person sent, before the check ends. */
    pending: Stored[];
    sources: Source[];
    /** The sources and the kinds that some file has. */
    has: string[];
    kinds: (keyof typeof KINDS)[];
    /** There are files of both sides. */
    both: boolean;
    some: boolean;
  };
  /** Missing when the client sends nothing. */
  sending: Destinations | null;
}

/** Every file that the client sees, on one page. */
export default function PortalAllFiles({ asked, files, sending }: PortalAllFilesProps) {
  const { agency, portal } = usePage<PortalProps>().props;
  const [text, setText] = useState(asked.search);
  const [open, setOpen] = useState(false);
  const [filters, setFilters] = useState(false);
  const going = useEverySending(PORTAL_FILES);
  const known = new Set(going.map(({ id }) => id));
  const busy = files.pending.filter(({ id }) => !known.has(id));
  const last = files.list.at(-1);
  const chosen = [asked.from, asked.kind, asked.by].filter(Boolean).length;
  useFresh(['files', 'sending']);

  const address = (change: Partial<PortalAllFilesProps['asked']>) => {
    const all = new URLSearchParams(
      Object.entries({ ...asked, after: '', ...change }).filter(([, value]) => value) as [string, string][],
    );

    return all.size > 0 ? `${PORTAL_FILES}?${all}` : PORTAL_FILES;
  };
  const go = (change: Partial<PortalAllFilesProps['asked']>) =>
    router.get(address(change), {}, { preserveState: true, preserveScroll: true });
  const clear = () => {
    setText('');
    router.get(PORTAL_FILES, {}, { preserveState: true, preserveScroll: true });
  };

  const sources = files.sources.filter(({ value }) => files.has.includes(value) || value === asked.from);

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <h1 className={PORTAL_H1}>{t('core.portal_files.portal_title')}</h1>
            <p className={`mt-2 max-w-[60ch] text-sm ${MUTED}`}>{t('core.portal_files.help')}</p>
          </div>
          {sending && (
            <Button className="max-md:min-h-11" disabled={portal.preview} onClick={() => setOpen(true)}>
              <IconUpload />
              {t('core.portal.send_file')}
            </Button>
          )}
        </div>
        {going.length + busy.length > 0 && (
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {going.map((one) => (
              <Upload key={one.key} one={one} />
            ))}
            {busy.map((file) => (
              <Pending key={file.id} file={file} scanned={sending?.scanned ?? true} />
            ))}
          </ul>
        )}
        {(files.some || !!asked.search || chosen > 0) && (
          <div className="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[1.6fr_1fr_1fr_1fr]">
            <form
              role="search"
              className="flex items-end gap-2"
              onSubmit={(event) => {
                event.preventDefault();
                go({ search: text.trim() });
              }}
            >
              <div className="min-w-0 flex-1">
                <TextField
                  label={t('core.portal_files.search')}
                  type="search"
                  maxLength={100}
                  value={text}
                  onChange={(event) => {
                    setText(event.target.value);
                    // The button of the browser that empties the field.
                    if (!event.target.value && asked.search) go({ search: '' });
                  }}
                />
              </div>
              <Button type="submit">{t('core.portal.search')}</Button>
            </form>
            <Button className="min-h-11 sm:hidden" aria-expanded={filters} onClick={() => setFilters(!filters)}>
              <IconFilter />
              {t('core.portal_files.filters', { count: chosen })}
            </Button>
            <div className={filters ? 'contents' : 'hidden sm:contents'}>
              {(sources.length > 1 || asked.from) && (
                <SelectField
                  label={t('core.portal_files.from')}
                  value={asked.from}
                  onChange={(event) => go({ from: event.target.value })}
                >
                  <option value="">{t('core.portal_files.from_all')}</option>
                  {sources.map(({ value, name }) => (
                    <option key={value} value={value}>
                      {moduleText(name)}
                    </option>
                  ))}
                </SelectField>
              )}
              {(files.kinds.length > 1 || asked.kind) && (
                <SelectField
                  label={t('core.portal_files.kind')}
                  value={asked.kind}
                  onChange={(event) => go({ kind: event.target.value })}
                >
                  <option value="">{t('core.portal_files.kind_all')}</option>
                  {(Object.keys(KINDS) as (keyof typeof KINDS)[])
                    .filter((kind) => files.kinds.includes(kind) || kind === asked.kind)
                    .map((kind) => (
                      <option key={kind} value={kind}>
                        {t(KINDS[kind])}
                      </option>
                    ))}
                </SelectField>
              )}
              {(files.both || asked.by) && (
                <SelectField
                  label={t('core.portal_files.by')}
                  value={asked.by}
                  onChange={(event) => go({ by: event.target.value })}
                >
                  <option value="">{t('core.portal_files.by_all')}</option>
                  <option value="agency">{agency.name}</option>
                  <option value="client">{portal.client}</option>
                </SelectField>
              )}
            </div>
          </div>
        )}
        {files.list.length > 0 ? (
          <Shelf list={files.list} sources={files.sources} />
        ) : asked.search || chosen > 0 ? (
          <div className={`${CARD} space-y-3 p-8 text-center text-sm`}>
            <IconSearch className="mx-auto size-5" />
            <p role="status">{t('core.portal_files.not_found')}</p>
            <Button onClick={clear}>{t('core.portal_files.clear')}</Button>
          </div>
        ) : (
          <None text={t('core.portal_files.none')} />
        )}
        {(asked.after || files.more) && (
          <p className="flex gap-3">
            {asked.after && (
              <Link href={address({})} className={LINK}>
                {t('core.portal.first_page')}
              </Link>
            )}
            {files.more && last && (
              <Link href={address({ after: last.id })} className={LINK}>
                {t('core.portal.next_page')}
              </Link>
            )}
          </p>
        )}
        {open && sending && <SendDrawer into={sending} onClose={() => setOpen(false)} />}
      </div>
    </PortalLayout>
  );
}
