import { SelectField, t, type SelectFieldProps } from '../../../web/ui-kit';

export type DataScope = 'all' | 'assigned_accounts' | 'assigned_records' | 'own_only';

interface DataScopeFieldProps extends Omit<SelectFieldProps, 'onChange' | 'value'> {
  options: DataScope[];
  value: DataScope;
  onChange: (value: DataScope) => void;
}

/** Chooses which clients someone sees. */
export function DataScopeField({ options, onChange, ...props }: DataScopeFieldProps) {
  return (
    <SelectField name="dataScope" onChange={(event) => onChange(event.target.value as DataScope)} {...props}>
      {options.map((scope) => (
        <option key={scope} value={scope}>
          {t(`core.data_scope.${scope}`)}
        </option>
      ))}
    </SelectField>
  );
}
