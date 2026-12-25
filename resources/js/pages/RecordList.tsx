import { Link } from '@inertiajs/react';
import { TabLinks, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { LINK, PRIMARY_LINK } from '../records/look';
import { useSaid } from '../records/Offered';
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
  const { path, texts, creates, imports, inline, list } = props;
  const { notice, bar } = useSaid();
  useFresh(['list', 'board', 'statuses'], props.module);
  const create = useCreate(props.creates ? props : null);

  return (
    <AgencyLayout
      title={moduleText(pages?.[0].label ?? `${texts}title`)}
      subtitle={moduleText(list.description ?? `${texts}description`)}
      actions={
        (creates || imports) && (
          <>
            {imports && (
              <Link href={imports} className={LINK}>
                {t('core.import.open')}
              </Link>
            )}
            {creates &&
              (inline ? (
                create.button
              ) : (
                <Link href={`${path}/new`} className={PRIMARY_LINK}>
                  {moduleText(`${texts}create`)}
                </Link>
              ))}
          </>
        )
      }
    >
      <div className="space-y-4">
        {notice}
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
        {bar}
      </div>
      {create.drawer}
    </AgencyLayout>
  );
}
