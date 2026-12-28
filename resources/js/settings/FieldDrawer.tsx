import { useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Drawer,
  IconButton,
  IconTrash,
  Notice,
  SelectField,
  TextField,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { newId } from '../records/checklists';
import { FieldInput } from '../records/FieldInput';
import { plain } from '../records/filters';
import { INPUT, MUTED } from '../records/look';
import {
  FIELDS,
  WIDTHS,
  asKind,
  canBeSecret,
  defaultInput,
  fitsInList,
  hasOptions,
  kindAbout,
  kindGroups,
  kindName,
  withoutOption,
  type CustomField,
  type CustomKind,
  type Limits,
  type LocalKind,
  type Register,
  type Samples,
} from './custom';

/** The server puts a field after one that does not exist at the end. */
const LAST = 'last';

const START: Omit<CustomField, 'key'> = {
  id: '',
  name: '',
  kind: 'text',
  options: [],
  target: '',
  currency: '',
  help: '',
  default: [],
  width: 6,
  required: false,
  restricted: false,
  inList: false,
  off: false,
  used: 0,
  uses: {},
};

interface FieldDrawerProps {
  /** Without it, a new one. */
  field?: CustomField;
  /** The kind of record of the page. */
  of: string;
  registers: Register[];
  /** The fields of that kind which are in use. */
  live: CustomField[];
  samples: Samples;
  locals: LocalKind[];
  limits: Limits;
  onClose: () => void;
}

export function FieldDrawer({ field, of, registers, live, samples, locals, limits, onClose }: FieldDrawerProps) {
  const [now, setNow] = useState<CustomField>(field ?? { ...START, key: of });
  const [after, setAfter] = useState(() => {
    const at = live.findIndex((one) => one.id === field?.id);

    return at < 0 ? LAST : (live[at - 1]?.id ?? '');
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const targets = registers.filter((one) => one.target);
  const register = registers.find((one) => one.key === now.key);
  const others = now.key === of ? live.filter((one) => one.id !== field?.id) : [];
  const full = others.filter((one) => one.inList).length >= limits.columns && !field?.inList;
  const kept = now.used > 0;
  const usual = !now.secret && defaultInput(now, samples, t('core.fields.default'), t('core.fields.default_help'));
  const set = (part: Partial<CustomField>) => {
    setErrors({});
    setNow({ ...now, ...part });
  };

  const save = () => {
    const { used: _used, uses: _uses, ...rest } = now;
    const options = {
      preserveScroll: true,
      onStart: () => setBusy(true),
      onFinish: () => setBusy(false),
      onError: setErrors,
      onSuccess: onClose,
    };
    const body = { ...rest, default: now.default ?? [], options: now.options.map((one) => ({ ...one })), after };
    if (field) router.put(`${FIELDS}/${field.id}`, body, options);
    else router.post(FIELDS, body, options);
  };

  return (
    <Drawer
      title={field ? t('core.fields.change') : t('core.fields.new')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={save}>
            {field ? t('core.records.save') : t('core.fields.create')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        <SelectField
          label={t('core.fields.belongs')}
          value={now.key}
          disabled={!!field}
          onChange={(event) => {
            setAfter(LAST);
            set({ key: event.target.value, secret: false });
          }}
        >
          {registers.map((one) => (
            <option key={one.key} value={one.key}>
              {moduleText(one.label)}
            </option>
          ))}
        </SelectField>
        <TextField
          label={t('core.fields.name')}
          autoFocus
          autoComplete="off"
          maxLength={limits.name}
          value={now.name}
          error={errors.name}
          onChange={(event) => set({ name: event.target.value })}
        />
        <SelectField
          label={t('core.fields.kind')}
          value={now.kind}
          disabled={kept}
          error={errors.kind}
          hint={kept ? t('core.fields.kind_kept', { count: now.used }) : kindAbout(now.kind)}
          onChange={(event) => {
            setErrors({});
            setNow(asKind(now, event.target.value as CustomKind, targets[0]?.key ?? ''));
          }}
        >
          {kindGroups(locals, now.kind).map((group) => (
            <optgroup key={group.name} label={group.name}>
              {group.kinds.map((kind) => (
                <option key={kind} value={kind}>
                  {kindName(kind)}
                </option>
              ))}
            </optgroup>
          ))}
        </SelectField>
        {now.kind === 'record' && (
          <SelectField
            label={t('core.fields.target')}
            value={now.target}
            disabled={kept}
            error={errors.target}
            onChange={(event) => set({ target: event.target.value })}
          >
            {targets.map((one) => (
              <option key={one.key} value={one.key}>
                {moduleText(one.label)}
              </option>
            ))}
          </SelectField>
        )}
        {hasOptions(now.kind) && (
          <OptionsEditor field={now} limits={limits} error={errors.options} onChange={(next) => set(next)} />
        )}
        <TextField
          label={t('core.fields.help')}
          hint={t('core.fields.help_help')}
          autoComplete="off"
          maxLength={limits.help}
          value={now.help}
          error={errors.help}
          onChange={(event) => set({ help: event.target.value })}
        />
        {usual && (
          <FieldInput
            key={now.kind}
            form={[usual]}
            field={usual}
            values={{ [usual.name]: now.default ?? [] }}
            error={errors.default}
            onChange={(value) => set({ default: value.filter(Boolean) })}
          />
        )}
        <div className="grid items-start gap-x-5 gap-y-4 sm:grid-cols-2">
          <SelectField
            label={t('core.fields.place')}
            value={after === LAST ? (others.at(-1)?.id ?? '') : after}
            disabled={now.key !== of}
            onChange={(event) => setAfter(event.target.value)}
          >
            <option value="">{now.key === of ? t('core.fields.place_first') : t('core.fields.place_last')}</option>
            {others.map((one) => (
              <option key={one.id} value={one.id}>
                {t('core.fields.place_after', { field: one.name })}
              </option>
            ))}
          </SelectField>
          <SelectField
            label={t('core.fields.width')}
            hint={t('core.fields.width_help')}
            value={now.width}
            error={errors.width}
            onChange={(event) => set({ width: Number(event.target.value) })}
          >
            {WIDTHS.map((width) => (
              <option key={width} value={width}>
                {t(`core.fields.width_${width}`)}
              </option>
            ))}
          </SelectField>
        </div>
        <div className="space-y-4 border-t border-[var(--border-subtle)] pt-5">
          {register?.secrets && (
            <>
              <CheckboxField
                label={t('core.fields.secret')}
                disabled={kept || !canBeSecret(now.kind)}
                hint={
                  errors.secret || (canBeSecret(now.kind) ? t('core.fields.secret_help') : t('core.fields.secret_kind'))
                }
                checked={!!now.secret}
                onChange={(event) => set({ secret: event.target.checked, default: [] })}
              />
              {!now.secret && <Notice tone="warning">{t('core.fields.not_secret')}</Notice>}
            </>
          )}
          <CheckboxField
            label={t('core.fields.required')}
            hint={register?.parts ? t('core.fields.required_parts') : t('core.fields.required_help')}
            checked={now.required}
            onChange={(event) => set({ required: event.target.checked })}
          />
          <CheckboxField
            label={t('core.fields.restrict')}
            hint={t('core.fields.restrict_help', { permission: t('core.permissions.fields_restricted') })}
            checked={now.restricted}
            onChange={(event) => set({ restricted: event.target.checked })}
          />
          {!register?.unlisted && (
            <CheckboxField
              label={t('core.fields.in_list')}
              disabled={!fitsInList(now.kind) || (full && !now.inList)}
              hint={
                errors.inList ||
                (!fitsInList(now.kind)
                  ? t('core.fields.in_list_long')
                  : full && !now.inList
                    ? t('core.fields.in_list_full', { max: limits.columns })
                    : t('core.fields.in_list_help', { max: limits.columns }))
              }
              checked={now.inList}
              onChange={(event) => set({ inList: event.target.checked })}
            />
          )}
          <CheckboxField
            label={t('core.fields.off')}
            hint={t('core.fields.off_help')}
            checked={now.off}
            onChange={(event) => set({ off: event.target.checked })}
          />
        </div>
        <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-xs">
          {now.restricted ? t('core.fields.seen_restricted') : t('core.fields.seen_all')}
        </p>
      </div>
    </Drawer>
  );
}

interface OptionsEditorProps {
  field: CustomField;
  limits: Limits;
  error?: string;
  onChange: (field: CustomField) => void;
}

function OptionsEditor({ field, limits, error, onChange }: OptionsEditorProps) {
  const [text, setText] = useState('');
  const { options } = field;
  const twin = options.some((one) => plain(one.name) === plain(text));
  const change = (id: string, part: Partial<(typeof options)[number]>) =>
    onChange({ ...field, options: options.map((one) => (one.id === id ? { ...one, ...part } : one)) });
  const add = () => {
    if (!text.trim() || twin || options.length >= limits.options) return;
    onChange({ ...field, options: [...options, { id: newId(), name: text.trim() }] });
    setText('');
  };

  return (
    <fieldset className="space-y-2 text-start">
      <legend className="mb-1.5 text-sm font-medium">{t('core.fields.options')}</legend>
      {options.length > 0 && (
        <ul className="divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-strong)]">
          {options.map((one) => (
            <li key={one.id} className="flex items-center gap-2 p-1">
              {one.off ? (
                <span className={`min-w-0 flex-1 px-3 text-sm break-words ${MUTED}`}>
                  {t('core.fields.option_off', { option: one.name })}
                </span>
              ) : (
                <input
                  aria-label={t('core.fields.option_rename', { option: one.name })}
                  value={one.name}
                  maxLength={limits.name}
                  onChange={(event) => change(one.id, { name: event.target.value })}
                  className={`flex-1 border-transparent ${INPUT}`}
                />
              )}
              {one.off ? (
                <Button variant="ghost" onClick={() => change(one.id, { off: false })}>
                  {t('core.fields.use_again')}
                </Button>
              ) : (
                <IconButton
                  label={t('core.fields.option_remove', { option: one.name })}
                  onClick={() => onChange(withoutOption(field, one.id))}
                >
                  <IconTrash />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
      )}
      <div className="flex gap-2">
        <input
          aria-label={t('core.fields.option_new')}
          placeholder={t('core.fields.option_new')}
          value={text}
          maxLength={limits.name}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return;
            event.preventDefault();
            add();
          }}
          className={`flex-1 placeholder:text-[var(--text-secondary)] ${INPUT}`}
        />
        <Button disabled={!text.trim() || twin || options.length >= limits.options} onClick={add}>
          {t('core.fields.option_add')}
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
      {options.some((one) => one.off) && <p className={`text-xs ${MUTED}`}>{t('core.fields.option_off_help')}</p>}
    </fieldset>
  );
}
