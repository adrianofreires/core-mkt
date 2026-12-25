import { useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  Drawer,
  IconUpload,
  IconChevronRight,
  SelectField,
  formatDateTime,
  formatNumber,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { LINK, MUTED } from '../look';
import type { Kind } from './convert';
import { Section, Steps } from './parts';
import { Undo, countsText } from './Undo';
import type { Past } from './server';
import { TOOLS, type Tool } from './tools';

interface SendStepProps {
  kinds: Kind[];
  asked: string;
  past: Past[];
  max: number;
  days: number;
  zone: string;
  error: string;
  busy: boolean;
  onFile: (file: File) => void;
}

/** The first step: the file, and where to get one. */
export function SendStep({ kinds, asked, past, max, days, zone, error, busy, onFile }: SendStepProps) {
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const [tool, setTool] = useState<Tool>();
  const [plan, setPlan] = useState(false);
  const [model, setModel] = useState(false);
  const [undoing, setUndoing] = useState<Past>();

  return (
    <div className="max-w-5xl space-y-5 text-start">
      <Steps at={0} />
      <div
        onDragOver={(event) => {
          event.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(event) => {
          event.preventDefault();
          setOver(false);
          const [file] = event.dataTransfer.files;
          if (file && !busy) onFile(file);
        }}
        className={`rounded-lg border border-dashed px-4 py-8 text-center ${
          over
            ? 'border-[var(--accent-solid)] bg-[var(--surface-subtle)]'
            : 'border-[var(--border-strong)] bg-[var(--surface-base)]'
        }`}
      >
        <IconUpload className={`mx-auto size-6 ${MUTED}`} />
        <p className="mt-3 text-[15px] font-medium">
          <span className="max-md:hidden">{t('core.import.drop')}</span>
          <span className="md:hidden">{t('core.import.choose_help')}</span>
        </p>
        <p className={`mx-auto mt-1 max-w-[56ch] text-sm ${MUTED}`}>
          {t('core.import.formats', { max: formatNumber(max) })}
        </p>
        <Button variant="primary" className="mt-4" disabled={busy} onClick={() => input.current?.click()}>
          {busy ? t('core.import.reading') : t('core.import.choose')}
        </Button>
        <input
          ref={input}
          type="file"
          hidden
          aria-label={t('core.import.choose')}
          accept=".csv,.tsv,.txt,.xlsx,.xls,.json,.zip"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) onFile(file);
          }}
        />
        {error && (
          <p role="alert" className="mx-auto mt-4 max-w-[60ch] text-sm text-[var(--status-danger)]">
            {error}
          </p>
        )}
      </div>

      <Section title={t('core.import.tools')} about={t('core.import.tools_help')}>
        <ul className="grid gap-px overflow-hidden rounded-b-lg bg-[var(--border-subtle)] sm:grid-cols-2 lg:grid-cols-3">
          {TOOLS.map((one) => (
            <li key={one.steps}>
              <button
                type="button"
                onClick={() => setTool(one)}
                className="flex min-h-14 w-full items-center gap-3 bg-[var(--surface-base)] px-4 py-2.5 text-start hover:bg-[var(--surface-subtle)]"
              >
                <span className="min-w-0 flex-1">
                  <span className="block text-sm font-medium">{one.called ? t(one.called) : one.name}</span>
                  <span className={`block text-xs ${MUTED}`}>{one.formats}</span>
                </span>
                <span className={MUTED}>
                  <IconChevronRight className="size-4 rtl:-scale-x-100" />
                </span>
              </button>
            </li>
          ))}
        </ul>
      </Section>

      <Section title={t('core.import.no_file')}>
        <div className="grid gap-4 p-4 sm:grid-cols-2">
          <div className="space-y-2">
            <p className="text-sm font-medium">{t('core.import.model')}</p>
            <p className={`text-sm ${MUTED}`}>{t('core.import.model_help')}</p>
            <Button onClick={() => setModel(true)}>{t('core.import.model_download')}</Button>
          </div>
          <div className="space-y-2">
            <p className="text-sm font-medium">{t('core.import.plan')}</p>
            <p className={`text-sm ${MUTED}`}>{t('core.import.plan_help')}</p>
            <Button onClick={() => setPlan(true)}>{t('core.import.plan_open')}</Button>
          </div>
        </div>
      </Section>

      {past.length > 0 && (
        <Section title={t('core.import.past', { days })}>
          <ul className="divide-y divide-[var(--border-subtle)]">
            {past.map((one) => (
              <li key={one.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-sm">
                <span className="min-w-0 flex-1 basis-60">
                  <bdi className="block font-medium break-all">{one.file}</bdi>
                  <span className={MUTED}>
                    {countsText(one.counts)} · {formatDateTime(one.at, zone)}
                  </span>
                </span>
                {one.undone ? (
                  <span className={MUTED}>{t('core.import.undone_short')}</span>
                ) : (
                  <Button variant="ghost" onClick={() => setUndoing(one)}>
                    {t('core.import.undo')}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      {tool && (
        <Drawer title={tool.called ? t(tool.called) : (tool.name ?? '')} onClose={() => setTool(undefined)}>
          <div className="space-y-5 text-sm">
            <div>
              <h3 className="font-medium">{t('core.import.how')}</h3>
              <ol className="mt-2 list-decimal space-y-1.5 ps-5">
                {t(tool.steps)
                  .split('\n')
                  .map((step) => (
                    <li key={step}>{step}</li>
                  ))}
              </ol>
              {tool.note && <p className={`mt-3 ${MUTED}`}>{t(tool.note)}</p>}
            </div>
            <div>
              <h3 className="font-medium">{t('core.import.lost')}</h3>
              <p className="mt-2">{t(tool.lost)}</p>
              <p className="mt-2">{t('core.import.lost_always')}</p>
            </div>
            <Button
              onClick={() => {
                setTool(undefined);
                input.current?.click();
              }}
            >
              {t('core.import.choose')}
            </Button>
          </div>
        </Drawer>
      )}
      {plan && <Plan onClose={() => setPlan(false)} />}
      {model && <Model kinds={kinds} asked={asked} onClose={() => setModel(false)} />}
      {undoing && (
        <Undo
          past={undoing}
          onClose={() => setUndoing(undefined)}
          onDone={() => router.reload({ only: ['past', 'kinds', 'clients'] })}
        />
      )}
    </div>
  );
}

/** What to ask from an AI, so that its answer is a file that the ERP reads. */
function Plan({ onClose }: { onClose: () => void }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const [said, setSaid] = useState('');
  const text = t('core.import.plan_prompt', { open: '{', close: '}' });
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setSaid(t('core.import.copied'));
    } catch {
      area.current?.select();
      setSaid(t('core.import.copy_yourself'));
    }
  };

  return (
    <Drawer
      title={t('core.import.plan_title')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" onClick={copy}>
            {t('core.import.copy')}
          </Button>
          <span role="status" className={`text-sm ${MUTED}`}>
            {said}
          </span>
        </>
      }
    >
      <div className="space-y-3 text-sm">
        <p>{t('core.import.plan_any')}</p>
        <p className={MUTED}>{t('core.import.plan_checked')}</p>
        <textarea
          ref={area}
          readOnly
          aria-label={t('core.import.plan_title')}
          value={text}
          className="h-[31rem] w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] p-3 font-mono text-xs leading-5"
        />
      </div>
    </Drawer>
  );
}

function Model({ kinds, asked, onClose }: { kinds: Kind[]; asked: string; onClose: () => void }) {
  const [key, setKey] = useState(asked);
  const kind = kinds.find((one) => one.key === key) ?? kinds[0];

  return (
    <Dialog title={t('core.import.model')} onClose={onClose}>
      <div className="space-y-4">
        <SelectField label={t('core.import.brings')} value={kind.key} onChange={(event) => setKey(event.target.value)}>
          {kinds.map((one) => (
            <option key={one.key} value={one.key}>
              {moduleText(`${one.texts}title`)}
            </option>
          ))}
        </SelectField>
        <div className="flex flex-wrap gap-2">
          <a href={`${kind.path}/import/model`} download className={LINK} onClick={() => setTimeout(onClose)}>
            {t('core.import.model_download')}
          </a>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
