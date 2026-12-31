import { useMemo, useRef, useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  IconDownload,
  IconPlus,
  Notice,
  PaperWriter,
  leftBraces,
  moduleText,
  paperFieldName,
  paperFields,
  t,
  type PaperHandle,
} from '../../../../web/ui-kit';
import { Conflict } from '../Conflict';
import { KeepDialog } from '../Keeping';
import { CARD, H2, LINK, MUTED } from '../look';
import { inTurn } from '../queue';
import { CompleteDrawer } from './CompleteDrawer';
import { FieldsDrawer, FieldsPanel } from './FieldsPanel';
import { PasteDrawer } from './PasteDrawer';
import { Sheets } from './Sheets';
import { SignersDrawer } from './SignersDrawer';
import { ModelsDrawer, Starts } from './Starts';
import { VersionsDrawer } from './VersionsDrawer';
import { WayButtons, type Way } from './WayButtons';
import { lacking, type PaperPage, type PaperSigners, type Side } from './paper';
import { useUnsaved } from './useUnsaved';

interface PaperTabProps {
  /** Of the record. */
  address: string;
  page: PaperPage;
  /** What a template takes from the record, for whoever may keep it as one. */
  keeping?: string;
  /** What goes above the text, such as who signs it. dirty says that nobody saved what is on the page. */
  above?: (dirty: boolean) => ReactNode;
}

/** The text of a record that becomes a document, such as a contract. */
export function PaperTab({ address, page, keeping, above }: PaperTabProps) {
  const [way, setWay] = useState<Way>(page.edits ? 'write' : 'preview');
  const [open, setOpen] = useState<'' | 'signers' | 'complete' | 'paste' | 'models' | 'versions' | 'keep' | 'fields'>(
    '',
  );
  // What the editor started with. Round makes another editor, with another text.
  const [base, setBase] = useState({ revision: page.revision, body: page.body, round: 0 });
  const [draft, setDraft] = useState<string>();
  const [blank, setBlank] = useState(false);
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  // The text that was refused, because somebody else saved another one meanwhile.
  const [refused, setRefused] = useState<string>();
  const editor = useRef<PaperHandle>(null);
  // The saved text as the editor writes it, or undefined while it is not of the editor.
  const saved = useRef<string>(undefined);
  const home = `${address}/paper`;
  const dirty = draft !== undefined;
  const question = useUnsaved(dirty);
  if (!dirty && !busy && page.revision !== base.revision) {
    setBase({ revision: page.revision, body: page.body, round: base.round + 1 });
  }

  const now = draft ?? base.body;
  const { fields } = page;
  const { missing, unused } = useMemo(() => lacking(fields, paperFields(now)), [fields, now]);
  const braces = useMemo(() => leftBraces(now), [now]);
  const letter = useMemo(() => ({ ...page, body: now }), [page, now]);
  const count = missing.length + unused.length;

  /** Starts to write something else, which nobody saved yet. */
  const write = (html: string) => {
    setBase({ ...base, body: html, round: base.round + 1 });
    saved.current = undefined;
    setDraft(html);
    setBlank(false);
    setWay('write');
    setOpen('');
  };
  const save = (html: string, { insist = false, another = false } = {}) => {
    setBusy(true);
    inTurn((done) =>
      router.put(
        home,
        { text: html, seen: insist ? null : base.revision },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: ({ props }) => {
            const { revision, body } = (props as unknown as { text: PaperPage }).text;
            // The editor already has what the person wrote, so it keeps the cursor.
            setBase({ revision, body, round: base.round + (another ? 1 : 0) });
            saved.current = html;
            setDraft(undefined);
            setRefused(undefined);
            setErrors({});
            setBlank(false);
            setOpen('');
          },
          onError: (wrong) => {
            setErrors(wrong);
            setRefused(wrong.conflict ? html : undefined);
            setOpen('');
          },
          onFinish: () => {
            setBusy(false);
            done();
          },
        },
      ),
    );
  };
  const drop = () => {
    setBase({ revision: page.revision, body: page.body, round: base.round + 1 });
    setDraft(undefined);
    setRefused(undefined);
    setErrors({});
  };

  const drawers = (
    <>
      {question}
      {open === 'signers' && (
        <SignersDrawer
          address={address}
          signers={page.signers}
          client={page.client}
          manages={page.manages}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'complete' && (
        <CompleteDrawer
          address={address}
          page={page}
          missing={missing}
          onSigners={() => setOpen('signers')}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'paste' && <PasteDrawer letter={page} replaces={!!now} onUse={write} onClose={() => setOpen('')} />}
      {open === 'models' && (
        <ModelsDrawer
          address={home}
          busy={busy}
          onModel={(model) => save(model.text, { another: true })}
          onPaste={() => setOpen('paste')}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'versions' && (
        <VersionsDrawer
          address={home}
          fields={fields}
          onUse={page.edits ? (body) => save(body, { another: true }) : undefined}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'keep' && keeping && (
        <KeepDialog
          address={`${address}/actions/template_keep`}
          name={page.title}
          about={keeping}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'fields' && (
        <FieldsDrawer
          fields={fields}
          values
          onPick={(field) => {
            setOpen('');
            // The drawer gives the focus back first.
            requestAnimationFrame(() => editor.current?.insert(field));
          }}
          onClose={() => setOpen('')}
        />
      )}
    </>
  );
  const problem = (
    <>
      {page.locked && <p className={`text-start text-sm ${MUTED}`}>{moduleText(page.locked)}</p>}
      {errors.text && <Notice tone="danger">{errors.text}</Notice>}
    </>
  );
  const clash = refused !== undefined && (
    <Conflict text={errors.conflict} onInsist={() => save(refused, { insist: true, another: true })} onDrop={drop} />
  );

  if (!now && !dirty && !blank) {
    return (
      <div className="space-y-4">
        {above?.(false)}
        {problem}
        {page.edits ? (
          <Starts
            address={home}
            busy={busy}
            onModel={(model) => save(model.text, { another: true })}
            onPaste={() => setOpen('paste')}
            onBlank={() => setBlank(true)}
          />
        ) : (
          <p className={`${CARD} p-5 text-sm ${MUTED}`}>{t('core.paper.none')}</p>
        )}
        {base.revision > 0 && <Button onClick={() => setOpen('versions')}>{t('core.paper.versions')}</Button>}
        {clash}
        {drawers}
      </div>
    );
  }

  const writing = page.edits && way === 'write';
  // These work with the saved text.
  const first = dirty ? { disabled: true, title: t('core.paper.save_first') } : {};

  return (
    <div className="space-y-4 text-start">
      {above?.(dirty)}
      <div className="flex flex-wrap items-center gap-2">
        {page.edits && <WayButtons way={way} onChange={setWay} />}
        {dirty ? (
          <Button {...first} className="min-h-10">
            <IconDownload className="size-4" />
            {t('core.paper.pdf')}
          </Button>
        ) : (
          <a href={`${home}/pdf`} download className={`inline-flex min-h-10 items-center gap-2 ${LINK}`}>
            <IconDownload className="size-4" />
            {t('core.paper.pdf')}
          </a>
        )}
        {page.edits && (
          <Button variant="ghost" {...first} onClick={() => setOpen('models')}>
            {t('core.paper.swap')}
          </Button>
        )}
        {keeping && (
          <Button variant="ghost" {...first} onClick={() => setOpen('keep')}>
            {t('core.templates.keep')}
          </Button>
        )}
        {base.revision > 0 && (
          <Button variant="ghost" {...first} onClick={() => setOpen('versions')}>
            {t('core.paper.versions')}
          </Button>
        )}
      </div>
      {problem}
      {count > 0 && (
        <section
          aria-label={t('core.paper.lacks', { count })}
          className="space-y-2 rounded-md bg-[var(--status-warning-soft)] px-3 py-2.5 text-sm"
        >
          <p className="text-[var(--status-warning)]">{t('core.paper.lacks', { count })}</p>
          <ul className="space-y-1">
            {missing.map((field) => (
              <li key={field.name} className="font-medium break-words">
                {paperFieldName(field)}
              </li>
            ))}
            {unused.map((field) => (
              <li key={field.name} className="break-words">
                <span className="font-medium">{paperFieldName(field)}</span>
                <span className="block text-xs">
                  {moduleText(field.unused!)} {t('core.paper.take_out')}
                </span>
              </li>
            ))}
          </ul>
          {page.edits && missing.length > 0 && (
            <Button onClick={() => setOpen('complete')}>{t('core.paper.complete')}</Button>
          )}
        </section>
      )}
      {braces.length > 0 && page.edits && (
        <Notice tone="warning">
          {t('core.paper.left_braces', { count: braces.length, names: braces.join(', ') })}
        </Notice>
      )}
      <div
        className={`grid items-start gap-4 ${writing ? 'xl:grid-cols-[minmax(0,1fr)_19rem]' : 'lg:grid-cols-[minmax(0,1fr)_19rem]'}`}
      >
        <div className="min-w-0">
          {/* The editor stays while the person looks at the preview, with its history. */}
          {page.edits && (
            <div hidden={!writing}>
              <PaperWriter
                key={base.round}
                handle={editor}
                label={t('core.paper.text_of', { title: page.title })}
                value={base.body}
                fields={fields}
                numbers={page.look.numbers}
                clause={page.clause}
                extra={
                  <Button className="min-h-9 max-md:min-h-11 xl:hidden" onClick={() => setOpen('fields')}>
                    <IconPlus className="size-4" />
                    {t('core.paper.insert')}
                  </Button>
                }
                onStart={(html) => {
                  if (!dirty) saved.current = html;
                }}
                onChange={(html) => setDraft(html === saved.current ? undefined : html)}
              />
            </div>
          )}
          {!writing && <Sheets letter={letter} code={page.code} state={page.state} />}
          {dirty && (
            <div className="sticky bottom-0 z-10 flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-canvas)] py-3">
              <Button variant="primary" disabled={busy} onClick={() => save(now)}>
                {t('core.paper.save')}
              </Button>
              <Button variant="ghost" disabled={busy} onClick={drop}>
                {t('core.paper.discard')}
              </Button>
              <span role="status" className={`text-xs ${MUTED}`}>
                {t('core.settings.unsaved')}
              </span>
            </div>
          )}
        </div>
        <div
          className={`min-w-0 space-y-4 ${writing ? 'max-xl:order-first' : 'max-lg:order-first'} xl:sticky xl:top-19 xl:flex xl:max-h-[calc(100dvh-6rem)] xl:flex-col`}
        >
          <SignersCard signers={page.signers} onChange={page.edits ? () => setOpen('signers') : undefined} />
          {writing && <FieldsPanel fields={fields} values onPick={(field) => editor.current?.insert(field)} />}
        </div>
      </div>
      {clash}
      {drawers}
    </div>
  );
}

function SignersCard({ signers, onChange }: { signers: PaperSigners; onChange?: () => void }) {
  const said = (side: Side, none: string) =>
    signers[side].length > 0
      ? signers[side].map((one, at) => (
          <bdi key={at} className="block break-words">
            {[one.name, one.job].filter(Boolean).join(', ')}
          </bdi>
        ))
      : none;

  return (
    <section className={`${CARD} shrink-0 p-5`}>
      <div className="flex items-center justify-between gap-2">
        <h2 className={H2}>{t('core.paper.signers')}</h2>
        {onChange && (
          <button
            type="button"
            onClick={onChange}
            className="min-h-8 rounded text-sm underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
          >
            {t('core.paper.change')}
          </button>
        )}
      </div>
      <dl className="mt-2 grid gap-3 text-sm sm:max-xl:grid-cols-3">
        {(
          [
            ['agency', t('core.paper.side_agency'), t('core.paper.nobody')],
            ['client', t('core.paper.side_client'), t('core.paper.nobody')],
            ['witness', t('core.paper.side_witness'), t('core.paper.no_witness')],
          ] as const
        ).map(([side, name, none]) => (
          <div key={side}>
            <dt className={`text-xs ${MUTED}`}>{name}</dt>
            <dd>{said(side, none)}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
