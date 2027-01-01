import { useRef, useState, type FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  IconArrow,
  IconClock,
  IconButton,
  IconLink,
  IconX,
  Notice,
  ProgressBar,
  RichField,
  RichText,
  SelectField,
  TextField,
  formatDateTime,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { Checklists } from './Checklists';
import { apply, type Change, type Checklist } from './checklists';
import { FormDrawer } from './FormDrawer';
import { CARD, H2, INPUT, MUTED, WEB } from './look';
import { PartsPanel } from './PartsPanel';
import { ChecklistDialog, KeepDialog } from './Keeping';
import { inTurn } from './queue';
import { RecordCell, TONES } from './RecordCell';
import { AskPanel, OutlookPanel } from './asks/AskPanel';
import type { Turn } from './asks/asks';
import type { Entry, Kind, Panel } from './types';
import { TablePanel } from './TablePanel';
import type { RecordActions } from './useRecordActions';

export interface PanelProps {
  panel: Panel;
  /** The address of the actions of the record. */
  actions: string;
  kind: Kind;
  /** What a person does to any record of the kind. */
  own: RecordActions;
  /** The title of the record. */
  whole: string;
  /** Starts one of the larger changes to the record. */
  start: (turn: Turn) => void;
  /** It shares the page with others, so it needs a title of its own. */
  titled: boolean;
}

const RECENT = 8;

export function RecordPanel(props: PanelProps) {
  const Panel = PANELS[props.panel.kind];

  return <Panel {...props} />;
}

const PANELS = {
  text: TextPanel,
  people: PeoplePanel,
  notes: NotesPanel,
  events: EventsPanel,
  numbers: NumbersPanel,
  checklists: ChecklistsPanel,
  links: LinksPanel,
  table: TablePanel,
  ask: AskPanel,
  outlook: OutlookPanel,
  copy: CopyPanel,
  parts: ({ panel, ...props }: PanelProps) =>
    panel.parts ? <PartsPanel {...props} panel={{ ...panel, parts: panel.parts }} /> : null,
};

function TextPanel({ panel }: PanelProps) {
  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <h2 className={H2}>{moduleText(panel.label)}</h2>
      {panel.text ? (
        <RichText html={panel.text} />
      ) : (
        <p className={`text-sm ${MUTED}`}>{moduleText(panel.empty ?? '')}</p>
      )}
    </section>
  );
}

/** A text for the person to send on their own. */
function CopyPanel({ panel }: PanelProps) {
  const area = useRef<HTMLTextAreaElement>(null);
  const [said, setSaid] = useState('');
  const text = panel.text ?? '';
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setSaid(t('core.records.copied'));
    } catch {
      area.current?.select(); // The browser does not let the page write there.
      setSaid(t('core.records.copy_yourself'));
    }
  };

  return (
    <details className={`${CARD} p-5 text-sm`}>
      <summary className={`${H2} cursor-pointer`}>{moduleText(panel.label)}</summary>
      <div className="mt-3 space-y-3">
        {panel.hint && <p className={MUTED}>{moduleText(panel.hint)}</p>}
        <textarea
          ref={area}
          readOnly
          dir="auto"
          aria-label={moduleText(panel.label)}
          value={text}
          rows={Math.min(text.split('\n').length + 2, 20)}
          className={`${INPUT} w-full resize-y`}
        />
        <div className="flex flex-wrap items-center gap-3">
          <Button onClick={copy}>{t('core.records.copy_text')}</Button>
          <p role="status" className={MUTED}>
            {said}
          </p>
        </div>
      </div>
    </details>
  );
}

function NumbersPanel({ panel }: PanelProps) {
  const total = panel.total ?? 0;
  const percent = total ? Math.floor(((panel.done ?? 0) / total) * 100) : 0;

  return (
    <section className={`${CARD} space-y-4 p-5`}>
      <div className="space-y-2">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className={H2}>{moduleText(panel.label)}</h2>
          <span className={`text-sm tabular-nums ${MUTED}`}>{t('core.records.percent_done', { percent })}</span>
        </div>
        <ProgressBar value={percent} />
      </div>
      <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        {panel.numbers?.map((number) => (
          <div key={number.label} className="flex flex-col-reverse gap-0.5">
            <dt className={`text-xs ${MUTED}`}>{moduleText(number.label)}</dt>
            <dd className={`text-xl font-semibold tabular-nums ${number.tone ? TONES[number.tone] : ''}`}>
              {formatNumber(number.value)}
            </dd>
          </div>
        ))}
      </dl>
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
      <h2 className={H2}>{moduleText(panel.label)}</h2>
      {errors.person && <Notice tone="danger">{errors.person}</Notice>}
      <ul className="divide-y divide-[var(--border-subtle)]">
        {panel.people?.map((member) => (
          <li key={member.id} className="flex min-h-12 items-center gap-3 py-2 text-sm">
            <Avatar name={member.name} team />
            <span className="min-w-0 flex-1 break-words">
              <bdi className="block font-medium">{member.name}</bdi>
              {member.role_name && <bdi className={`block text-xs ${MUTED}`}>{member.role_name}</bdi>}
            </span>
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

/** Shows each change at once, and drops it when the answer of the server has it. */
function ChecklistsPanel({ panel, actions, kind }: PanelProps) {
  const { user } = usePage<SharedProps>().props;
  const [ahead, setAhead] = useState<Change[]>([]);
  const [error, setError] = useState<string>();
  const [choosing, setChoosing] = useState(false);
  const [keeping, setKeeping] = useState<Checklist>();
  const templates = panel.templates ?? [];

  return (
    <>
      <Checklists
        shelf={{
          add: panel.add && templates.length > 0 ? () => setChoosing(true) : undefined,
          keep: panel.keeps ? setKeeping : undefined,
        }}
        lists={ahead.reduce((lists, change) => apply(lists, change, user.name), panel.checklists ?? [])}
        error={error}
        canEdit={!!panel.add}
        split={
          panel.splits
            ? {
                label: moduleText(`${kind.texts}part_from`),
                run: (item) =>
                  inTurn((done) =>
                    router.post(
                      `${actions}/part_from`,
                      { values: { item: [item] } },
                      {
                        preserveScroll: true,
                        preserveState: true,
                        onError: (errors) => setError(Object.values(errors)[0]),
                        onFinish: done,
                      },
                    ),
                  ),
              }
            : undefined
        }
        onChange={(change) => {
          setAhead((all) => [...all, change]);
          setError(undefined);
          inTurn((done) =>
            router.post(
              `${actions}/${panel.add}`,
              { values: { change: [JSON.stringify({ ...change, was: undefined, at: undefined })] } },
              {
                preserveScroll: true,
                preserveState: true,
                onError: (errors) => setError(Object.values(errors)[0]),
                onFinish: () => {
                  setAhead((all) => all.filter((one) => one !== change));
                  done();
                },
              },
            ),
          );
        }}
      />
      {choosing && <ChecklistDialog templates={templates} actions={actions} onClose={() => setChoosing(false)} />}
      {keeping && (
        <KeepDialog
          address={`${actions}/checklist_keep`}
          name={keeping.name === t('core.checklist.title') ? '' : keeping.name}
          about={t('core.templates.keep_checklist', { count: keeping.items?.length ?? 0 })}
          values={{ list: [keeping.id] }}
          onClose={() => setKeeping(undefined)}
        />
      )}
    </>
  );
}

function LinksPanel({ panel, actions }: PanelProps) {
  const [adding, setAdding] = useState(false);
  const form = useForm({ url: '', title: '' });
  const entries = panel.entries ?? [];

  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <h2 className={H2}>{moduleText(panel.label)}</h2>
      {entries.length > 0 && (
        <ul className="divide-y divide-[var(--border-subtle)] text-sm">
          {entries.map((entry) => (
            <li key={entry.id} className="flex min-h-11 items-center gap-3 py-1.5">
              <IconLink className={`size-4 shrink-0 ${MUTED}`} />
              <a
                href={entry.text}
                target="_blank"
                rel="noopener noreferrer"
                className="min-w-0 flex-1 underline-offset-4 hover:underline"
              >
                <bdi className="block font-medium break-words">{entry.title}</bdi>
                <span dir="ltr" className={`block truncate text-start text-xs ${MUTED}`}>
                  {entry.text?.replace(/^https?:\/\//, '')}
                </span>
              </a>
              {panel.remove && (
                <IconButton
                  label={t('core.records.remove_person_named', { name: entry.title ?? '' })}
                  onClick={() =>
                    inTurn((done) =>
                      router.post(
                        `${actions}/${panel.remove}`,
                        { values: { id: [entry.id] } },
                        { preserveScroll: true, preserveState: true, onFinish: done },
                      ),
                    )
                  }
                >
                  <IconX />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
      )}
      {panel.add && !adding && <Button onClick={() => setAdding(true)}>{t('core.records.link_new')}</Button>}
      {panel.add && adding && (
        <form
          noValidate
          className="space-y-3"
          onSubmit={(event: FormEvent) => {
            event.preventDefault();
            form.transform(({ url, title }) => ({ values: { url: [url], title: [title] } }));
            form.post(`${actions}/${panel.add}`, {
              preserveScroll: true,
              preserveState: true,
              onSuccess: () => {
                form.reset();
                setAdding(false);
              },
            });
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <TextField
              label={t('core.records.link_address')}
              autoFocus
              type="url"
              autoComplete="off"
              placeholder={WEB}
              value={form.data.url}
              error={form.errors.url}
              onChange={(event) => form.setData('url', event.target.value)}
            />
            <TextField
              label={t('core.records.link_title')}
              maxLength={160}
              autoComplete="off"
              value={form.data.title}
              error={form.errors.title}
              onChange={(event) => form.setData('title', event.target.value)}
            />
          </div>
          <div className="flex gap-2">
            <Button type="submit" disabled={form.processing || !form.data.url.trim()}>
              {t('core.form.add_tag')}
            </Button>
            <Button variant="ghost" onClick={() => setAdding(false)}>
              {t('core.form.cancel')}
            </Button>
          </div>
        </form>
      )}
    </section>
  );
}

function NotesPanel({ panel, actions, titled }: PanelProps) {
  const { user } = usePage<SharedProps>().props;
  const [open, setOpen] = useState<Entry>();
  const entries = panel.entries ?? [];

  return (
    <section className="space-y-4">
      <div className={titled ? `${CARD} space-y-3 p-5` : 'space-y-4'}>
        {titled && <h2 className={H2}>{moduleText(panel.label)}</h2>}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className={`text-sm ${MUTED}`}>{panel.hint && moduleText(panel.hint)}</p>
          {panel.add && <Button onClick={() => setOpen({ id: '', at: '' })}>{t('core.records.note_new')}</Button>}
        </div>
        {entries.length === 0 && !titled && (
          <p className={`${CARD} px-5 py-12 text-sm ${MUTED}`}>{moduleText(panel.empty ?? '')}</p>
        )}
        {entries.length > 0 && (
          <ul className={`divide-y divide-[var(--border-subtle)] ${titled ? '-mx-5' : CARD}`}>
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
                {entry.text && <RichText html={entry.text} />}
              </li>
            ))}
          </ul>
        )}
      </div>
      {open && <NoteDrawer note={open} panel={panel} actions={actions} onClose={() => setOpen(undefined)} />}
    </section>
  );
}

interface NoteDrawerProps {
  note: Entry;
  panel: Panel;
  actions: string;
  onClose: () => void;
}

function NoteDrawer({ note, panel, actions, onClose }: NoteDrawerProps) {
  const [removing, setRemoving] = useState(false);
  const form = useForm({ title: note.title ?? '', text: note.text ?? '' });
  const send = (action: string) => {
    form.transform(({ title, text }) => ({ values: { id: [note.id], title: [title], text: [text] } }));
    form.post(`${actions}/${action}`, { preserveScroll: true, preserveState: true, onSuccess: onClose });
  };

  return (
    <FormDrawer
      title={t('core.records.note_edit')}
      submitLabel={t('core.records.note_save')}
      processing={form.processing}
      dirty={form.isDirty}
      onSubmit={() => send(panel.add!)}
      onClose={onClose}
      extra={
        note.id &&
        panel.remove &&
        (removing ? (
          <span className="ms-auto flex flex-wrap items-center gap-2 text-sm">
            {t('core.records.note_delete_question')}
            <Button variant="danger" disabled={form.processing} onClick={() => send(panel.remove!)}>
              {t('core.records.note_delete')}
            </Button>
          </span>
        ) : (
          <Button variant="ghost" className="ms-auto" onClick={() => setRemoving(true)}>
            {t('core.records.note_delete')}
          </Button>
        ))
      }
    >
      <TextField
        label={t('core.records.note_title')}
        required
        maxLength={160}
        autoComplete="off"
        value={form.data.title}
        error={form.errors.title}
        onChange={(event) => form.setData('title', event.target.value)}
      />
      <RichField
        label={t('core.records.note_text')}
        value={form.data.text}
        error={form.errors.text}
        onChange={(html) => form.setData('text', html)}
      />
    </FormDrawer>
  );
}

function EventsPanel({ panel, kind, titled }: PanelProps) {
  const statuses = kind.statuses ?? [];
  const { user } = usePage<SharedProps>().props;
  const [all, setAll] = useState(!titled);
  const entries = panel.entries ?? [];

  return (
    <section className="space-y-3">
      <div className={CARD}>
        {titled && <h2 className={`px-5 pt-5 pb-2 ${H2}`}>{moduleText(panel.label)}</h2>}
        <ol className="divide-y divide-[var(--border-subtle)]">
          {entries.slice(0, all ? undefined : RECENT).map((entry) => (
            <li key={entry.id} className="flex items-start gap-3 px-5 py-3 text-sm">
              {entry.person ? (
                <Avatar name={entry.person} team />
              ) : (
                <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-[var(--border-subtle)] bg-[var(--surface-subtle)]">
                  <IconClock className="size-3.5 text-[var(--text-secondary)]" />
                </span>
              )}
              <span className="min-w-0 flex-1 space-y-1 pt-1 break-words">
                <span className="block">
                  <bdi className="font-medium">{entry.person || t('core.records.by_system')}</bdi>{' '}
                  {moduleText(entry.label ?? '', entry.values)}
                  {entry.title && <bdi className={`block text-xs ${MUTED}`}>{entry.title}</bdi>}
                </span>
                {entry.from && entry.to && (
                  <span className={`flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] ${MUTED}`}>
                    <RecordCell cell={entry.from} statuses={statuses} />
                    <IconArrow className="size-3.5 shrink-0 rtl:rotate-180" />
                    <span className="sr-only">{t('core.records.changed_to')}</span>
                    <RecordCell cell={entry.to} statuses={statuses} />
                  </span>
                )}
              </span>
              <span className={`pt-1 text-xs tabular-nums sm:whitespace-nowrap ${MUTED}`}>
                {formatDateTime(entry.at, user.timeZone)}
              </span>
            </li>
          ))}
        </ol>
        {!all && entries.length > RECENT && (
          <div className="border-t border-[var(--border-subtle)] px-3 py-2">
            <Button variant="ghost" onClick={() => setAll(true)}>
              {t('core.records.show_all')}
            </Button>
          </div>
        )}
      </div>
      {all && panel.hint && <p className={`text-xs ${MUTED}`}>{moduleText(panel.hint)}</p>}
    </section>
  );
}
