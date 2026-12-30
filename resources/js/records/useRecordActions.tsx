import { useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, TextAreaField, TextField, formatList, moduleText, t } from '../../../web/ui-kit';
import { clock } from '../hours/time';
import { Conflict } from './Conflict';
import { FinishDialog } from './FinishDialog';
import { openParts } from './parts';
import { inTurn } from './queue';
import type { Kind, Row, Status } from './types';

type Subject = Pick<Row, 'id' | 'title' | 'code' | 'status' | 'pending' | 'parts' | 'repeats' | 'time'>;

export interface RecordActions {
  setStatus: (record: Subject, status: Status) => void;
  copy: (record: Subject) => void;
  remove: (record: Subject) => void;
  /** Closes it as something that nobody will finish. */
  cancel: (record: Subject) => void;
  /** Render it once: these actions may ask something first. */
  dialog: ReactNode;
}

const STAY = { preserveScroll: true, preserveState: true };

/** Puts a record and its open parts in the last status. */
export const finishAll = (address: string) =>
  inTurn((done) =>
    router.post(`${address}/actions/finish_all`, { values: { parts: ['1'] } }, { ...STAY, onFinish: done }),
  );

/** What a person does to a record, in a list and on its own page. */
export function useRecordActions({ path, texts, statuses, copiesAtOnce, deletion }: Kind): RecordActions {
  const [finishing, setFinishing] = useState<{ record: Subject; status: Status }>();
  const [closing, setClosing] = useState<{ record: Subject; status: Status }>();
  const [removing, setRemoving] = useState<Subject>();
  const [cancelling, setCancelling] = useState<Subject>();

  const [conflict, setConflict] = useState<{ record: Subject; status: Status; text: string }>();

  const change = (record: Subject, status: Status, insist = false) => {
    setConflict(undefined);
    inTurn((done) =>
      router.put(
        `${path}/${record.id}/status`,
        { status: status.value, ...(!insist && { seen: record.status }) },
        {
          ...STAY,
          onError: ({ conflict: text }) => text && setConflict({ record, status, text }),
          onFinish: done,
        },
      ),
    );
  };

  return {
    setStatus: (record, status) => {
      if (record.status === status.value) return;
      if (status.final && openParts(record, statuses ?? []).length > 0) setClosing({ record, status });
      else if (status.final && record.pending) setFinishing({ record, status });
      else change(record, status);
    },
    copy: (record) =>
      copiesAtOnce
        ? inTurn((done) => router.post(`${path}/${record.id}/copy`, {}, { ...STAY, onFinish: done }))
        : router.visit(`${path}/${record.id}/copy`),
    remove: setRemoving,
    cancel: setCancelling,
    dialog: (
      <>
        {finishing && (
          <Dialog title={t('core.records.finish_question')} onClose={() => setFinishing(undefined)}>
            <p className="text-sm break-words">
              {t('core.records.finish_pending', {
                count: finishing.record.pending ?? 0,
                name: finishing.record.title,
              })}
            </p>
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="ghost" onClick={() => setFinishing(undefined)}>
                {t('core.records.go_back')}
              </Button>
              <Button
                variant="primary"
                onClick={() => {
                  setFinishing(undefined);
                  change(finishing.record, finishing.status);
                }}
              >
                {t('core.records.finish_anyway')}
              </Button>
            </div>
          </Dialog>
        )}
        {closing && (
          <FinishDialog
            record={closing.record}
            statuses={statuses ?? []}
            texts={texts}
            onClose={() => setClosing(undefined)}
            onOnly={() => {
              setClosing(undefined);
              change(closing.record, closing.status);
            }}
            onAll={() => {
              setClosing(undefined);
              finishAll(`${path}/${closing.record.id}`);
            }}
          />
        )}
        {conflict && (
          <Conflict
            text={conflict.text}
            onInsist={() => change(conflict.record, conflict.status, true)}
            onDrop={() => setConflict(undefined)}
          />
        )}
        {cancelling && (
          <CancelDialog
            record={cancelling}
            open={openParts(cancelling, statuses ?? []).length}
            address={`${path}/${cancelling.id}`}
            texts={texts}
            onClose={() => setCancelling(undefined)}
          />
        )}
        {removing && (
          <DeleteDialog
            record={removing}
            address={`${path}/${removing.id}`}
            texts={texts}
            typed={!!deletion?.typed}
            onClose={() => setRemoving(undefined)}
          />
        )}
      </>
    ),
  };
}

interface DeleteDialogProps {
  record: Subject;
  address: string;
  texts: string;
  typed: boolean;
  onClose: () => void;
}

function DeleteDialog({ record, address, texts, typed, onClose }: DeleteDialogProps) {
  const [code, setCode] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [ends, setEnds] = useState(false);
  const parts = record.parts ?? [];
  const others = [...new Set(parts.flatMap((part) => part.people ?? []))];
  const matches = !typed || code.trim().toLowerCase() === record.code?.toLowerCase();

  return (
    <Dialog title={moduleText(`${texts}delete_question`, { name: record.title })} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!matches || busy) return;
          setBusy(true);
          inTurn((done) =>
            router.delete(address, {
              ...STAY,
              data: {
                values: {
                  ...(typed && { code: [code] }),
                  ...(record.repeats && !ends && { skip: ['1'] }),
                },
              },
              onSuccess: onClose,
              onError: (errors) => setError(Object.values(errors)[0]),
              onFinish: () => {
                setBusy(false);
                done();
              },
            }),
          );
        }}
      >
        <p className="text-sm">
          {parts.length > 0 && (
            <>
              {moduleText(`${texts}delete_parts`, {
                count: parts.length,
                people: others.length,
                names: formatList(others),
              })}{' '}
            </>
          )}
          {moduleText(`${texts}delete_help`)}
        </p>
        {!!record.time?.spent && (
          <p className="text-sm font-medium">{t('core.hours.lost', { time: clock(record.time.spent) })}</p>
        )}
        {!typed && error && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {error}
          </p>
        )}
        {typed && (
          <TextField
            label={t('core.records.delete_type', { code: record.code ?? '' })}
            autoFocus
            autoComplete="off"
            value={code}
            error={error}
            onChange={(event) => {
              setCode(event.target.value);
              setError(undefined);
            }}
          />
        )}
        {record.repeats && (
          <Turns
            title={moduleText(`${texts}repeat_turns`)}
            one={moduleText(`${texts}repeat_skip`)}
            all={t('core.records.delete_all_turns')}
            ends={ends}
            onChange={setEnds}
          />
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.records.keep')}
          </Button>
          <Button type="submit" variant="danger" disabled={!matches || busy}>
            {parts.length > 0
              ? moduleText(`${texts}delete_many`, { count: parts.length + 1 })
              : moduleText(`${texts}delete`)}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface TurnsProps {
  title: string;
  one: string;
  all: string;
  ends: boolean;
  onChange: (ends: boolean) => void;
}

/** Whether something happens only to this turn of a repetition, or also stops it. */
function Turns({ title, one, all, ends, onChange }: TurnsProps) {
  return (
    <fieldset className="space-y-2">
      <legend className="mb-2 text-sm font-medium">{title}</legend>
      {[false, true].map((stops) => (
        <label key={String(stops)} className="flex items-center gap-2.5 text-sm max-md:min-h-10">
          <input
            type="radio"
            name="turns"
            checked={ends === stops}
            onChange={() => onChange(stops)}
            className="size-4 accent-[var(--accent-solid)]"
          />
          {stops ? all : one}
        </label>
      ))}
    </fieldset>
  );
}

interface CancelDialogProps {
  record: Subject;
  /** How many open parts close with it. */
  open: number;
  address: string;
  texts: string;
  onClose: () => void;
}

function CancelDialog({ record, open, address, texts, onClose }: CancelDialogProps) {
  const [why, setWhy] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [ends, setEnds] = useState(false);

  return (
    <Dialog title={moduleText(`${texts}cancel_question`, { name: record.title })} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (busy) return;
          setBusy(true);
          inTurn((done) =>
            router.post(
              `${address}/actions/cancel`,
              { values: { why: [why.trim()], ...(record.repeats && ends && { ends: ['1'] }) } },
              {
                ...STAY,
                onSuccess: onClose,
                onError: (errors) => setError(Object.values(errors)[0]),
                onFinish: () => {
                  setBusy(false);
                  done();
                },
              },
            ),
          );
        }}
      >
        <p className="text-sm">
          {open > 0 && <>{moduleText(`${texts}cancel_parts`, { count: open })} </>}
          {moduleText(`${texts}cancel_help`)}
        </p>
        <TextAreaField
          label={t('core.records.cancel_why')}
          rows={3}
          maxLength={500}
          autoFocus
          value={why}
          error={error}
          onChange={(event) => {
            setWhy(event.target.value);
            setError(undefined);
          }}
        />
        {record.repeats && (
          <Turns
            title={moduleText(`${texts}repeat_turns`)}
            one={moduleText(`${texts}cancel_turn`)}
            all={moduleText(`${texts}cancel_turns`)}
            ends={ends}
            onChange={setEnds}
          />
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.records.go_back')}
          </Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {moduleText(`${texts}cancel`)}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
