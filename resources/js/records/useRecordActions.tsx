import { useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, TextField, moduleText, t } from '../../../web/ui-kit';
import { Conflict } from './Conflict';
import { inTurn } from './queue';
import type { Kind, Row, Status } from './types';

type Subject = Pick<Row, 'id' | 'title' | 'code' | 'status' | 'pending'>;

export interface RecordActions {
  setStatus: (record: Subject, status: Status) => void;
  copy: (record: Subject) => void;
  remove: (record: Subject) => void;
  /** Render it once: these actions may ask something first. */
  dialog: ReactNode;
}

const STAY = { preserveScroll: true, preserveState: true };

/** What a person does to a record, in a list and on its own page. */
export function useRecordActions({ path, texts, copiesAtOnce, deletion }: Kind): RecordActions {
  const [finishing, setFinishing] = useState<{ record: Subject; status: Status }>();
  const [removing, setRemoving] = useState<Subject>();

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
      if (status.final && record.pending) setFinishing({ record, status });
      else change(record, status);
    },
    copy: (record) =>
      copiesAtOnce
        ? inTurn((done) => router.post(`${path}/${record.id}/copy`, {}, { ...STAY, onFinish: done }))
        : router.visit(`${path}/${record.id}/copy`),
    remove: setRemoving,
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
        {conflict && (
          <Conflict
            text={conflict.text}
            onInsist={() => change(conflict.record, conflict.status, true)}
            onDrop={() => setConflict(undefined)}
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
              data: typed ? { values: { code: [code] } } : {},
              onSuccess: onClose,
              onError: (errors) => setError(errors.code),
              onFinish: () => {
                setBusy(false);
                done();
              },
            }),
          );
        }}
      >
        <p className="text-sm">{moduleText(`${texts}delete_help`)}</p>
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
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.records.keep')}
          </Button>
          <Button type="submit" variant="danger" disabled={!matches || busy}>
            {moduleText(`${texts}delete`)}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
