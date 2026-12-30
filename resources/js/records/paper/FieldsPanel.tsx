import { useState } from 'react';
import { Drawer, isEmptyField, moduleText, paperFieldName, t, type PaperField } from '../../../../web/ui-kit';
import { CARD, GROUP, H2, INPUT, MUTED } from '../look';

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

interface FieldsProps {
  fields: PaperField[];
  /** Shows below each one what it has in the record. */
  values: boolean;
  onPick: (field: PaperField) => void;
}

/** The fields that a text may take. Each one goes where the cursor is. */
export function FieldsPanel(props: FieldsProps) {
  return (
    <section className={`${CARD} flex min-h-0 flex-col p-5 max-xl:hidden`}>
      <h2 className={H2}>{t('core.paper.fields')}</h2>
      <p className={`mt-1 text-xs ${MUTED}`}>
        {t(props.values ? 'core.paper.fields_values' : 'core.paper.fields_help')}
      </p>
      <FieldList {...props} />
    </section>
  );
}

/** The same list where there is no room beside the text. */
export function FieldsDrawer({ onClose, ...props }: FieldsProps & { onClose: () => void }) {
  return (
    <Drawer title={t('core.paper.insert')} onClose={onClose}>
      <FieldList {...props} />
    </Drawer>
  );
}

function FieldList({ fields, values, onPick }: FieldsProps) {
  const [search, setSearch] = useState('');
  const found = fields.filter((field) => plain(paperFieldName(field)).includes(plain(search.trim())));
  const groups = [...new Set(found.map(({ group }) => group))];

  return (
    <>
      <input
        type="search"
        aria-label={t('core.paper.find_field')}
        placeholder={t('core.paper.find_field')}
        value={search}
        onChange={(event) => setSearch(event.target.value)}
        className={`mt-3 w-full max-md:h-11 ${INPUT}`}
      />
      <div className="-mx-2 mt-2 min-h-0 flex-1 overflow-y-auto">
        {groups.map((group) => (
          <section key={group} className="pt-3 first:pt-1">
            <h3 className={`px-2 pb-1 ${GROUP}`}>{moduleText(group)}</h3>
            <ul>
              {found
                .filter((field) => field.group === group)
                .map((field) => (
                  <li key={field.name}>
                    <button
                      type="button"
                      // The text keeps its cursor.
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => onPick(field)}
                      className="block w-full rounded-md px-2 py-1.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
                    >
                      <bdi className="block break-words">{paperFieldName(field)}</bdi>
                      {values && <About field={field} />}
                    </button>
                  </li>
                ))}
            </ul>
          </section>
        ))}
        {found.length === 0 && <p className={`p-2 text-sm ${MUTED}`}>{t('core.paper.no_field')}</p>}
      </div>
    </>
  );
}

function About({ field }: { field: PaperField }) {
  const empty = isEmptyField(field);
  if (empty && !field.unused) {
    return <span className="block text-xs text-[var(--status-warning)]">{t('core.paper.empty')}</span>;
  }

  return (
    <span className={`line-clamp-2 text-xs break-words ${MUTED}`}>
      {empty ? t('core.paper.not_for_this') : field.block ? t('core.paper.as_block') : field.value}
    </span>
  );
}
