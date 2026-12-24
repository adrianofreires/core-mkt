import { Link, usePage } from '@inertiajs/react';
import { Notice, moduleText } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { PRIMARY_LINK } from '../records/look';
import { RecordListing } from '../records/RecordListing';
import type { List, Listing } from '../records/types';
import { useCreate } from '../records/useCreate';

/** The records of a module, one per line. */
export default function RecordList(props: Listing & { list: List }) {
  const { path, texts, canWrite, inline, list } = props;
  const { status } = usePage<SharedProps>().props;
  const create = useCreate(props);

  return (
    <AgencyLayout
      title={moduleText(`${texts}title`)}
      subtitle={moduleText(list.description ?? `${texts}description`)}
      actions={
        canWrite &&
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
        {/* Each list keeps its own search. */}
        <RecordListing key={list.tab} {...props} />
      </div>
      {create.drawer}
    </AgencyLayout>
  );
}
