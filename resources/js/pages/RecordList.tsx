import { Link, router } from '@inertiajs/react';
import { IconListChecks, IconPencil, IconTrash, moduleText, t } from '../../../web/ui-kit';
import { LogButton, useHours } from '../hours/Hours';
import { PageLinks } from '../hours/PageLinks';
import { TeamSummary } from '../hours/Totals';
import type { Page, SummaryOf } from '../hours/types';
import { Week, dayTitle } from '../hours/Week';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { LINK, PRIMARY_LINK } from '../records/look';
import { useSaid } from '../records/Offered';
import { RecordListing } from '../records/RecordListing';
import type { List, Listing } from '../records/types';
import { useCreate } from '../records/useCreate';
import { Members } from '../team/Members';

interface RecordListProps extends Listing {
  list: List;
  /** The lists that share a page of the menu, and its name. */
  pages?: Page[];
  heading?: string;
  /** What the hours add up to, for the lists of entries. */
  summary?: SummaryOf;
  /** The page with the sums of the records, for whoever may see it. */
  overview?: string;
  /** The page that compares the records with what a bank says, for whoever may see it. */
  statement?: string;
}

/** The records of a module, one per line. */
export default function RecordList({ pages, heading, summary, overview, statement, ...props }: RecordListProps) {
  const { path, texts, creates, imports, inline, list } = props;
  const { notice, bar } = useSaid();
  useFresh(['list', 'board', 'statuses', 'summary'], props.module);
  const create = useCreate(props.creates ? props : null);

  return (
    <AgencyLayout
      title={moduleText(heading ?? `${texts}title`)}
      subtitle={moduleText(list.description ?? `${texts}description`)}
      actions={
        (creates || imports || summary || overview || statement) && (
          <>
            {summary && <LogButton />}
            {overview && (
              <Link href={overview} className={LINK}>
                {moduleText(`${texts}overview`)}
              </Link>
            )}
            {statement && (
              <Link href={statement} className={LINK}>
                {moduleText(`${texts}statement`)}
              </Link>
            )}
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
        {pages && <PageLinks pages={pages} current={path} />}
        {/* Each list keeps its own search. */}
        {summary ? (
          <Entries key={list.tab} {...props} summary={summary} />
        ) : path === '/app/team' ? (
          <Members {...props} />
        ) : (
          <RecordListing key={list.tab} {...props} />
        )}
        {bar}
      </div>
      {create.drawer}
    </AgencyLayout>
  );
}

/** The time that people logged. A line opens its entry, and that of someone else its record. */
function Entries({ summary, ...props }: Listing & { list: List; summary: SummaryOf }) {
  const hours = useHours();
  const { week, entries } = summary;

  return (
    <>
      {week ? <Week week={week} path={props.path} /> : <TeamSummary summary={summary} />}
      <RecordListing
        {...props}
        groupTitle={(day) => dayTitle(day, summary)}
        acts={({ id, href }) => {
          const entry = entries[id];
          const own = hours && entry?.can;

          return {
            open: own ? () => hours.edit(entry) : undefined,
            shortcuts: own
              ? [
                  { id: 'edit', label: t('core.hours.edit'), icon: <IconPencil />, onSelect: () => hours.edit(entry) },
                  {
                    id: 'delete',
                    label: t('core.hours.delete'),
                    icon: <IconTrash />,
                    onSelect: () => hours.drop(entry),
                  },
                ]
              : [],
            more: href
              ? [
                  {
                    id: 'view',
                    label: t('core.hours.open_record'),
                    icon: <IconListChecks />,
                    onSelect: () => router.visit(href),
                  },
                ]
              : [],
          };
        }}
      />
    </>
  );
}
