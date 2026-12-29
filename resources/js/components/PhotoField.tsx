import { useRef, useState } from 'react';
import { Button, t } from '../../../web/ui-kit';
import { Face } from '../clients/parts';
import { MUTED } from '../records/look';

// The server refuses a larger file too.
const MAX_MEGABYTES = 2;

interface PhotoFieldProps {
  name: string;
  image: string;
  error?: string;
  /** A data URL, or empty for no image. */
  onChange: (photo: string) => void;
}

/** Chooses the image of a person, which goes with the rest of the form. */
export function PhotoField({ name, image, error, onChange }: PhotoFieldProps) {
  const input = useRef<HTMLInputElement>(null);
  const [refused, setRefused] = useState(false);
  const wrong = refused ? t('core.clients.logo_invalid', { max: MAX_MEGABYTES }) : error;

  const read = (file: File) => {
    setRefused(false);
    if (file.size > MAX_MEGABYTES << 20 || !['image/png', 'image/jpeg'].includes(file.type)) {
      setRefused(true);

      return;
    }
    const reader = new FileReader();
    reader.onload = () => onChange(reader.result as string);
    reader.readAsDataURL(file);
  };

  return (
    <div className="flex items-center gap-4">
      <Face name={name} image={image} big />
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap gap-2">
          <input
            ref={input}
            type="file"
            accept="image/png,image/jpeg"
            aria-label={t('core.contacts.photo')}
            hidden
            onChange={(event) => {
              const file = event.target.files?.[0];
              event.target.value = '';
              if (file) read(file);
            }}
          />
          <Button onClick={() => input.current?.click()}>
            {image ? t('core.contacts.photo_change') : t('core.contacts.photo_choose')}
          </Button>
          {image && (
            <Button variant="ghost" onClick={() => onChange('')}>
              {t('core.contacts.photo_remove')}
            </Button>
          )}
        </div>
        {wrong ? (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {wrong}
          </p>
        ) : (
          <p className={`text-xs ${MUTED}`}>{t('core.contacts.photo_help', { max: MAX_MEGABYTES })}</p>
        )}
      </div>
    </div>
  );
}
