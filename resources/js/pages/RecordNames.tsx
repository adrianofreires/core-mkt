import { useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  IconButton,
  IconTrash,
  ModuleIcon,
  Notice,
  moduleText,
  t,
  type ModuleIconName,
} from '../../../web/ui-kit';
import { CARD, INPUT, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';
import { SaveBar } from '../settings/parts';

interface One {
  value: string;
  name: string;
  /** The records that have it keep it, and no other one gets it. */
  off: boolean;
  /** How many records have it. */
  used: number;
  /** The part of the list that has it, or nothing when the list has no parts. */
  group?: string;
  /** A new name has one only after it is saved. */
  icon?: ModuleIconName;
}

/** A part of the list, with the keys of its name and of what it is for. */
interface Part {
  value: string;
  label?: string;
  hint?: string;
}

interface NamesProps {
  list: One[];
  most: number;
  /** Where this page is, and saves. */
  address: string;
  /** The start of the keys of its texts. */
  about: string;
  /** What else the page turns on and off. The text of each one follows the kind of record, as in projects.task.x. */
  switches?: Switching[];
  /** The parts of the list, such as fixed and variable expenses. A name stays in its own. */
  groups?: Part[] | null;
  /** Whether the list may be empty. */
  optional?: boolean;
}

type Switching = {
  name: string;
  on: boolean;
};

const LONGEST = 40;
const plain = (name: string) => name.trim().toLocaleLowerCase();

/** The names that a field offers, such as the channels of tasks: sdk.ListEditor. */
export default function RecordNames(props: NamesProps) {
  const { list: saved, most, address, about, switches: turned = [], groups, optional } = props;
  const [list, setList] = useState(saved);
  const [switches, setSwitches] = useState(turned);
  const [stopping, setStopping] = useState<One>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  const texts = about.slice(0, about.lastIndexOf('.') + 1);
  const put = (value: string, part: Partial<One>) =>
    setList(list.map((one) => (one.value === value ? { ...one, ...part } : one)));
  const wrong = (one: One) => {
    if (!one.name.trim()) return t('core.lists.name_missing');
    const taken = list.some((other) => other.value !== one.value && plain(other.name) === plain(one.name));

    return taken ? moduleText(`${about}_taken`) : undefined;
  };
  const none = !optional && !list.some((one) => !one.off);
  const full = list.length >= most;
  const add = (name: string, group?: string) =>
    setList([...list, { value: `new-${Date.now()}`, name, off: false, used: 0, group }]);
  const save = () => {
    setBusy(true);
    const sent = (items: One[]) => items.map(({ value, name, off, group }) => ({ value, name, off, group }));
    router.put(
      address,
      { seen: sent(saved), items: sent(list), switches },
      {
        preserveScroll: true,
        preserveState: 'errors',
        onError: (errors) => setError(Object.values(errors)[0]),
        onFinish: () => setBusy(false),
      },
    );
  };

  const icons = saved.some((one) => one.icon);
  const names = (shown: One[]) => (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {shown.map((one) => {
        const problem = wrong(one);

        return (
          <li key={one.value} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 ps-3 pe-2">
            {icons && <ModuleIcon name={one.icon ?? 'share'} className="size-4 shrink-0" />}
            {one.off ? (
              <span className={`min-w-0 flex-1 px-3 text-start text-sm break-words sm:max-w-xs ${MUTED}`}>
                {one.name}
              </span>
            ) : (
              <input
                aria-label={t('core.lists.name', { name: one.name })}
                aria-invalid={!!problem}
                autoComplete="off"
                maxLength={LONGEST}
                value={one.name}
                onChange={(event) => put(one.value, { name: event.target.value })}
                className={`h-10 min-w-0 flex-1 max-md:h-11 sm:max-w-xs ${INPUT}`}
              />
            )}
            <span
              className={`text-start text-xs tabular-nums max-sm:order-last max-sm:basis-full sm:flex-1 ${icons ? 'max-sm:ps-10' : 'max-sm:ps-3'} ${MUTED}`}
            >
              {one.off
                ? t('core.lists.off')
                : one.used < 0 // Nobody counts them.
                  ? ''
                  : one.used
                    ? moduleText(`${about}_used`, { count: one.used })
                    : t('core.lists.unused')}
            </span>
            {one.off ? (
              <Button variant="ghost" onClick={() => put(one.value, { off: false })}>
                {t('core.lists.again')}
              </Button>
            ) : (
              <IconButton
                label={t('core.lists.remove', { name: one.name })}
                onClick={() =>
                  one.used ? setStopping(one) : setList(list.filter((other) => other.value !== one.value))
                }
              >
                <IconTrash />
              </IconButton>
            )}
            {problem && (
              <p role="alert" className={`basis-full text-start text-xs text-[var(--status-danger)] ${icons ? 'ps-10' : 'ps-3'}`}>
                {problem}
              </p>
            )}
          </li>
        );
      })}
    </ul>
  );

  return (
    <SettingsLayout help={moduleText(`${about}_help`)}>
      <div className="space-y-4">
        {error && <Notice tone="danger">{error}</Notice>}
        {switches.length > 0 && (
          <div className={`${CARD} space-y-4 p-5`}>
            {switches.map((one) => (
              <CheckboxField
                key={one.name}
                label={moduleText(`${texts}${one.name}`)}
                hint={moduleText(`${texts}${one.name}_about`)}
                checked={one.on}
                onChange={({ target }) =>
                  setSwitches(
                    switches.map((other) => (other.name === one.name ? { ...other, on: target.checked } : other)),
                  )
                }
              />
            ))}
          </div>
        )}
        {(groups?.length ? groups : [undefined]).map((group) => {
          const mine = group ? list.filter((one) => one.group === group.value) : list;
          const title = group?.label && moduleText(group.label);

          return (
            <section key={group?.value ?? ''} aria-label={title} className="space-y-3 pb-4 last:pb-0">
              {title && (
                <div className="space-y-1">
                  <h2 className="text-sm font-medium">{title}</h2>
                  {group.hint && <p className={`max-w-2xl text-sm ${MUTED}`}>{moduleText(group.hint)}</p>}
                </div>
              )}
              {mine.length > 0 && names(mine)}
              <NewName about={about} title={title} list={list} full={full} onAdd={(name) => add(name, group?.value)} />
            </section>
          );
        })}
        {none && (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {t('core.lists.one_stays')}
          </p>
        )}
        {full && (
          <p role="status" className={`text-xs ${MUTED}`}>
            {t('core.lists.limit', { count: most })}
          </p>
        )}
      </div>
      <SaveBar
        dirty={JSON.stringify([list, switches]) !== JSON.stringify([saved, turned])}
        ready={!none && !list.some(wrong)}
        busy={busy}
        onSave={save}
        onCancel={() => {
          setList(saved);
          setSwitches(turned);
          setError(undefined);
        }}
      />
      {stopping && (
        <Dialog title={t('core.lists.stop_question', { name: stopping.name })} onClose={() => setStopping(undefined)}>
          <p className="text-sm">{moduleText(`${about}_stop`, { count: stopping.used })}</p>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setStopping(undefined)}>
              {t('core.form.cancel')}
            </Button>
            <Button
              variant="danger"
              onClick={() => {
                put(stopping.value, { off: true });
                setStopping(undefined);
              }}
            >
              {t('core.lists.stop')}
            </Button>
          </div>
        </Dialog>
      )}
    </SettingsLayout>
  );
}

/** Adds a name to the list, or to one part of it. */
function NewName(props: { about: string; title?: string; list: One[]; full: boolean; onAdd: (name: string) => void }) {
  const { about, title, list, full, onAdd } = props;
  const [text, setText] = useState('');
  const label = moduleText(`${about}_new`);
  const twin = list.some((one) => plain(one.name) === plain(text));
  const add = () => {
    if (!text.trim() || twin || full) return;
    onAdd(text.trim());
    setText('');
  };

  return (
    <div className="space-y-2">
      <div className="flex gap-2">
        <input
          aria-label={title ? `${label}: ${title}` : label}
          placeholder={label}
          autoComplete="off"
          maxLength={LONGEST}
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return;
            event.preventDefault();
            add();
          }}
          className={`h-10 min-w-0 flex-1 max-md:h-11 sm:max-w-xs ${INPUT}`}
        />
        <Button disabled={!text.trim() || twin || full} onClick={add}>
          {t('core.lists.add')}
        </Button>
      </div>
      {twin && (
        <p role="status" className={`text-xs ${MUTED}`}>
          {moduleText(`${about}_taken`)}
        </p>
      )}
    </div>
  );
}
