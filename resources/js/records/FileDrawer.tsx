import { useEffect, useId, useState, type FormEvent } from 'react';
import { Button, CheckboxField, Drawer, SelectField, currencyName, moduleText, t } from '../../../web/ui-kit';
import { Radios } from '../hours/Radios';
import { MUTED } from './look';
import { ChoiceField, type Say, type SumsChoice } from './Statements';
import { TONES } from './RecordCell';

/** The button of a mode, and what a person may put in the file: sdk.ReportFile. */
export interface ReportFile {
  label: string;
  items: { name: string; label: string; about: string; usual?: boolean }[];
}

/** What there is to choose, and what to know before: sdk.FileLook. */
interface Look {
  currency: string;
  currencies: string[];
  choices: SumsChoice[];
  says?: Say[];
}

type Format = 'xlsx' | 'pdf';

interface FileDrawerProps {
  file: ReportFile;
  /** The address of the file. */
  path: string;
  /** What the page shows now. */
  given: Record<string, string>;
  onClose: () => void;
}

/** Chooses what goes in the spreadsheet, or in the PDF, that the person downloads. */
export function FileDrawer({ file, path, given, onClose }: FileDrawerProps) {
  const form = useId();
  const [values, setValues] = useState(given);
  const [items, setItems] = useState(file.items.filter(({ usual }) => usual).map(({ name }) => name));
  const [format, setFormat] = useState<Format>('xlsx');
  const [look, setLook] = useState<Look>();
  const [failed, setFailed] = useState(false);
  const [refused, setRefused] = useState(false);
  const query = new URLSearchParams(Object.entries(values).filter(([, value]) => value)).toString();
  const address = `${path}${query && `?${query}`}`;

  useEffect(() => {
    const gone = new AbortController();
    setFailed(false);
    fetch(address, { headers: { Accept: 'application/json' }, signal: gone.signal })
      .then((answer) => {
        if (!answer.ok) throw new Error(`The file answered ${answer.status}`);

        return answer.json() as Promise<{ look: Look }>;
      })
      .then(({ look: now }) => setLook(now))
      .catch(() => !gone.signal.aborted && setFailed(true));

    return () => gone.abort();
  }, [address]);

  const change = (name: string, value: string) => setValues((now) => ({ ...now, [name]: value }));
  const submit = (event: FormEvent) => {
    if (items.length > 0) {
      setTimeout(onClose); // The browser itself sends this form, because the answer is a file.

      return;
    }
    event.preventDefault();
    setRefused(true);
  };

  return (
    <Drawer
      title={moduleText(file.label)}
      onClose={onClose}
      footer={
        <>
          <Button type="submit" form={form} variant="primary" disabled={!look || failed}>
            {t('core.reports.file_get')}
          </Button>
          <Button onClick={onClose}>{t('core.form.cancel')}</Button>
        </>
      }
    >
      <form id={form} noValidate method="post" action={address} onSubmit={submit} className="space-y-5 text-start">
        <input type="hidden" name="items" value={items.join(',')} />
        <input type="hidden" name="format" value={format} />
        {look && (
          <div className="flex flex-wrap gap-3">
            {look.choices.map((choice) => (
              <ChoiceField
                key={choice.name}
                choice={{ ...choice, value: values[choice.name] ?? choice.value }}
                onChange={(value) => change(choice.name, value)}
              />
            ))}
            {look.currencies.length > 1 && (
              <SelectField
                label={t('core.overview.currency')}
                value={look.currency}
                onChange={(event) => change('currency', event.target.value)}
              >
                {look.currencies.map((one) => (
                  <option key={one} value={one}>
                    {currencyName(one)}
                  </option>
                ))}
              </SelectField>
            )}
          </div>
        )}
        {look?.says?.map(({ text, tone }) => (
          <p key={text.key} className={`text-sm ${TONES[tone ?? '']}`}>
            {moduleText(text.key, text.values)}
          </p>
        ))}
        <fieldset>
          <legend className="mb-2 text-sm font-medium">{t('core.reports.file_items')}</legend>
          <div className="space-y-3">
            {file.items.map(({ name, label, about }) => (
              <CheckboxField
                key={name}
                label={moduleText(label)}
                hint={moduleText(about)}
                checked={items.includes(name)}
                onChange={() => {
                  setRefused(false);
                  setItems((now) => (now.includes(name) ? now.filter((one) => one !== name) : [...now, name]));
                }}
              />
            ))}
          </div>
          {refused && (
            <p role="alert" className="mt-2 text-sm text-[var(--status-danger)]">
              {t('core.reports.file_none')}
            </p>
          )}
        </fieldset>
        <div>
          <Radios<Format>
            legend={t('core.reports.file_format')}
            options={[
              { id: 'xlsx', name: t('core.reports.file_xlsx') },
              { id: 'pdf', name: t('core.reports.file_pdf') },
            ]}
            value={format}
            onChange={setFormat}
          />
          <p className={`text-xs ${MUTED}`}>
            {t(format === 'xlsx' ? 'core.reports.file_xlsx_about' : 'core.reports.file_pdf_about')}
          </p>
        </div>
        {failed && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {t('core.reports.file_failed')}
          </p>
        )}
      </form>
    </Drawer>
  );
}
