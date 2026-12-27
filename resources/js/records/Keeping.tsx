import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, TextField, moduleText, t } from '../../../web/ui-kit';
import { MUTED } from './look';
import { inTurn } from './queue';
import type { Said, Template } from './types';

const MAX_NAME = 80;

export const saidOf = (details: Said[] = []) => details.map(({ key, values }) => moduleText(key, values)).join(', ');

interface KeepDialogProps {
  address: string;
  name: string;
  /** What goes into the template. */
  about: string;
  /** Asks whether to keep who does each thing. */
  people?: boolean;
  values?: Record<string, string[]>;
  onClose: () => void;
}

/** Saves something as a template, with a name. */
export function KeepDialog({ address, name: first, about, people = false, values, onClose }: KeepDialogProps) {
  const [name, setName] = useState([...first].slice(0, MAX_NAME).join(''));
  const [keeps, setKeeps] = useState(true);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={t('core.templates.keep')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!name.trim() || busy) return;
          setBusy(true);
          inTurn((done) =>
            router.post(
              address,
              { values: { ...values, name: [name.trim()], people: people && keeps ? ['1'] : [] } },
              {
                preserveScroll: true,
                preserveState: true,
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
        <TextField
          label={t('core.templates.name')}
          autoFocus
          autoComplete="off"
          maxLength={MAX_NAME}
          value={name}
          error={error}
          onChange={(event) => {
            setName(event.target.value);
            setError(undefined);
          }}
        />
        <p className="text-sm">{about}</p>
        {people && (
          <CheckboxField
            label={t('core.templates.keep_people')}
            checked={keeps}
            onChange={(event) => setKeeps(event.target.checked)}
          />
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!name.trim() || busy}>
            {t('core.templates.keep_action')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface ChecklistDialogProps {
  templates: Template[];
  actions: string;
  onClose: () => void;
}

/** Adds a checklist from a template. */
export function ChecklistDialog({ templates, actions, onClose }: ChecklistDialogProps) {
  const [error, setError] = useState<string>();
  const add = (template: Template) =>
    inTurn((done) =>
      router.post(
        `${actions}/checklist_from`,
        { values: { template: [template.id] } },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
          onError: (errors) => setError(Object.values(errors)[0]),
          onFinish: done,
        },
      ),
    );

  return (
    <Dialog title={t('core.templates.checklist_from')} onClose={onClose}>
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      <ul className="-mx-2 max-h-80 overflow-y-auto">
        {templates.map((template) => (
          <li key={template.id}>
            <button
              type="button"
              onClick={() => add(template)}
              className="block min-h-11 w-full rounded-md px-2 py-2 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <bdi className="font-medium break-words">{template.name}</bdi>
              <span className={`block text-xs ${MUTED}`}>{saidOf(template.details)}</span>
            </button>
          </li>
        ))}
      </ul>
      <div className="flex justify-end">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
      </div>
    </Dialog>
  );
}
