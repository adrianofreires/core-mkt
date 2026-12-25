import { useEffect, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, moduleText, t } from '../../../web/ui-kit';
import { CHOICE } from './Choices';
import { INPUT, MUTED } from './look';
import { inTurn } from './queue';

interface Option {
  id: string;
  title: string;
  detail?: string;
  detail_label?: string;
  moves?: boolean;
  why?: string;
}

interface IntoDialogProps {
  /** The page of the record that goes inside another one. */
  address: string;
  texts: string;
  onClose: () => void;
}

/** Chooses the record that this one becomes a part of. */
export function IntoDialog({ address, texts, onClose }: IntoDialogProps) {
  const [search, setSearch] = useState('');
  const [options, setOptions] = useState<Option[]>();
  const [chosen, setChosen] = useState<Option>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const stop = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const response = await fetch(`${address}/wholes?${new URLSearchParams({ search })}`, {
          headers: { Accept: 'application/json' },
          signal: stop.signal,
        });
        if (!response.ok) throw new Error(`The search answered ${response.status}`);
        setOptions(((await response.json()) as { options: Option[] }).options);
        setError(undefined);
      } catch {
        if (!stop.signal.aborted) setError(t('core.bulk.failed'));
      }
    }, 200);

    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [address, search]);

  const problem = error ?? chosen?.why;

  return (
    <Dialog title={moduleText(`${texts}part_into`)} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!chosen || chosen.why || busy) return;
          setBusy(true);
          inTurn((done) =>
            router.post(
              `${address}/actions/part_into`,
              { values: { whole: [chosen.id] } },
              {
                preserveScroll: true,
                preserveState: true,
                onSuccess: onClose,
                onError: (errors) => setError(Object.values(errors)[0]),
                onFinish: () => {
                  setBusy(false);
                  done();
                },
              },
            ),
          );
        }}
      >
        <input
          type="search"
          autoFocus
          aria-label={moduleText(`${texts}part_into_search`)}
          placeholder={moduleText(`${texts}part_into_search`)}
          maxLength={100}
          value={search}
          onChange={(event) => {
            setSearch(event.target.value);
            setChosen(undefined);
          }}
          onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
          className={`min-h-10 w-full max-md:min-h-11 ${INPUT}`}
        />
        <div className="h-60 overflow-y-auto rounded-md border border-[var(--border-subtle)] p-1">
          {options?.map((option) => (
            <label key={option.id} className={`${CHOICE} cursor-pointer`}>
              <input
                type="radio"
                name="whole"
                className="size-4 shrink-0 accent-[var(--accent-solid)]"
                checked={chosen?.id === option.id}
                onChange={() => {
                  setChosen(option);
                  setError(undefined);
                }}
              />
              <span className="min-w-0">
                <bdi className="block break-words">{option.title}</bdi>
                <bdi className={`block text-xs ${MUTED}`}>{option.detail ?? moduleText(option.detail_label ?? '')}</bdi>
              </span>
            </label>
          ))}
          {options?.length === 0 && <p className={`p-3 text-sm ${MUTED}`}>{moduleText(`${texts}part_into_none`)}</p>}
        </div>
        {problem ? (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {problem}
          </p>
        ) : (
          chosen?.moves && <p className="text-sm">{moduleText(`${texts}part_into_moves`)}</p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant="primary" disabled={!chosen || !!chosen.why || busy}>
            {moduleText(`${texts}part_into_action`)}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
