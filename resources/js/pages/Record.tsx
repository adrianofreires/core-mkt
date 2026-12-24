import { useState, type FormEvent } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  CheckboxField,
  Drawer,
  IconCopy,
  IconDownload,
  Menu,
  Notice,
  SelectField,
  TabLinks,
  TextAreaField,
  TextField,
  formatDateTime,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { RecordCell, optionText, type Cell, type Option, type RecordsProps } from '../components/RecordCell';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

interface Person {
  id: string;
  name: string;
  /** The role in the agency. */
  role_name?: string;
}

interface Entry {
  id: string;
  title?: string;
  text?: string;
  person?: string;
  label?: string;
  values?: Record<string, string>;
  at: string;
}

interface Panel {
  kind: 'text' | 'people' | 'notes' | 'events';
  label: string;
  hint?: string;
  empty?: string;
  text?: string;
  people?: (Person & { role?: string })[];
  candidates?: Person[];
  entries?: Entry[];
  /** Actions of the record, absent for whoever may not run them. */
  add?: string;
  remove?: string;
}

interface RecordProps extends RecordsProps {
  id: string;
  record: {
    title: string;
    code?: string;
    status?: string;
    tabs: { name: string; label: string; count?: number }[];
    tab: string;
    facts?: { label: string; cell: Cell }[];
    panels: Panel[] | null;
  };
  exports: Option[] | null;
}

interface PanelProps {
  panel: Panel;
  /** The address of the actions of the record. */
  actions: string;
}

const CARD = 'rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] text-start';
const MUTED = 'text-[var(--text-secondary)]';
const PANELS = { text: TextPanel, people: PeoplePanel, notes: NotesPanel, events: EventsPanel };

/** One record of a module. The module chooses the tabs, the facts, and the panels. */
export default function RecordPage({ path, texts, statuses, canWrite, id, record, exports }: RecordProps) {
  const { status } = usePage<SharedProps>().props;
  const [exporting, setExporting] = useState(false);
  const address = `${path}/${id}`;
  const facts = record.facts ?? [];

  const more = [
    ...(canWrite
      ? [
          {
            id: 'copy',
            label: moduleText(`${texts}copy`),
            icon: <IconCopy />,
            onSelect: () => router.visit(`${address}/copy`),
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
  ];
  const panels = (record.panels ?? []).map((panel) => {
    const Panel = PANELS[panel.kind];

    return <Panel key={`${record.tab}-${panel.label}`} panel={panel} actions={`${address}/actions`} />;
  });

  return (
    <AgencyLayout
      title={record.title}
      subtitle={record.code}
      actions={
        <>
          {canWrite && (
            <Link
              href={`${address}/edit`}
              className="rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]"
            >
              {t('core.records.edit')}
            </Link>
          )}
          {more.length > 0 && <Menu label={t('core.records.more')} choices={more} />}
        </>
      }
    >
      <div className="space-y-4">
        <Link href={path} className={`inline-block text-sm underline ${MUTED}`}>
          {moduleText(`${texts}back`)}
        </Link>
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
        {status && <Notice tone="positive">{status}</Notice>}

        {facts.length === 0 ? (
          panels
        ) : (
          <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_300px]">
            <aside className={`${CARD} space-y-4 p-5 lg:order-2`}>
              {statuses && canWrite && (
                <SelectField
                  label={t('core.records.status')}
                  value={record.status}
                  onChange={(event) =>
                    router.put(`${address}/status`, { status: event.target.value }, { preserveScroll: true })
                  }
                >
                  {statuses.map((option) => (
                    <option key={option.value} value={option.value}>
                      {moduleText(option.label)}
                    </option>
                  ))}
                </SelectField>
              )}
              <dl className="space-y-3 text-sm">
                {statuses && !canWrite && record.status && (
                  <div className="space-y-1">
                    <dt className={`text-xs ${MUTED}`}>{t('core.records.status')}</dt>
                    <dd>
                      <RecordCell cell={{ kind: 'status', text: record.status }} statuses={statuses} />
                    </dd>
                  </div>
                )}
                {facts.map((fact) => (
                  <div key={fact.label} className="space-y-1">
                    <dt className={`text-xs ${MUTED}`}>{moduleText(fact.label)}</dt>
                    <dd>
                      <RecordCell cell={fact.cell} statuses={statuses ?? []} />
                    </dd>
                  </div>
                ))}
              </dl>
            </aside>
            <div className="min-w-0 space-y-4">{panels}</div>
          </div>
        )}
      </div>
      {exporting && (
        <Export address={address} title={record.title} parts={exports ?? []} onClose={() => setExporting(false)} />
      )}
    </AgencyLayout>
  );
}

function TextPanel({ panel }: PanelProps) {
  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <h2 className="text-[15px] font-semibold">{moduleText(panel.label)}</h2>
      {panel.text ? (
        <p dir="auto" className="max-w-[70ch] text-sm leading-relaxed break-words whitespace-pre-line">
          {panel.text}
        </p>
      ) : (
        <p className={`text-sm ${MUTED}`}>{moduleText(panel.empty ?? '')}</p>
      )}
    </section>
  );
}

function PeoplePanel({ panel, actions }: PanelProps) {
  const { errors } = usePage().props;
  const [person, setPerson] = useState('');
  const run = (action: string, value: string) =>
    router.post(
      `${actions}/${action}`,
      { values: { person: [value] } },
      { preserveScroll: true, onSuccess: () => setPerson('') },
    );

  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <h2 className="text-[15px] font-semibold">{moduleText(panel.label)}</h2>
      {errors.person && <Notice tone="danger">{errors.person}</Notice>}
      <ul className="divide-y divide-[var(--border-subtle)]">
        {panel.people?.map((member) => (
          <li key={member.id} className="flex min-h-12 items-center gap-3 py-2 text-sm">
            <Avatar name={member.name} />
            <bdi className="min-w-0 flex-1 font-medium break-words">{member.name}</bdi>
            {member.role ? (
              <span className={`px-3 text-xs ${MUTED}`}>{moduleText(member.role)}</span>
            ) : (
              panel.remove && (
                <Button
                  variant="ghost"
                  aria-label={t('core.records.remove_person_named', { name: member.name })}
                  onClick={() => run(panel.remove!, member.id)}
                >
                  {t('core.records.remove_person')}
                </Button>
              )
            )}
          </li>
        ))}
      </ul>
      {panel.add && panel.candidates && panel.candidates.length > 0 && (
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (person) run(panel.add!, person);
          }}
        >
          <div className="min-w-0 flex-1 basis-52 sm:max-w-xs">
            <SelectField
              label={t('core.records.add_person')}
              value={person}
              onChange={(event) => setPerson(event.target.value)}
            >
              <option value="">{t('core.records.choose')}</option>
              {panel.candidates.map((candidate) => (
                <option key={candidate.id} value={candidate.id}>
                  {candidate.role_name ? `${candidate.name} (${candidate.role_name})` : candidate.name}
                </option>
              ))}
            </SelectField>
          </div>
          <Button type="submit" disabled={!person}>
            {t('core.records.add_person_action')}
          </Button>
        </form>
      )}
      {panel.hint && <p className={`text-xs ${MUTED}`}>{moduleText(panel.hint)}</p>}
    </section>
  );
}

function NotesPanel({ panel, actions }: PanelProps) {
  const { user } = usePage<SharedProps>().props;
  const [open, setOpen] = useState<Entry | null>(null);
  const entries = panel.entries ?? [];

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className={`text-sm ${MUTED}`}>{panel.hint && moduleText(panel.hint)}</p>
        {panel.add && <Button onClick={() => setOpen({ id: '', at: '' })}>{t('core.records.note_new')}</Button>}
      </div>
      {entries.length === 0 ? (
        <p className={`${CARD} px-5 py-12 text-sm ${MUTED}`}>{moduleText(panel.empty ?? '')}</p>
      ) : (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {entries.map((entry) => (
            <li key={entry.id} className="relative space-y-1 px-5 py-4 hover:bg-[var(--surface-subtle)]">
              <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                <button
                  type="button"
                  onClick={() => setOpen(entry)}
                  className="min-w-0 text-start text-sm font-medium break-words after:absolute after:inset-0"
                >
                  <bdi>{entry.title}</bdi>
                </button>
                <span className={`text-xs whitespace-nowrap tabular-nums ${MUTED}`}>
                  {formatDateTime(entry.at, user.timeZone)}
                </span>
              </div>
              <p dir="auto" className="max-w-[70ch] text-sm break-words whitespace-pre-line">
                {entry.text}
              </p>
            </li>
          ))}
        </ul>
      )}
      {open && <NoteDrawer note={open} panel={panel} actions={actions} onClose={() => setOpen(null)} />}
    </>
  );
}

function NoteDrawer({ note, panel, actions, onClose }: PanelProps & { note: Entry; onClose: () => void }) {
  const [removing, setRemoving] = useState(false);
  const form = useForm({ title: note.title ?? '', text: note.text ?? '' });
  const send = (action: string) => {
    form.transform(({ title, text }) => ({ values: { id: [note.id], title: [title], text: [text] } }));
    form.post(`${actions}/${action}`, { preserveScroll: true, onSuccess: onClose });
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    send(panel.add!);
  };

  return (
    <Drawer
      title={t('core.records.note_edit')}
      onClose={onClose}
      footer={
        removing ? (
          <>
            <span className="text-sm">{t('core.records.note_delete_question')}</span>
            <Button variant="danger" disabled={form.processing} onClick={() => send(panel.remove!)}>
              {t('core.records.note_delete')}
            </Button>
            <Button variant="ghost" onClick={() => setRemoving(false)}>
              {t('core.records.note_keep')}
            </Button>
          </>
        ) : (
          <>
            <Button type="submit" form="note" variant="primary" disabled={form.processing}>
              {t('core.records.note_save')}
            </Button>
            <Button variant="ghost" onClick={onClose}>
              {t('core.form.cancel')}
            </Button>
            {note.id && panel.remove && (
              <Button variant="ghost" className="ms-auto" onClick={() => setRemoving(true)}>
                {t('core.records.note_delete')}
              </Button>
            )}
          </>
        )
      }
    >
      <form id="note" noValidate onSubmit={submit} className="space-y-5">
        <TextField
          label={t('core.records.note_title')}
          required
          maxLength={160}
          autoComplete="off"
          value={form.data.title}
          error={form.errors.title}
          onChange={(event) => form.setData('title', event.target.value)}
        />
        <TextAreaField
          label={t('core.records.note_text')}
          rows={12}
          value={form.data.text}
          error={form.errors.text}
          onChange={(event) => form.setData('text', event.target.value)}
        />
      </form>
    </Drawer>
  );
}

function EventsPanel({ panel }: PanelProps) {
  const { user } = usePage<SharedProps>().props;

  return (
    <>
      <ol className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
        {panel.entries?.map((entry) => (
          <li key={entry.id} className="flex items-center gap-3 px-5 py-3 text-sm">
            <Avatar name={entry.person ?? ''} />
            <span className="min-w-0 flex-1 break-words">
              <bdi className="font-medium">{entry.person}</bdi> {moduleText(entry.label ?? '', entry.values)}
            </span>
            <span className={`text-xs tabular-nums sm:whitespace-nowrap ${MUTED}`}>
              {formatDateTime(entry.at, user.timeZone)}
            </span>
          </li>
        ))}
      </ol>
      {panel.hint && <p className={`text-xs ${MUTED}`}>{moduleText(panel.hint)}</p>}
    </>
  );
}

function Export({
  address,
  title,
  parts,
  onClose,
}: {
  address: string;
  title: string;
  parts: Option[];
  onClose: () => void;
}) {
  const [chosen, setChosen] = useState(parts.map((part) => part.value));

  return (
    <Drawer
      title={t('core.records.export')}
      onClose={onClose}
      footer={
        <>
          <Button type="submit" form="export" variant="primary" disabled={chosen.length === 0}>
            {t('core.records.export_action')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.records.close')}
          </Button>
        </>
      }
    >
      {/* The browser itself sends this form, because the answer is a file. */}
      <form id="export" action={`${address}/export`} className="space-y-5 text-sm">
        <p className="break-words">
          <bdi>{title}</bdi>
        </p>
        <SelectField label={t('core.records.export_format')} name="format" defaultValue="csv">
          <option value="csv">{t('core.records.export_csv')}</option>
          <option value="json">{t('core.records.export_json')}</option>
        </SelectField>
        <fieldset className="space-y-3">
          <legend className="mb-3 font-medium">{t('core.records.export_parts')}</legend>
          {parts.map((part) => (
            <CheckboxField
              key={part.value}
              label={optionText(part)}
              name="parts"
              value={part.value}
              checked={chosen.includes(part.value)}
              onChange={(event) =>
                setChosen(
                  event.target.checked ? [...chosen, part.value] : chosen.filter((value) => value !== part.value),
                )
              }
            />
          ))}
        </fieldset>
        {chosen.length > 1 && <p className={`text-xs ${MUTED}`}>{t('core.records.export_zip_help')}</p>}
      </form>
    </Drawer>
  );
}
