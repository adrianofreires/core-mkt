import { useState } from 'react';
import { useForm } from '@inertiajs/react';
import { Avatar, Button, Notice, TextField, formatDateTime, formatList, t } from '../../../web/ui-kit';
import { labelOf, type CompanyField, type Correction } from '../portal/company';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { Aside, Problem, Radio } from './pick';

interface CorrectionProps {
  correction: Correction;
  /** The page of the client. */
  path: string;
  timeZone: string;
}

/** What a contact asked to correct in the portal. */
export function CorrectionCard({ correction, path, timeZone }: CorrectionProps) {
  const [open, setOpen] = useState(false);
  const { by, at, fields } = correction;
  const name = by || t('core.notices.someone');

  return (
    <section className={`${CARD} flex flex-wrap items-center gap-4 p-5 text-start text-sm`}>
      <Avatar name={name} />
      <div className="min-w-0 flex-1 basis-60">
        <h2 className="font-medium break-words">{t('core.company.they_asked', { name, count: fields.length })}</h2>
        <p className={`break-words ${MUTED}`}>
          {[t('core.company.by_portal', { when: formatDateTime(at, timeZone) }), formatList(fields.map(labelOf))]
            .filter(Boolean)
            .join(' · ')}
        </p>
      </div>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t('core.company.check')}
      </Button>
      {open && <CheckDrawer key={correction.id} correction={correction} path={path} onClose={() => setOpen(false)} />}
    </section>
  );
}

type Picks = Partial<Record<string, 'new' | 'old'>>;

function CheckDrawer({ correction, path, onClose }: Omit<CorrectionProps, 'timeZone'> & { onClose: () => void }) {
  const { by, note, fields } = correction;
  const form = useForm({ pick: {} as Picks, why: {} as Record<string, string> });
  const errors = form.errors as Record<string, string | undefined>;
  const waiting = fields.filter(({ wanted }) => wanted);

  return (
    <FormDrawer
      title={t('core.company.check_title', { name: by || t('core.notices.someone') })}
      submitLabel={t(fields.length > 0 ? 'core.company.check_submit' : 'core.company.mark_read')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() =>
        form.post(`${path}/corrections/${correction.id}`, {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
        })
      }
    >
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      {note && (
        <Aside>
          <span className="text-sm break-words whitespace-pre-line">{note}</span>
        </Aside>
      )}
      {fields.map((field) => (
        <Choice
          key={field.name}
          field={field}
          pick={form.data.pick[field.name]}
          why={form.data.why[field.name] ?? ''}
          error={errors[field.name]}
          onPick={(pick) => {
            form.clearErrors(field.name as keyof typeof form.data);
            form.setData((now) => ({ ...now, pick: { ...now.pick, [field.name]: pick } }));
          }}
          onWhy={(why) => form.setData((now) => ({ ...now, why: { ...now.why, [field.name]: why } }))}
        />
      ))}
      {waiting.length > 0 && <p className={`text-start text-[13px] ${MUTED}`}>{t('core.company.check_help')}</p>}
    </FormDrawer>
  );
}

interface ChoiceProps {
  field: CompanyField;
  pick?: 'new' | 'old';
  why: string;
  error?: string;
  onPick: (pick: 'new' | 'old') => void;
  onWhy: (why: string) => void;
}

function Choice({ field, pick, why, error, onPick, onWhy }: ChoiceProps) {
  const { name, cell, wanted } = field;

  return (
    <fieldset
      aria-invalid={!!error}
      className="min-w-0 space-y-2 rounded-lg border border-[var(--border-subtle)] p-4 text-start text-sm"
    >
      <legend className="px-1 font-medium break-words">{labelOf(field)}</legend>
      {wanted ? (
        <>
          <Radio
            name={name}
            checked={pick === 'new'}
            label={<RecordCell cell={wanted} statuses={[]} />}
            help={t('core.company.pick_new')}
            onPick={() => onPick('new')}
          />
          <Radio
            name={name}
            checked={pick === 'old'}
            label={<RecordCell cell={cell} statuses={[]} />}
            help={t('core.company.pick_old')}
            onPick={() => onPick('old')}
          />
          <Problem>{error}</Problem>
          {pick === 'old' && (
            <TextField
              label={t('core.portal_accesses.optional', { label: t('core.company.why') })}
              hint={t('core.company.why_help')}
              maxLength={500}
              value={why}
              onChange={(event) => onWhy(event.target.value)}
            />
          )}
        </>
      ) : (
        <>
          <RecordCell cell={cell} statuses={[]} />
          <p className={`text-xs ${MUTED}`}>{t('core.company.already')}</p>
        </>
      )}
    </fieldset>
  );
}
