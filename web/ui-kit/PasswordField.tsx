import { useState } from 'react';
import { TextField, type TextFieldProps } from './TextField';
import { t } from './i18n';

/** A field for a new password. People can see what they type, so it does not ask twice. */
export function PasswordField(props: Omit<TextFieldProps, 'type'>) {
  const [visible, setVisible] = useState(false);

  return (
    <div className="space-y-2">
      <TextField {...props} type={visible ? 'text' : 'password'} dir="ltr" autoComplete="new-password" />
      <label className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
        <input type="checkbox" checked={visible} onChange={(event) => setVisible(event.target.checked)} />
        {t('core.auth.show_password')}
      </label>
    </div>
  );
}
