import { useState } from 'react';
import { Avatar, ModuleIcon, Tag, t } from '../../../web/ui-kit';
import { plain } from './filters';
import { MUTED } from './look';
import { TONES } from './RecordCell';
import { optionText, type Option } from './types';

export const CHOICE =
  'flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 py-1.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-12';
export const CHECK = 'size-4 shrink-0 accent-[var(--accent-solid)]';

// Without a search, more choices than these would be hard to go through.
const FEW = 7;

interface ChoicesProps {
  label: string;
  options: Option[];
  value: string[];
  onChange: (value: string[]) => void;
}

/** Any of these choices, with a search when they are many. */
export function Choices({ label, options, value, onChange }: ChoicesProps) {
  const [search, setSearch] = useState('');
  const found = options.filter((option) => plain(optionText(option)).includes(plain(search)));

  return (
    <>
      {options.length > FEW && (
        <input
          type="search"
          aria-label={t('core.filters.find_in', { filter: label })}
          placeholder={t('core.filters.find')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
          className="mb-1.5 min-h-9 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] px-3 text-sm placeholder:text-[var(--text-secondary)] max-md:min-h-11"
        />
      )}
      {found.map((option) => (
        <label key={option.value} className={`${CHOICE} cursor-pointer`}>
          <input
            type="checkbox"
            className={CHECK}
            checked={value.includes(option.value)}
            onChange={(event) =>
              onChange(event.target.checked ? [...value, option.value] : value.filter((one) => one !== option.value))
            }
          />
          <Look option={option} />
        </label>
      ))}
      {options.length === 0 && <p className={`p-2.5 text-sm ${MUTED}`}>{t('core.filters.nothing')}</p>}
    </>
  );
}

function Look({ option }: { option: Option }) {
  const text = optionText(option);
  if (option.as === 'tag') return <Tag name={text} color={option.color} />;

  return (
    <>
      {option.as && option.as !== 'country' && option.as !== 'currency' && (
        <Avatar name={text} image={option.image} team={option.as === 'person'} square={option.as === 'client'} />
      )}
      {option.icon && <ModuleIcon name={option.icon} className={`size-[18px] shrink-0 ${TONES[option.tone ?? '']}`} />}
      <bdi className="min-w-0 break-words">{text}</bdi>
    </>
  );
}
