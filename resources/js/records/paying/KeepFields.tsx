import { CheckboxField, TextField, t } from '../../../../web/ui-kit';
import type { Keep } from './pay';

/** The yes of a client to the next charges, with the amount that they read. */
export interface Yes {
  keep: true;
  upTo: number;
  email?: string;
}

export const yesTo = (keep: Keep, email: string): Yes => ({
  keep: true,
  upTo: keep.upTo,
  email: keep.asks ? email.trim() : undefined,
});

interface KeepFieldsProps {
  keep: Keep;
  /** What the client allows, and how they stop it. */
  help: string;
  disabled?: boolean;
  keeps: boolean;
  setKeeps: (keeps: boolean) => void;
  email: string;
  setEmail: (email: string) => void;
}

/** Where a client allows the next charges while they pay (EM-154). It starts without a mark. */
export function KeepFields({ keep, help, disabled, keeps, setKeeps, email, setEmail }: KeepFieldsProps) {
  return (
    <fieldset disabled={disabled} className="space-y-3">
      <CheckboxField
        label={t('core.pay.keep')}
        hint={help}
        checked={keeps}
        onChange={(event) => setKeeps(event.target.checked)}
      />
      {keeps && keep.asks && (
        <TextField
          label={t('core.pay.keep_email')}
          type="email"
          dir="ltr"
          autoComplete="email"
          required
          maxLength={254}
          value={email}
          onChange={(event) => setEmail(event.target.value)}
        />
      )}
    </fieldset>
  );
}
