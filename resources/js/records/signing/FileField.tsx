import { useEffect, useId, useRef, useState } from 'react';
import { Button, IconButton, IconUpload, IconX, ProgressBar, t } from '../../../../web/ui-kit';
import { Refusal, forget, refusal, sendOne } from '../../files/files';
import { MUTED } from '../look';
import type { Tray } from './signing';

export interface Picked {
  name: string;
  percent: number;
  /** The ID that the server gave to it, once it is there. */
  id?: string;
  wrong?: string;
}

/** The signed PDF of a form. It goes to the server at once, and leaves it if the form closes without keeping it. */
export function usePicked(tray?: Tray) {
  const [file, setFile] = useState<Picked>();
  const stop = useRef<AbortController>(undefined);
  const waits = useRef<string>(undefined);
  const drop = () => {
    stop.current?.abort();
    if (waits.current) void forget(waits.current);
    waits.current = undefined;
  };
  useEffect(() => drop, []);

  return {
    file,
    busy: !!file && !file.id && !file.wrong,
    /** The form kept it, so it stays. */
    keep: () => {
      waits.current = undefined;
    },
    remove: () => {
      drop();
      setFile(undefined);
    },
    choose: (chosen: File) => {
      if (!tray) return;
      drop();
      const wrong = refusal(chosen, tray);
      setFile({ name: chosen.name, percent: 0, wrong });
      if (wrong) return;
      const control = new AbortController();
      stop.current = control;
      const change = (part: Partial<Picked>) =>
        !control.signal.aborted && setFile((now) => (now ? { ...now, ...part } : now));
      sendOne(chosen, tray, control.signal, (percent) => change({ percent }))
        .then((id) => {
          if (control.signal.aborted) return void forget(id);
          waits.current = id;
          change({ id, percent: 100 });
        })
        .catch((error: unknown) => change({ wrong: error instanceof Refusal ? error.message : t('core.files.lost') }));
    },
  };
}

interface FileFieldProps {
  tray?: Tray;
  picked: ReturnType<typeof usePicked>;
  hint: string;
  error?: string;
}

export function FileField({ tray, picked, hint, error }: FileFieldProps) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const { file } = picked;
  const wrong = error ?? file?.wrong;

  return (
    <div role="group" aria-labelledby={id} className="space-y-1.5 text-start">
      <p id={id} className="text-sm font-medium">
        {t('core.signing.file')}
      </p>
      {tray?.stored && tray.scanned ? (
        <>
          <input
            ref={input}
            type="file"
            hidden
            accept=".pdf"
            aria-label={t('core.signing.file')}
            onChange={(event) => {
              const chosen = event.target.files?.[0];
              if (chosen) picked.choose(chosen);
              event.target.value = '';
            }}
          />
          {file && (
            <div className="space-y-1 text-sm">
              <div className="flex items-center gap-2">
                <bdi className="min-w-0 flex-1 truncate">{file.name}</bdi>
                <IconButton label={t('core.signing.file_remove', { name: file.name })} onClick={picked.remove}>
                  <IconX />
                </IconButton>
              </div>
              {picked.busy && (
                <ProgressBar value={file.percent} label={t('core.files.sending_label', { name: file.name })} />
              )}
            </div>
          )}
          {!file && (
            <Button aria-describedby={`${id}-more`} onClick={() => input.current?.click()}>
              <IconUpload className="size-4" />
              {t('core.signing.file_choose')}
            </Button>
          )}
          <p id={`${id}-more`} className={`text-xs ${MUTED}`}>
            {file?.id ? t('core.signing.file_only') : hint}
          </p>
        </>
      ) : (
        <p className={`text-xs ${MUTED}`}>{t('core.signing.file_no_place')}</p>
      )}
      {wrong && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {wrong}
        </p>
      )}
    </div>
  );
}
