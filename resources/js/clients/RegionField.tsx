import { SelectField, TextField, t } from '../../../web/ui-kit';
import type { Pack } from './country';

interface RegionFieldProps {
  pack?: Pack;
  name: string;
  value: string;
  error?: string;
  hint?: string;
  required?: boolean;
  onChange: (event: { target: { value: string } }) => void;
}

/** The state of an address: one of the list of its country, or any text where there is none. */
export function RegionField({ pack, ...field }: RegionFieldProps) {
  const regions = pack?.regions ?? [];
  if (regions.length === 0) {
    return <TextField label={t('core.clients.region')} autoComplete="off" maxLength={160} {...field} />;
  }

  return (
    <SelectField label={t('core.clients.region')} {...field}>
      <option value="">{t('core.records.choose')}</option>
      {[...(field.value && !regions.includes(field.value) ? [field.value] : []), ...regions].map((one) => (
        <option key={one} value={one}>
          {one}
        </option>
      ))}
    </SelectField>
  );
}
