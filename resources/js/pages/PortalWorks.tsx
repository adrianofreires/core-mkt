import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, IconSearch, TextField, moduleText, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_H1 } from '../portal/look';
import { Cards, Lines, None, type WorkList, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, LINK, MUTED } from '../records/look';

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

interface PortalWorksProps {
  kind: Works;
  list: WorkList;
  search: string;
  done: boolean;
  after: string;
}

/** What the agency showed of a kind of record. */
export default function PortalWorks({ kind, list, search, done, after }: PortalWorksProps) {
  const { agency } = usePage<PortalProps>().props;
  const [text, setText] = useState(search);
  const last = list.items.at(-1);
  const address = (query: Record<string, string>) => {
    const all = new URLSearchParams(Object.entries(query).filter(([, value]) => value));

    return all.size > 0 ? `${kind.path}?${all}` : kind.path;
  };
  const now = { search, done: done && !search ? '1' : '' };
  useFresh(['list']);

  const tab = (is: boolean, name: string, count: number) => (
    <Link
      href={address({ done: is ? '1' : '' })}
      preserveScroll
      aria-current={done === is ? 'page' : undefined}
      className={`inline-flex min-h-11 items-center gap-2 rounded-md px-3 text-sm ${FOCUS} ${done === is ? 'bg-[var(--accent-soft)] font-medium text-[var(--text-primary)]' : `${MUTED} hover:bg-[var(--surface-subtle)]`}`}
    >
      {name}
      <span className="text-xs tabular-nums">{count}</span>
    </Link>
  );

  let found = <Lines kind={kind} items={list.items} within />;
  if (kind.holds) found = <Cards kind={kind} items={list.items} />;
  if (list.items.length === 0) {
    found =
      search || (!kind.holds && list.open + list.ended > 0) ? (
        <p className={`${CARD} flex items-center gap-3 p-6 text-sm`}>
          <IconSearch className="size-4 shrink-0" />
          <span className="min-w-0 break-words">
            {search ? t('core.portal.not_found', { text: search }) : t('core.portal.nothing_there')}
          </span>
        </p>
      ) : (
        <None text={moduleText(`${kind.texts}portal_none`, { agency: agency.name })} />
      );
  }

  return (
    <PortalLayout>
      <div className="space-y-6">
        <h1 className={PORTAL_H1}>{moduleText(`${kind.texts}portal_title`)}</h1>
        {!kind.holds && list.open + list.ended > 0 && (
          <div className="flex flex-wrap items-end gap-4">
            <form
              role="search"
              className="flex w-full max-w-md items-end gap-2"
              onSubmit={(event) => {
                event.preventDefault();
                router.get(address({ search: text.trim() }), {}, { preserveState: true, preserveScroll: true });
              }}
            >
              <div className="min-w-0 flex-1">
                <TextField
                  label={moduleText(`${kind.texts}portal_search`)}
                  type="search"
                  maxLength={100}
                  value={text}
                  onChange={(event) => {
                    setText(event.target.value);
                    // The button of the browser that empties the field.
                    if (!event.target.value && search)
                      router.get(kind.path, {}, { preserveState: true, preserveScroll: true });
                  }}
                />
              </div>
              <Button type="submit">{t('core.portal.search')}</Button>
            </form>
            {!search && (
              <nav aria-label={t('core.portal.which')} className="flex gap-1">
                {tab(false, moduleText(`${kind.texts}portal_open`), list.open)}
                {tab(true, moduleText(`${kind.texts}portal_ended`), list.ended)}
              </nav>
            )}
          </div>
        )}
        {found}
        {(after || list.more) && (
          <p className="flex gap-3">
            {after && (
              <Link href={address(now)} className={LINK}>
                {t('core.portal.first_page')}
              </Link>
            )}
            {list.more && last && (
              <Link href={address({ ...now, after: last.id })} className={LINK}>
                {t('core.portal.next_page')}
              </Link>
            )}
          </p>
        )}
      </div>
    </PortalLayout>
  );
}
