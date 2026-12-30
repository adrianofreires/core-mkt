import { useMemo, useState } from 'react';
import { Button, Drawer, moduleText, paperFieldName, t, type PaperField } from '../../../../web/ui-kit';
import { H2, INPUT, MUTED } from '../look';
import { fromHTML, fromText, guess, namesIn, replaceNames } from './paste';
import { Sheets } from './Sheets';
import type { Letter } from './paper';

interface PasteDrawerProps {
  letter: Omit<Letter, 'body'>;
  /** The text that is there goes away. */
  replaces: boolean;
  onUse: (html: string) => void;
  onClose: () => void;
}

/** Brings a contract that somebody already has. The browser reads it, and nothing is saved until the person says so. */
export function PasteDrawer({ letter, replaces, onUse, onClose }: PasteDrawerProps) {
  const [typed, setTyped] = useState('');
  // What came with its looks. Then the box shows it in place of the plain text.
  const [html, setHTML] = useState('');
  const [chosen, setChosen] = useState<Record<string, string>>({});
  const { fields } = letter;
  const body = useMemo(() => html || (typed.trim() ? fromText(typed) : ''), [html, typed]);
  const names = useMemo(() => namesIn(body), [body]);
  const matched = Object.fromEntries(names.map(({ name }) => [name, chosen[name] ?? guess(name, fields)]));
  const done = useMemo(() => replaceNames(body, matched, fields), [body, JSON.stringify(matched), fields]);
  const drawn = useMemo(
    () => ({ ...letter, body: done, look: { ...letter.look, place: 'none' as const, footer: '' } }),
    [letter, done],
  );

  return (
    <Drawer
      title={t('core.paper.paste')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={!body} onClick={() => onUse(done)}>
            {t('core.paper.paste_use')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-6">
        <div className="space-y-1.5">
          <label htmlFor="paper-paste" className="block text-sm font-medium">
            {t('core.paper.paste_here')}
          </label>
          {html ? (
            <Button
              onClick={() => {
                setHTML('');
                setTyped('');
                setChosen({});
              }}
            >
              {t('core.paper.paste_again')}
            </Button>
          ) : (
            <textarea
              id="paper-paste"
              autoFocus
              rows={8}
              aria-describedby="paper-paste-help"
              value={typed}
              onChange={(event) => setTyped(event.target.value)}
              onPaste={(event) => {
                const rich = event.clipboardData.getData('text/html');
                const read = rich && !typed.trim() ? fromHTML(rich) : '';
                if (!read) return;
                event.preventDefault();
                setHTML(read);
              }}
              className={`w-full ${INPUT}`}
            />
          )}
          <p id="paper-paste-help" className={`text-xs ${MUTED}`}>
            {t('core.paper.paste_help')} {replaces && t('core.paper.paste_replaces')}
          </p>
        </div>
        {names.length > 0 && (
          <section className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
            <div className="space-y-1">
              <h3 className={H2}>{t('core.paper.names')}</h3>
              <p className={`text-xs ${MUTED}`}>{t('core.paper.names_help')}</p>
            </div>
            <ul className="space-y-3">
              {names.map(({ name, count }) => (
                <li key={name} className="grid items-center gap-1.5 sm:grid-cols-2 sm:gap-3">
                  <span className="min-w-0 text-sm break-words">
                    <bdi className="font-mono text-[13px]">
                      {name.includes(' ') ? `{${name.split(' ').join('} {')}}` : `{${name}}`}
                    </bdi>
                    {count > 1 && <span className={`ms-2 text-xs ${MUTED}`}>{t('core.paper.times', { count })}</span>}
                  </span>
                  <select
                    aria-label={t('core.paper.name_becomes', { name })}
                    value={matched[name]}
                    onChange={(event) => setChosen({ ...chosen, [name]: event.target.value })}
                    className={`w-full max-md:h-11 ${INPUT}`}
                  >
                    <option value="">{t('core.paper.leave')}</option>
                    <FieldOptions fields={fields} />
                  </select>
                </li>
              ))}
            </ul>
          </section>
        )}
        {body && (
          <section className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
            <h3 className={H2}>{t('core.paper.paste_result')}</h3>
            <Sheets letter={drawn} />
          </section>
        )}
      </div>
    </Drawer>
  );
}

function FieldOptions({ fields }: { fields: PaperField[] }) {
  return [...new Set(fields.map(({ group }) => group))].map((group) => (
    <optgroup key={group} label={moduleText(group)}>
      {fields
        .filter((field) => field.group === group)
        .map((field) => (
          <option key={field.name} value={field.name}>
            {paperFieldName(field)}
          </option>
        ))}
    </optgroup>
  ));
}
