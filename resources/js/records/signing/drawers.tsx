import { useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Drawer,
  Notice,
  SelectField,
  TextAreaField,
  TextField,
  formatDate,
  formatList,
  moduleText,
  paperFieldName,
  t,
} from '../../../../web/ui-kit';
import { FormDrawer } from '../FormDrawer';
import { MUTED, PRIMARY_LINK } from '../look';
import { inTurn } from '../queue';
import { optionText } from '../types';
import { FileField, usePicked } from './FileField';
import { People } from './People';
import { lacks, roleOf, type Missing, type Person, type SigningPage, type Version } from './signing';

type Body = Parameters<typeof router.post>[1];

/** What a drawer sends: the page says whether it still is what the person saw. */
export function useSend(home: string, onDone: () => void) {
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  return {
    errors,
    busy,
    send: (path: string, body: Body, kept?: () => void) => {
      setBusy(true);
      inTurn((done) =>
        router.post(`${home}${path}`, body, {
          preserveScroll: true,
          preserveState: true,
          onSuccess: () => {
            kept?.();
            onDone();
          },
          onError: setErrors,
          onFinish: () => {
            setBusy(false);
            done();
          },
        }),
      );
    },
  };
}

export interface DrawerProps {
  /** Where the steps go. */
  home: string;
  page: SigningPage;
  onClose: () => void;
}

export const wrong = (errors: Record<string, string>) =>
  errors.signing && <Notice tone="danger">{errors.signing}</Notice>;

export function MissingList({ missing }: { missing: Missing }) {
  const { text, fields, agency, client, witness } = missing;

  return (
    <ul className="list-disc space-y-1 ps-5 text-sm">
      {text && <li>{t('core.signing.about_missing_text')}</li>}
      {fields.length > 0 && (
        <li>
          {t('core.signing.about_missing_fields', {
            count: fields.length,
            names: formatList(fields.map(paperFieldName)),
          })}
        </li>
      )}
      {agency && <li>{t('core.signing.about_missing_agency')}</li>}
      {client && <li>{t('core.signing.about_missing_client')}</li>}
      {witness && <li>{t('core.sign.missing_witness')}</li>}
    </ul>
  );
}

/** Closes the text: the system makes the PDF, and nothing in it changes anymore. */
export function PrepareDrawer({ home, page, textAt, onClose }: DrawerProps & { textAt: string }) {
  const [until, setUntil] = useState('');
  const { errors, busy, send } = useSend(home, onClose);

  if (page.missing && lacks(page.missing)) {
    return (
      <Drawer
        title={t('core.signing.prepare')}
        onClose={onClose}
        footer={
          <>
            <Link href={textAt} className={PRIMARY_LINK}>
              {t('core.signing.resolve')}
            </Link>
            <Button variant="ghost" onClick={onClose}>
              {t('core.records.close')}
            </Button>
          </>
        }
      >
        <p className="text-sm">{t('core.signing.lacks_first')}</p>
        <MissingList missing={page.missing} />
      </Drawer>
    );
  }

  return (
    <FormDrawer
      title={t('core.signing.prepare')}
      submitLabel={t('core.signing.prepare_run')}
      processing={busy}
      dirty={until !== ''}
      onSubmit={() => send('', { until, stamp: page.stamp ?? '' })}
      onClose={onClose}
    >
      {wrong(errors)}
      <p className="text-sm">{t('core.signing.freezes')}</p>
      <p className="text-sm">{t('core.signing.freezes_first')}</p>
      {page.unsaid?.map((key) => (
        <Notice key={key} tone="warning">
          {moduleText(key)}
        </Notice>
      ))}
      <section className="space-y-1">
        <h3 className="text-sm font-medium">{t('core.signing.signers')}</h3>
        <People people={page.people} />
        <p className={`text-xs ${MUTED}`}>{t('core.signing.signers_fixed')}</p>
      </section>
      <TextField
        type="date"
        label={t('core.signing.until')}
        hint={t('core.signing.until_help')}
        min={page.today}
        value={until}
        error={errors.until}
        onChange={(event) => setUntil(event.target.value)}
      />
    </FormDrawer>
  );
}

const waiting = (now: Version) => now.people.map((person, at) => ({ person, at })).filter(({ person }) => !person.on);

/** Keeps what people signed outside: the team says it, and the system does not check it. */
export function SignDrawer({ home, page, now, onClose }: DrawerProps & { now: Version }) {
  const [people, setPeople] = useState<number[]>([]);
  const [on, setOn] = useState(page.today);
  const [place, setPlace] = useState(page.places[0]?.value ?? '');
  const picked = usePicked(page.tray);
  const { errors, busy, send } = useSend(home, onClose);

  return (
    <FormDrawer
      title={t('core.signing.register')}
      submitLabel={t('core.signing.register_run')}
      processing={busy}
      blocked={picked.busy}
      dirty={people.length > 0 || !!picked.file}
      onSubmit={() =>
        send('/signatures', { people, on, place, file: picked.file?.id ?? '', seen: page.seen }, picked.keep)
      }
      onClose={onClose}
    >
      {wrong(errors)}
      <p className={`text-sm ${MUTED}`}>{t('core.signing.register_about')}</p>
      {now.count === 0 && <Notice tone="warning">{t('core.signing.register_first')}</Notice>}
      <fieldset className="space-y-2" aria-invalid={errors.people ? true : undefined}>
        <legend className="mb-2 text-sm font-medium">{t('core.signing.who')}</legend>
        {waiting(now).map(({ person, at }) => (
          <label key={at} className="flex min-h-8 items-start gap-3 text-start text-sm">
            <input
              type="checkbox"
              checked={people.includes(at)}
              onChange={() => setPeople(people.includes(at) ? people.filter((one) => one !== at) : [...people, at])}
              className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
            />
            <Name person={person} />
          </label>
        ))}
        {errors.people && (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {errors.people}
          </p>
        )}
      </fieldset>
      <div className="grid gap-5 sm:grid-cols-2">
        <TextField
          type="date"
          label={t('core.signing.on')}
          min={now.madeOn}
          max={page.today}
          value={on}
          error={errors.on}
          onChange={(event) => setOn(event.target.value)}
        />
        <SelectField
          label={t('core.signing.place')}
          value={place}
          error={errors.place}
          onChange={(event) => setPlace(event.target.value)}
        >
          {page.places.map((one) => (
            <option key={one.value} value={one.value}>
              {optionText(one)}
            </option>
          ))}
        </SelectField>
      </div>
      <FileField tray={page.tray} picked={picked} hint={t('core.signing.file_help')} error={errors.file} />
    </FormDrawer>
  );
}

const Name = ({ person }: { person: Person }) => (
  <span className="min-w-0 break-words">
    <bdi className="block">{person.name}</bdi>
    <span className={`block text-xs ${MUTED}`}>{roleOf(person)}</span>
  </span>
);

interface WhyProps {
  home: string;
  path: string;
  body: Record<string, string | number | number[]>;
  title: string;
  run: string;
  label: string;
  /** What is said below the reason, when it is not that it stays here. */
  hint?: string;
  onClose: () => void;
  children?: ReactNode;
}

/** A step that needs a reason. */
export function WhyDrawer({ home, path, body, title, run, label, hint, onClose, children }: WhyProps) {
  const [why, setWhy] = useState('');
  const { errors, busy, send } = useSend(home, onClose);

  return (
    <FormDrawer
      title={title}
      submitLabel={run}
      processing={busy}
      dirty={why !== ''}
      onSubmit={() => send(path, { ...body, why })}
      onClose={onClose}
    >
      {wrong(errors)}
      {children}
      <TextAreaField
        label={label}
        hint={hint ?? t('core.signing.why_help')}
        rows={3}
        maxLength={1000}
        value={why}
        error={errors.why}
        onChange={(event) => setWhy(event.target.value)}
      />
    </FormDrawer>
  );
}

export function RefuseDrawer({ home, page, now, onClose }: DrawerProps & { now: Version }) {
  const left = waiting(now);
  const [who, setWho] = useState(() => (left.find(({ person }) => person.side === 'client') ?? left[0])?.at ?? 0);

  return (
    <WhyDrawer
      home={home}
      path="/refusals"
      body={{ people: [who], seen: page.seen }}
      title={t('core.signing.refuse')}
      run={t('core.signing.refuse')}
      label={t('core.signing.refuse_why')}
      onClose={onClose}
    >
      <p className={`text-sm ${MUTED}`}>{t('core.signing.refuse_about')}</p>
      {now.count > 0 && <Notice tone="warning">{t('core.signing.refuse_end')}</Notice>}
      <SelectField
        label={t('core.signing.refuse_who')}
        value={String(who)}
        onChange={(event) => setWho(Number(event.target.value))}
      >
        {left.map(({ person, at }) => (
          <option key={at} value={at}>
            {person.name}
          </option>
        ))}
      </SelectField>
    </WhyDrawer>
  );
}

export function ReopenDrawer({ home, page, now, onClose }: DrawerProps & { now: Version }) {
  return (
    <WhyDrawer
      home={home}
      path="/draft"
      body={{ seen: page.seen }}
      title={t('core.signing.reopen')}
      run={t('core.signing.reopen')}
      label={t('core.signing.reopen_why')}
      onClose={onClose}
    >
      <p className="text-sm">{t('core.signing.reopen_about', { number: now.number })}</p>
    </WhyDrawer>
  );
}

export function VoidDrawer({ home, page, person, onClose }: DrawerProps & { person: Person }) {
  return (
    <WhyDrawer
      home={home}
      path="/voids"
      body={{ event: person.event ?? '', seen: page.seen }}
      title={t('core.signing.void_title')}
      run={t('core.signing.void')}
      label={t('core.signing.void_why')}
      onClose={onClose}
    >
      <p className="text-sm">{t('core.signing.void_about', { name: person.name })}</p>
      {page.state === 'complete' && <Notice tone="warning">{t('core.signing.void_done')}</Notice>}
    </WhyDrawer>
  );
}

export function FileDrawer({ home, page, onClose }: DrawerProps) {
  const picked = usePicked(page.tray);
  const { errors, busy, send } = useSend(home, onClose);

  return (
    <FormDrawer
      title={t('core.signing.file_send')}
      submitLabel={t('core.signing.file_keep')}
      processing={busy}
      blocked={!picked.file?.id}
      dirty={!!picked.file}
      onSubmit={() => send('/files', { file: picked.file?.id ?? '', seen: page.seen }, picked.keep)}
      onClose={onClose}
    >
      {wrong(errors)}
      <FileField tray={page.tray} picked={picked} hint={t('core.signing.file_only')} error={errors.file} />
    </FormDrawer>
  );
}

export const untilText = (now: Version) =>
  now.until && t(now.late ? 'core.signing.late' : 'core.signing.waiting_until', { date: formatDate(now.until) });
