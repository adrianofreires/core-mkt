import { useRef, useState, type ReactNode } from 'react';
import { Link } from '@inertiajs/react';
import {
  Button,
  IconCircleX,
  IconCopy,
  IconDownload,
  IconEye,
  IconListChecks,
  IconListTree,
  IconOut,
  IconPencil,
  IconTemplate,
  IconTrash,
  Menu,
  ModuleIcon,
  Notice,
  SelectField,
  TabLinks,
  formatDate,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { HoursCard } from '../hours/HoursCard';
import { GroupHours } from '../hours/Totals';
import type { GroupHoursOf, HoursOf } from '../hours/types';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { CustomCard, Incomplete } from '../records/CustomCard';
import { ExportDrawer } from '../records/ExportDrawer';
import { Conflict } from '../records/Conflict';
import { Files } from '../files/Files';
import type { Folder } from '../files/files';
import type { Talk } from '../records/comments/talk';
import { Extras } from '../records/extras/Extras';
import { PaperTab } from '../records/paper/PaperTab';
import type { PaperPage } from '../records/paper/paper';
import { PayCard } from '../records/paying/PayCard';
import type { PayDesk } from '../records/paying/pay';
import { JustNow } from '../records/extras/JustNow';
import type { About } from '../records/extras/reminders';
import { split } from '../records/fields';
import { StepCard } from '../records/flow/StepCard';
import { stateOf } from '../records/flow/flow';
import { useFresh } from '../records/fresh';
import { Fact, InlineFields, InlineText, RenameDialog, useInline } from '../records/InlineFields';
import { CARD, H2, LINK, MUTED } from '../records/look';
import { IntoDialog } from '../records/IntoDialog';
import { preview } from '../clients/PortalAccess';
import { BrandButton } from '../clients/BrandButton';
import { useSaid } from '../records/Offered';
import { KeepDialog } from '../records/Keeping';
import { PartOf } from '../records/PartOf';
import { RecordPanel } from '../records/panels';
import { choicesOf } from '../records/parts';
import { RecordCell } from '../records/RecordCell';
import { RecordListing } from '../records/RecordListing';
import { Beside, type BesideHandle, type BesideOf } from '../records/reviews/Beside';
import { askedOf } from '../records/reviews/NewDrawer';
import type { Review } from '../records/reviews/review';
import { Workspace } from '../records/reviews/Workspace';
import { Conversations } from '../records/showing/Conversations';
import { ShowDrawer } from '../records/showing/ShowDrawer';
import { PortalCard } from '../records/showing/PortalCard';
import type { Desk } from '../records/showing/types';
import { SigningCards } from '../records/signing/SigningCards';
import { Versions } from '../records/signing/Versions';
import type { SigningPage, Version } from '../records/signing/signing';
import { StagesTab } from '../records/stages/StagesTab';
import {
  optionText,
  type Around,
  type Card,
  type Cell,
  type CustomValue,
  type Field,
  type Kind,
  type Listing,
  type Option,
  type Panel,
  type Said,
  type Stages,
  type Step,
  type Tab,
  type Whole,
} from '../records/types';
import { Banners, TurnsMenu, useTurns } from '../records/asks/Turns';
import { useCreate } from '../records/useCreate';
import { useRecordActions } from '../records/useRecordActions';

interface RecordProps extends Kind {
  id: string;
  record: Around & {
    title: string;
    code?: string;
    status?: string;
    tabs: Tab[];
    tab: string;
    facts?: { label: string; cell: Cell }[];
    panels: Panel[] | null;
    own?: boolean;
    pending?: number;
    /** The text of the button that downloads what a client may read of it. */
    for_client?: string;
    hint?: string;
    note?: string;
    parent?: { title: string; href: string };
    /** The person may save it as a template. */
    keeping?: { about: Said; people?: boolean };
    /** The custom fields, unless the page changes them, and the required ones that are empty. */
    custom?: CustomValue[];
    missing?: string[];
    part_of?: Whole;
    parts?: Card[];
    /** Its place in a workflow. */
    step?: Step;
    /** Where the person may take it: part_out or part_into. */
    goes?: 'part_out' | 'part_into';
  };
  exports: Option[] | null;
  /** The record can become a PDF. */
  paper: boolean;
  /** The text that becomes a document, on the tab that has it: sdk.Paper. */
  text?: PaperPage;
  /** Who signs it, on the same tab, and on another one what happened to each version: sdk.Signing. */
  signing?: SigningPage;
  versions?: Version[];
  /** The fields that the page changes, for a kind that is inline. */
  fields?: Field[];
  /** The records that belong to this one. The list comes only on its tab. */
  children?: (Listing & { quick?: string }) | null;
  /** On the tab that has the records inside this one by stage. */
  stages?: { stages: Stages; kind: Kind; colors: string[] } | null;
  /** What the person keeps about the record. */
  about?: About;
  /** The time that it took, for a kind of record on which people spend hours. */
  hours?: HoursOf | null;
  /** On the tab of the hours of its records. */
  groupHours?: GroupHoursOf;
  /** The comments, on the page or on the tab that has them. */
  talk?: Talk;
  /** The files, on the page or on the tab that has them. */
  files?: Folder;
  /** Where the brand of its client is, once that has something. */
  brand?: string;
  /** The versions of the record, and what was decided about them. */
  review?: Review;
  /** What its client sees of it. */
  portal?: Desk | null;
  /** The page where its client reads it and how to pay it. */
  paying?: PayDesk | null;
  /** The records of other modules about this one. */
  beside?: BesideOf[];
}

/** One record of a module. The module chooses the tabs, the facts, the panels, and the fields. */
export default function RecordPage({
  id,
  record,
  exports,
  paper,
  text,
  signing,
  versions,
  fields = [],
  children,
  stages,
  about,
  talk,
  files,
  brand,
  hours,
  groupHours,
  review,
  portal,
  paying,
  beside = [],
  ...kind
}: RecordProps) {
  const { path, texts, statuses, canWrite, inline, deletion } = kind;
  const { notice, bar } = useSaid();
  const [moving, setMoving] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [showing, setShowing] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [keeping, setKeeping] = useState(false);
  const actions = useRecordActions(kind);
  const turning = useTurns(`${path}/${id}`, texts, kind.asks ?? []);
  const create = useCreate(children, 'children');

  useFresh(
    [
      'record',
      'statuses',
      'fields',
      'children',
      'stages',
      'exports',
      'text',
      'signing',
      'versions',
      'about',
      'talk',
      'files',
      'brand',
      'hours',
      'groupHours',
      'review',
      'portal',
      'paying',
      'beside',
    ],
    kind.module,
  );

  const maker = useRef<BesideHandle>(null);
  const makes = beside.find((one) => one.reviews && one.creates);
  const address = `${path}/${id}`;
  const subject = { ...record, id, repeats: !!record.repeating?.rule, time: hours ?? undefined };
  const changes = canWrite || !!record.own;
  const editor = useInline(address, fields);
  const name = fields[0];
  // The editor of a rich text shows its own.
  const clash = fields.some((field) => field.name === editor.conflict?.name && field.kind !== 'rich')
    ? editor.conflict
    : undefined;
  const now = statuses?.find((one) => one.value === record.status);
  const next = now?.final ? statuses?.find((one) => !one.final) : statuses?.find((one) => one.final);

  const more = [
    ...(children?.canWrite && !children.list
      ? [
          {
            id: 'create',
            label: moduleText(`${children.texts}create`),
            icon: <IconListChecks />,
            onSelect: create.start,
          },
        ]
      : []),
    ...(name
      ? [
          {
            id: 'rename',
            label: t('core.records.rename'),
            icon: <IconPencil />,
            onSelect: () => setRenaming(true),
          },
        ]
      : []),
    ...(canWrite && kind.copies && !review
      ? [
          {
            id: 'copy',
            label: moduleText(`${texts}copy`),
            icon: <IconCopy />,
            onSelect: () => actions.copy(subject),
          },
        ]
      : []),
    ...(record.keeping
      ? [
          {
            id: 'keep',
            label: t('core.templates.keep'),
            icon: <IconTemplate />,
            onSelect: () => setKeeping(true),
          },
        ]
      : []),
    ...(portal?.papers && portal.reveals && !portal.why
      ? [
          {
            id: 'portal',
            label: moduleText(`${texts}${portal.marked ? 'portal_hide' : 'portal_ask'}`),
            icon: <IconEye />,
            onSelect: () => setShowing(true),
          },
        ]
      : []),
    ...(portal?.papers && portal.previews && portal.client && portal.readers?.[0]
      ? [
          {
            id: 'preview',
            label: t('core.portal_access.see_as', { name: portal.readers[0].name.split(' ')[0] }),
            icon: <IconEye />,
            onSelect: () => preview(portal.client!, portal.readers![0].contact, `/portal/${portal.path}`),
          },
        ]
      : []),
    ...(record.goes
      ? [
          {
            id: 'goes',
            label: moduleText(`${texts}${record.goes}`),
            icon: record.goes === 'part_out' ? <IconOut /> : <IconListTree />,
            onSelect: () => (record.goes === 'part_out' ? editor.run('part_out') : setMoving(true)),
          },
        ]
      : []),
    ...(record.for_client
      ? [
          {
            id: 'for_client',
            label: moduleText(record.for_client),
            icon: <IconDownload />,
            onSelect: () => window.location.assign(`${address}/for-client`),
          },
        ]
      : []),
    ...(exports?.length
      ? [
          {
            id: 'export',
            label: t('core.records.export'),
            icon: <IconDownload />,
            onSelect: () => setExporting(true),
          },
        ]
      : []),
    ...(review ? kind.bulk : [])
      .filter(({ name }) => name === (review?.closed ? 'restore' : 'archive'))
      .map(({ name, label, icon }) => ({
        id: name,
        label: moduleText(label),
        icon: <ModuleIcon name={icon} />,
        onSelect: () => editor.run(name),
      })),
    ...(kind.cancels && !now?.final
      ? [
          {
            id: 'cancel',
            label: moduleText(`${texts}cancel`),
            icon: <IconCircleX />,
            onSelect: () => actions.cancel(subject),
          },
        ]
      : []),
    ...(deletion && !record.stays && !review?.decisions.length // What somebody decided stays.
      ? [
          {
            id: 'delete',
            label: moduleText(`${texts}delete`),
            icon: <IconTrash />,
            onSelect: () => actions.remove(subject),
          },
        ]
      : []),
  ];

  const panels = record.panels ?? [];
  const facts = record.facts ?? [];
  // Nobody works on a step before its turn, and the main button is that of the step whose turn it is.
  const waits = !!record.step?.waits && !record.step.freed;
  const flowing = panels.some(
    ({ parts }) => parts?.flow && parts.list.some((part) => part.own && stateOf(part, statuses ?? []) === 'open'),
  );
  const statusField = !waits && statuses && record.status && (
    <SelectField
      label={moduleText(`${texts}status`)}
      value={record.status}
      onChange={(event) => {
        const chosen = statuses.find((one) => one.value === event.target.value);
        if (chosen) actions.setStatus(subject, chosen);
      }}
    >
      {choicesOf(statuses, record.status).map((option) => (
        <option key={option.value} value={option.value}>
          {optionText(option)}
        </option>
      ))}
    </SelectField>
  );
  // Beside the name of the client, where the page shows it.
  const brandButton = brand && !facts.some(({ cell }) => cell.kind === 'client') && <BrandButton address={brand} />;
  const factList = (
    <dl className="space-y-3 text-sm">
      {!changes && record.status && (
        <Fact name={moduleText(`${texts}status`)}>
          <RecordCell cell={{ kind: 'status', text: record.status }} statuses={statuses ?? []} />
        </Fact>
      )}
      {facts.map((fact) => (
        <Fact key={fact.label} name={moduleText(fact.label)}>
          <span className="flex flex-wrap items-center justify-between gap-2">
            <RecordCell cell={fact.cell} statuses={statuses ?? []} />
            {brand && fact.cell.kind === 'client' && <BrandButton address={brand} />}
          </span>
        </Fact>
      ))}
      {portal?.papers && (
        <Fact name={t('core.showing.title')}>
          {portal.shown && portal.since
            ? moduleText(`${texts}portal_since`, { date: formatDate(portal.since) })
            : moduleText(`${texts}portal_internal`)}
        </Fact>
      )}
    </dl>
  );
  const note = record.note && <p className={`text-xs ${MUTED}`}>{moduleText(record.note)}</p>;
  // A comment may become a part of this record, or of the one that this is a part of.
  const whole = panels.some(({ kind, add }) => kind === 'parts' && add)
    ? id
    : canWrite
      ? record.part_of?.id
      : undefined;

  const already = record.turns?.find(({ ask }) => ask === 'sign');
  const shownPanels = panels.map((panel) => (
    <RecordPanel
      key={`${record.tab}-${panel.label}`}
      panel={panel}
      actions={`${address}/actions`}
      kind={kind}
      own={actions}
      whole={record.title}
      start={turning.start}
      titled={panels.length > 1}
    />
  ));
  const main = (
    <>
      {versions && <Versions list={versions} home={`${address}/signing`} />}
      {record.step && !now?.final && <StepCard step={record.step} title={record.title} run={editor.run} />}
      {fields
        .filter((field) => field.kind === 'rich')
        .map((field) => (
          <InlineText key={field.name} inline={editor} field={field} />
        ))}
      {beside.map((one) => (
        <Beside key={one.path} kind={one} ref={one === makes ? maker : undefined} />
      ))}
      {files && (
        <Files
          key={`files-${id}`}
          folder={files}
          compact={!files.tab}
          use={
            makes && {
              label: moduleText(`${makes.texts}beside_file`),
              onSelect: (file) => maker.current?.withFile(file),
            }
          }
        />
      )}
      {shownPanels}
      {record.custom && <CustomCard values={record.custom} />}
      {children?.list && (
        <RecordListing
          {...children}
          list={children.list}
          quickAdd={children.quick && children.canWrite ? `${address}/actions/${children.quick}` : undefined}
        />
      )}
      {stages && <StagesTab key={id} {...stages} address={address} texts={texts} />}
      {groupHours && <GroupHours group={groupHours} />}
      {talk && (
        <Conversations
          key={id}
          talk={talk}
          desk={portal}
          titled={!talk.tab}
          partsAt={whole && `${path}/${whole}/actions/part_add`}
        />
      )}
    </>
  );

  const inPortal = portal && !portal.papers && (
    <PortalCard desk={portal} texts={texts} address={address} wide={!portal.files} />
  );
  const extras = (
    <>
      {paying && <PayCard key={id} desk={paying} address={address} />}
      {portal?.files && inPortal}
      {hours && (
        <HoursCard key={id} card={hours} title={record.title} whole={record.part_of?.title} finished={!!now?.final} />
      )}
      {about && (
        <Extras
          id={id}
          address={address}
          texts={texts}
          title={record.title}
          about={about}
          repeating={record.repeating}
          following={record.following}
        />
      )}
    </>
  );
  const news = <JustNow key={record.tab} entries={panels.find(({ kind }) => kind === 'events')?.entries} />;

  let content: ReactNode = main;
  if (text) {
    content = (
      <PaperTab
        key={id}
        address={address}
        page={text}
        keeping={record.keeping && moduleText(record.keeping.about.key, record.keeping.about.values)}
        above={(dirty) => (
          <>
            {signing && (
              <SigningCards
                address={address}
                page={signing}
                dirty={dirty}
                onAlready={already && signing.steps.includes('prepare') ? () => turning.start(already) : undefined}
              />
            )}
            {shownPanels}
          </>
        )}
      />
    );
  } else if (fields.length > 0) {
    const aside = split(
      fields.filter((field) => field !== name && field.name !== 'status' && field.kind !== 'rich'),
      'group',
    );
    const unknown = Object.entries(editor.errors).find(([field]) => !fields.some((one) => one.name === field));
    content = (
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_320px] lg:grid-rows-[auto_1fr]">
        <aside className={`${CARD} space-y-4 p-5 lg:col-start-2`}>
          {news}
          {unknown && <Notice tone="danger">{unknown[1]}</Notice>}
          {statusField}
          <InlineFields inline={editor} fields={aside.find((part) => !part.name)?.fields ?? []} />
          {brandButton}
          {facts.length > 0 && (
            <div className="border-t border-[var(--border-subtle)] space-y-3 pt-4">
              {factList}
              {note}
            </div>
          )}
        </aside>
        <div className="space-y-4 max-lg:order-3 lg:col-start-2">
          {aside
            .filter((part) => part.name)
            .map((part) => (
              <section key={part.name} className={`${CARD} space-y-4 p-5`}>
                <h2 className={H2}>{moduleText(part.name)}</h2>
                <InlineFields inline={editor} fields={part.fields} />
              </section>
            ))}
          {extras}
        </div>
        <div className="min-w-0 space-y-4 lg:col-start-1 lg:row-span-2 lg:row-start-1">{main}</div>
      </div>
    );
  } else if (facts.length > 0) {
    content = (
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_300px]">
        <div className="space-y-4 max-lg:contents lg:order-2">
          <aside className={`${CARD} space-y-4 p-5`}>
            {news}
            {changes && statusField}
            {factList}
            {brandButton}
            {note}
          </aside>
          <div className="space-y-4 max-lg:order-3">{extras}</div>
        </div>
        <div className="min-w-0 space-y-4">{main}</div>
      </div>
    );
  }

  const back = (
    <Link href={record.parent?.href ?? path} className="underline">
      {record.parent ? t('core.records.back_to', { name: record.parent.title }) : moduleText(`${texts}back`)}
    </Link>
  );
  if (review && talk) {
    const known = fields.filter((field) => field !== name);
    const unknown = Object.entries(editor.errors).find(([field]) => !known.some((one) => one.name === field));

    return (
      <AgencyLayout title={record.title} subtitle={record.code}>
        <div className="space-y-4">
          {notice}
          <Incomplete missing={record.missing} />
          {record.hint && <p className={`text-start text-sm ${MUTED}`}>{moduleText(record.hint)}</p>}
          {unknown && <Notice tone="danger">{unknown[1]}</Notice>}
          <Workspace
            key={id}
            address={address}
            title={record.title}
            texts={texts}
            review={review}
            talk={talk}
            entries={panels.find((panel) => panel.kind === 'events')?.entries ?? []}
            above={back}
            brand={brand && <BrandButton address={brand} />}
            more={more}
            details={
              <>
                <dl className="text-sm">
                  <Fact name={moduleText(`${texts}status`)}>
                    <RecordCell cell={{ kind: 'status', text: record.status }} statuses={statuses ?? []} />
                  </Fact>
                </dl>
                {split(askedOf(known, editor.values), 'group').map((part) => (
                  <section key={part.name} className="space-y-4">
                    {part.name && <h2 className={H2}>{moduleText(part.name)}</h2>}
                    <InlineFields inline={editor} fields={part.fields} />
                  </section>
                ))}
                {facts.length > 0 && (
                  <div className="border-t border-[var(--border-subtle)] pt-4">
                    <dl className="space-y-3 text-sm">
                      {facts.map((fact) => (
                        <Fact key={fact.label} name={moduleText(fact.label)}>
                          <RecordCell cell={fact.cell} statuses={statuses ?? []} />
                        </Fact>
                      ))}
                    </dl>
                  </div>
                )}
                {record.custom && <CustomCard values={record.custom} />}
                {about && <Extras id={id} address={address} texts={texts} title={record.title} about={about} />}
              </>
            }
          />
          {clash && !renaming && (
            <Conflict
              text={clash.text}
              onInsist={() => editor.save(clash.name, undefined, { insist: true })}
              onDrop={() => editor.forget(clash.name)}
            />
          )}
          {bar}
        </div>
        {actions.dialog}
        {renaming && name && <RenameDialog inline={editor} field={name} onClose={() => setRenaming(false)} />}
      </AgencyLayout>
    );
  }

  return (
    <AgencyLayout
      title={record.title}
      subtitle={record.code}
      actions={
        <>
          {canWrite && !inline && !record.locked && (
            <Link href={`${address}/edit`} className={LINK}>
              {t('core.records.edit')}
            </Link>
          )}
          {!!record.turns?.length && (
            <TurnsMenu label={moduleText(`${texts}turns`)} turns={record.turns} start={turning.start} />
          )}
          {more.length > 0 && <Menu label={t('core.records.more')} choices={more} />}
          {children?.list && children.canWrite && create.button}
          {inline && changes && next && !waits && (
            <Button
              variant={now?.final || flowing ? 'secondary' : 'primary'}
              onClick={() => actions.setStatus(subject, next)}
            >
              {now?.final ? t('core.records.reopen') : t('core.records.finish')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4">
        <p className={`flex flex-wrap items-center gap-x-4 gap-y-1 text-start text-sm ${MUTED}`}>
          {back}
          {record.part_of && <PartOf whole={record.part_of} texts={texts} path={path} />}
        </p>
        {!!record.banners?.length && <Banners list={record.banners} start={turning.start} />}
        {record.tabs.length > 0 && (
          <TabLinks
            label={t('core.records.parts')}
            linkComponent={Link}
            current={record.tab}
            tabs={record.tabs.map((tab, index) => ({
              id: tab.name,
              label: moduleText(tab.label),
              count: tab.count,
              href: index === 0 ? address : `${address}?tab=${tab.name}`,
            }))}
          />
        )}
        {notice}
        <Incomplete missing={record.missing} />
        {record.hint && <p className={`text-start text-sm ${MUTED}`}>{moduleText(record.hint)}</p>}
        {portal && !portal.files && record.tab === (record.tabs[0]?.name ?? record.tab) && inPortal}
        {content}
        {clash && !renaming && (
          <Conflict
            text={clash.text}
            onInsist={() => editor.save(clash.name, undefined, { insist: true })}
            onDrop={() => editor.forget(clash.name)}
          />
        )}
        {bar}
      </div>
      {actions.dialog}
      {turning.drawer}
      {showing && portal && (
        <ShowDrawer desk={portal} texts={texts} address={address} onClose={() => setShowing(false)} />
      )}
      {moving && <IntoDialog address={address} texts={texts} onClose={() => setMoving(false)} />}
      {create.drawer}
      {keeping && record.keeping && (
        <KeepDialog
          address={`${address}/actions/template_keep`}
          name={record.title}
          about={moduleText(record.keeping.about.key, record.keeping.about.values)}
          people={record.keeping.people}
          onClose={() => setKeeping(false)}
        />
      )}
      {renaming && name && <RenameDialog inline={editor} field={name} onClose={() => setRenaming(false)} />}
      {exporting && (
        <ExportDrawer
          address={address}
          title={record.title}
          parts={exports ?? []}
          paper={paper}
          onClose={() => setExporting(false)}
        />
      )}
    </AgencyLayout>
  );
}
