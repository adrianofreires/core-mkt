import { Link, usePage } from '@inertiajs/react';
import { Notice, TabLinks, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { PRIMARY_LINK } from '../records/look';
import { RecordListing } from '../records/RecordListing';
import type { List, Listing } from '../records/types';
import { useCreate } from '../records/useCreate';

/** Another list that shares the page of the menu. */
interface Page {
  path: string;
  label: string;
}

/** The records of a module, one per line. */
export default function RecordList({ pages, ...props }: Listing & { list: List; pages?: Page[] }) {
  const { path, texts, creates, inline, list } = props;
  const { status } = usePage<SharedProps>().props;
  useFresh(['list', 'board', 'statuses']);
  const create = useCreate(props.creates ? props : null);

  return (
    <AgencyLayout
      title={moduleText(pages?.[0].label ?? `${texts}title`)}
      subtitle={moduleText(list.description ?? `${texts}description`)}
      actions={
        creates &&
        (inline ? (
          create.button
        ) : (
          <Link href={`${path}/new`} className={PRIMARY_LINK}>
            {moduleText(`${texts}create`)}
          </Link>
        ))
      }
    >
      <div className="space-y-4">
        {status && <Notice tone="positive">{status}</Notice>}
        {pages && (
          <TabLinks
            label={t('core.records.lists')}
            linkComponent={Link}
            current={path}
            tabs={pages.map((page) => ({ id: page.path, label: moduleText(page.label), href: page.path }))}
          />
        )}
        {/* Each list keeps its own search. */}
        <RecordListing key={list.tab} {...props} />
      </div>
      {create.drawer}
    </AgencyLayout>
  );
}
