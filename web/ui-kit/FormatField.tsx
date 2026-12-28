import { TextField, type TextFieldProps } from './TextField';
import { numberKey, writeNumber, type Format } from './country-number';

type FormatFieldProps = Omit<TextFieldProps, 'onChange' | 'value'> & {
  format: Format;
  value: string;
  onChange: (value: string) => void;
};

/** Where the caret goes, so that it stays after the same character when the marks move. */
export function caretAfter(before: string, written: string): number {
  let left = numberKey(before).length;
  let at = 0;
  while (left > 0 && at < written.length) left -= numberKey(written[at++]).length;

  return at;
}

/** Puts the marks of a number while the person writes it. */
export function FormatField({ format, onChange, ...props }: FormatFieldProps) {
  return (
    <TextField
      dir="ltr"
      autoComplete="off"
      inputMode={format.mask.includes('A') ? undefined : 'numeric'}
      {...props}
      onChange={({ target }) => {
        const written = writeNumber(format, target.value);
        const at = target.selectionStart ?? target.value.length;
        const inside = at < target.value.length;
        const before = writeNumber(format, target.value.slice(0, at));
        onChange(written);
        if (inside) requestAnimationFrame(() => target.setSelectionRange(...pair(caretAfter(before, written))));
      }}
    />
  );
}

const pair = (at: number): [number, number] => [at, at];
