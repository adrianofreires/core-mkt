import { useState } from 'react';
import { Button, CheckboxField, Drawer, SelectField, t } from '../../../web/ui-kit';
import { MUTED } from './look';
import { optionText, type Option } from './types';

interface ExportDrawerProps {
  /** The address of the record. */
  address: string;
  title: string;
  parts: Option[];
  /** The record can become a PDF. */
  paper: boolean;
  onClose: () => void;
}

/** Chooses what leaves in a file. */
export function ExportDrawer({ address, title, parts, paper, onClose }: ExportDrawerProps) {
  const [chosen, setChosen] = useState(parts.map((part) => part.value));
  const [format, setFormat] = useState(paper ? 'pdf' : 'csv');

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
        <SelectField
          label={t('core.records.export_format')}
          name="format"
          value={format}
          onChange={(event) => setFormat(event.target.value)}
        >
          {paper && <option value="pdf">{t('core.records.export_pdf')}</option>}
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
        {format === 'csv' && chosen.length > 1 && (
          <p className={`text-xs ${MUTED}`}>{t('core.records.export_zip_help')}</p>
        )}
        <p className={`text-xs ${MUTED}`}>{t('core.records.export_notes')}</p>
        {format === 'pdf' && <p className={`text-xs ${MUTED}`}>{t('core.records.export_pdf_help')}</p>}
      </form>
    </Drawer>
  );
}
