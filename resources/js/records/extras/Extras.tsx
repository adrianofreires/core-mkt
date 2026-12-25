import { CARD } from '../look';
import type { Repeating } from '../repeat';
import { NoticesBox, type Following } from './NoticesBox';
import { Reminders } from './Reminders';
import { Repetition } from './Repetition';
import type { About } from './reminders';

interface ExtrasProps {
  id: string;
  address: string;
  texts: string;
  title: string;
  about: About;
  repeating?: Repeating;
  following?: Following;
}

/** What goes beside a record that is not of the record: reminders, its repetition, and its notices. */
export function Extras({ id, address, texts, title, about, repeating, following }: ExtrasProps) {
  const subject = { key: about.key, id, texts, due: about.due };

  return (
    <div className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      <Reminders about={subject} list={about.reminders} />
      {repeating && <Repetition address={address} texts={texts} title={title} repeating={repeating} />}
      {following && <NoticesBox about={subject} address={address} following={following} muted={about.muted} />}
    </div>
  );
}
