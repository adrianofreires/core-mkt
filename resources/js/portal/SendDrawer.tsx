import { useRef, useState } from 'react';
import { Button, Drawer, IconUpload, IconX, SelectField, formatSize, moduleText, t } from '../../../web/ui-kit';
import { refusal, sendFiles } from '../files/files';
import { MUTED } from '../records/look';
import { useHold } from '../records/fresh';

/** The records that take a file from the client, by kind. */
export interface Destinations {
  at: string;
  limit: number;
  accepts: string[];
  scanned: boolean;
  to: { key: string; name: string; items: { id: string; title: string }[]; more: boolean }[];
}

/** Sends files to a record, which the client chooses so that the right people of the agency hear of it. */
export function SendDrawer({ into, onClose }: { into: Destinations; onClose: () => void }) {
  const picker = useRef<HTMLInputElement>(null);
  const [place, setPlace] = useState('');
  const [chosen, setChosen] = useState<File[]>([]);
  const [tried, setTried] = useState(false);
  const wrong = chosen.map((file) => refusal(file, into));
  useHold(true);

  const send = () => {
    setTried(true);
    if (!place || chosen.length === 0 || wrong.some(Boolean)) return;
    const [key, id] = place.split('/');
    sendFiles(chosen, { ...into, key, id });
    onClose();
  };

  return (
    <Drawer
      title={t('core.portal.send_file')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" onClick={send}>
            {t('core.portal.send')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5 text-start text-sm">
        <SelectField
          label={t('core.portal_files.about')}
          hint={t(into.to.some(({ more }) => more) ? 'core.portal_files.about_more' : 'core.portal_files.about_help')}
          error={tried && !place ? t('core.portal_files.choose_place') : undefined}
          value={place}
          onChange={(event) => setPlace(event.target.value)}
        >
          <option value="">{t('core.portal_files.choose')}</option>
          {into.to.map(({ key, name, items }) => (
            <optgroup key={key} label={moduleText(name)}>
              {items.map(({ id, title }) => (
                <option key={id} value={`${key}/${id}`}>
                  {title}
                </option>
              ))}
            </optgroup>
          ))}
        </SelectField>
        <div className="space-y-2">
          <p className="font-medium">{t('core.files.title')}</p>
          {!into.scanned && <p className={MUTED}>{t('core.portal.only_images')}</p>}
          {chosen.length > 0 && (
            <ul className="divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-subtle)]">
              {chosen.map((file, i) => (
                <li key={`${file.name}-${i}`} className="flex items-center gap-2 py-1 ps-3 pe-1">
                  <div className="min-w-0 flex-1">
                    <p className="break-words">
                      <bdi>{file.name}</bdi>
                    </p>
                    {wrong[i] ? (
                      <p role="alert" className="text-xs text-[var(--status-danger)]">
                        {wrong[i]}
                      </p>
                    ) : (
                      <p className={`text-xs tabular-nums ${MUTED}`}>{formatSize(file.size)}</p>
                    )}
                  </div>
                  <button
                    type="button"
                    aria-label={t('core.portal_files.leave_out', { name: file.name })}
                    onClick={() => setChosen(chosen.filter((_, at) => at !== i))}
                    className="inline-flex size-11 shrink-0 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
                  >
                    <IconX className="size-4" />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <Button className="max-md:min-h-11" onClick={() => picker.current?.click()}>
            <IconUpload />
            {t('core.portal_files.choose_files')}
          </Button>
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            onChange={(event) => {
              setChosen([...chosen, ...(event.target.files ?? [])]);
              event.target.value = '';
            }}
          />
          {tried && chosen.length === 0 && (
            <p role="alert" className="text-[13px] text-[var(--status-danger)]">
              {t('core.portal_files.choose_one')}
            </p>
          )}
        </div>
      </div>
    </Drawer>
  );
}
