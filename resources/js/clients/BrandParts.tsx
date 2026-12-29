import { useRef, type ReactNode } from 'react';
import { Button, IconButton, IconUpload, IconX, formatSize, t } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
import { useGoogleFont, sampleWeight, type Font, type Ground } from './brand';
import type { Piece } from './useBrand';

export const FOCUS =
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
export const CHIP = `inline-flex min-h-8 items-center gap-1.5 rounded-md border px-2.5 text-xs max-md:min-h-11 max-md:px-3 ${FOCUS}`;
export const LINES = 'divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-subtle)]';

export function Wrong({ children }: { children?: ReactNode }) {
  return children ? (
    <p role="alert" className="text-xs text-[var(--status-danger)]">
      {children}
    </p>
  ) : null;
}

/** A logo over the background that it was made for, which does not change with the theme. */
export function LogoFrame({
  on,
  picture,
  name,
  children,
}: {
  on: Ground;
  picture?: string;
  name: string;
  children?: ReactNode;
}) {
  return (
    <div
      className="flex h-36 items-center justify-center rounded-[inherit] p-5"
      style={{ backgroundColor: on === 'dark' ? 'var(--logo-on-dark)' : 'var(--logo-on-light)' }}
    >
      {picture ? <img src={picture} alt={name} className="h-full max-h-24 max-w-full object-contain" /> : children}
    </div>
  );
}

/** Opens the files of the computer. */
export function Pick({
  label,
  text,
  accept,
  multiple,
  disabled,
  onPick,
}: {
  label: string;
  text: string;
  accept: string[];
  multiple?: boolean;
  disabled?: boolean;
  onPick: (files: File[]) => void;
}) {
  const input = useRef<HTMLInputElement>(null);

  return (
    <>
      <Button disabled={disabled} onClick={() => input.current?.click()}>
        <IconUpload />
        {text}
      </Button>
      <input
        ref={input}
        type="file"
        hidden
        multiple={multiple}
        aria-label={label}
        accept={accept.map((one) => `.${one}`).join(',')}
        onChange={(event) => {
          const files = [...(event.target.files ?? [])];
          event.target.value = ''; // The same file may come again.
          if (files.length > 0) onPick(files);
        }}
      />
    </>
  );
}

/** The files of a form, one per line. */
export function PieceLines({ pieces, onRemove }: { pieces: Piece[]; onRemove: (key: string) => void }) {
  if (pieces.length === 0) return null;

  return (
    <ul className={LINES}>
      {pieces.map(({ key, id, name, size, percent }) => (
        <li key={key} className="flex items-center gap-2 py-1 ps-3 pe-1 text-sm">
          <span className="min-w-0 flex-1 truncate">
            <bdi>{name}</bdi>
            <span className={`ms-2 text-xs tabular-nums ${MUTED}`}>
              {id ? formatSize(size) : t('core.files.sending', { percent, size: formatSize(size) })}
            </span>
          </span>
          <IconButton label={t('core.client_brand.remove', { name })} onClick={() => onRemove(key)}>
            <IconX />
          </IconButton>
        </li>
      ))}
    </ul>
  );
}

/** A text in a font of Google. Without the font, it only has the name. */
export function GoogleText({
  name,
  weight,
  className,
  children,
}: {
  name: string;
  weight: number;
  className: string;
  children: ReactNode;
}) {
  const family = useGoogleFont(name, weight);

  return (
    <span
      className={`${className} ${family === undefined ? 'opacity-60' : ''}`}
      style={family ? { fontFamily: `"${family}"` } : undefined}
    >
      {children}
    </span>
  );
}

/** A picture of a text in black, shown in the color of the text of the page. */
export function DrawnSample({ name, sample }: { name: string; sample: string }) {
  return (
    <span
      role="img"
      aria-label={t('core.client_brand.sample_of', { name })}
      className="block h-9 w-full bg-[var(--text-primary)]"
      style={{
        maskImage: `url("${sample}")`,
        maskSize: 'contain',
        maskRepeat: 'no-repeat',
        maskPosition: document.documentElement.dir === 'rtl' ? 'right center' : 'left center',
      }}
    />
  );
}

export function FontSample({ font }: { font: Font }) {
  if (font.from === 'google')
    return (
      <GoogleText name={font.name} weight={sampleWeight(font)} className="block text-2xl leading-snug break-words">
        {font.name}: {t('core.client_brand.sample_text')}
      </GoogleText>
    );
  if (font.sample) return <DrawnSample name={font.name} sample={font.sample} />;

  return (
    <p className="text-base font-medium">
      <bdi>{font.name}</bdi>
      <span className={`ms-2 text-xs font-normal ${MUTED}`}>{t('core.client_brand.no_sample')}</span>
    </p>
  );
}
