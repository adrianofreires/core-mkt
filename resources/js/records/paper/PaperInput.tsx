import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  IconPlus,
  Notice,
  PaperWriter,
  leftBraces,
  moduleText,
  t,
  type PaperHandle,
} from '../../../../web/ui-kit';
import { RecordInput } from '../CustomInputs';
import { H2, MUTED } from '../look';
import type { Field } from '../types';
import { FieldsDrawer, FieldsPanel } from './FieldsPanel';
import { PasteDrawer } from './PasteDrawer';
import { Sheets } from './Sheets';
import { WayButtons, type Way } from './WayButtons';
import { load, type Letter, type PaperPage } from './paper';

/** sdk.PaperForm. */
export type PaperForm = Omit<Letter, 'body'>;

interface PaperInputProps {
  field: Field;
  error?: string;
  onChange: (text: string) => void;
}

/** The text of a template, with a preview that takes the data of a record that exists. */
export function PaperInput({ field, error, onChange }: PaperInputProps) {
  const form = field.paper!;
  const [way, setWay] = useState<Way>('write');
  const [start, setStart] = useState({ body: field.value?.[0] ?? '', round: 0 });
  const [now, setNow] = useState(start.body);
  const [open, setOpen] = useState<'' | 'paste' | 'fields'>('');
  const [record, setRecord] = useState('');
  const [page, setPage] = useState<PaperPage>();
  const [failed, setFailed] = useState(false);
  const editor = useRef<PaperHandle>(null);
  const saved = useRef<string>(undefined);
  const braces = useMemo(() => leftBraces(now), [now]);
  // The templates of a module are for the records that its list has.
  const home = field.source ?? '';

  useEffect(() => {
    if (!record) return setPage(undefined);
    let gone = false;
    setFailed(false);
    load<PaperPage>(`${home}/${record}/paper`)
      .then((answer) => !gone && setPage(answer))
      .catch(() => !gone && setFailed(true));

    return () => {
      gone = true;
    };
  }, [home, record]);

  const letter = useMemo(() => ({ ...(page ?? form), body: now }), [page, form, now]);
  // The editor writes some things in another way, which is no change.
  const change = (html: string) => {
    setNow(html);
    onChange(html === saved.current ? (field.value?.[0] ?? '') : html);
  };

  return (
    <section className="space-y-4 text-start">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className={`me-2 ${H2}`}>{moduleText(field.label)}</h3>
        <WayButtons way={way} onChange={setWay} />
        <Button variant="ghost" onClick={() => setOpen('paste')}>
          {t('core.paper.start_paste')}
        </Button>
      </div>
      {error && <Notice tone="danger">{error}</Notice>}
      {braces.length > 0 && (
        <Notice tone="warning">
          {t('core.paper.left_braces', { count: braces.length, names: braces.join(', ') })}
        </Notice>
      )}
      <div hidden={way !== 'write'}>
        <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_17rem]">
          <PaperWriter
            key={start.round}
            handle={editor}
            label={moduleText(field.label)}
            value={start.body}
            fields={form.fields}
            numbers={form.look.numbers}
            clause={form.clause}
            extra={
              <Button className="min-h-9 max-md:min-h-11 xl:hidden" onClick={() => setOpen('fields')}>
                <IconPlus className="size-4" />
                {t('core.paper.insert')}
              </Button>
            }
            onStart={(html) => {
              if (start.round === 0) saved.current = html;
            }}
            onChange={change}
          />
          <div className="xl:sticky xl:top-19 xl:flex xl:max-h-[calc(100dvh-10rem)] xl:flex-col">
            <FieldsPanel fields={form.fields} values={false} onPick={(one) => editor.current?.insert(one)} />
          </div>
        </div>
      </div>
      {way === 'preview' && (
        <div className="space-y-4">
          <div className="max-w-sm">
            <RecordInput
              field={{ ...field, name: 'record', source: `${home}/paper-records` }}
              label={t('core.paper.with')}
              hint={t('core.paper.with_help')}
              value={record ? [record] : []}
              onChange={([id = '']) => setRecord(id)}
            />
          </div>
          {failed && <Notice tone="danger">{t('core.paper.failed')}</Notice>}
          {!now && <p className={`text-sm ${MUTED}`}>{t('core.paper.none')}</p>}
          {now && <Sheets letter={letter} code={page?.code} state={page?.state} />}
        </div>
      )}
      {open === 'paste' && (
        <PasteDrawer
          letter={form}
          replaces={!!now}
          onUse={(html) => {
            setStart({ body: html, round: start.round + 1 });
            setNow(html);
            onChange(html);
            setWay('write');
            setOpen('');
          }}
          onClose={() => setOpen('')}
        />
      )}
      {open === 'fields' && (
        <FieldsDrawer
          fields={form.fields}
          values={false}
          onPick={(one) => {
            setOpen('');
            requestAnimationFrame(() => editor.current?.insert(one));
          }}
          onClose={() => setOpen('')}
        />
      )}
    </section>
  );
}
