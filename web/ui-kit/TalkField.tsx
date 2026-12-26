import { Suspense, lazy, useState } from 'react';

const load = () => import('./TalkEditor');
const TalkEditor = lazy(load);

export interface TalkPerson {
  id: string;
  name: string;
  role?: string;
}

/** Who a comment may call. */
export interface TalkCircle {
  sees: TalkPerson[];
  /** They do not see the record. The list says so, and nobody can choose them. */
  hidden: TalkPerson[];
  /** Whoever a call to everyone reaches. */
  all: string[];
}

export interface TalkFieldProps {
  /** Names the draft, which waits here while the person looks at other pages. */
  id: string;
  label: string;
  hint: string;
  /** The text of the button that sends it. */
  send: string;
  /** Where the editor starts. It keeps its own text after that. */
  start?: string;
  autoFocus?: boolean;
  /** The person who writes. They never call themselves. */
  me: string;
  /** Undefined while it is on its way. */
  circle?: TalkCircle;
  /** Who everyone is, such as the team of the project, and the record in the middle of a phrase. */
  crowd: string;
  thing: string;
  /** The person is about to write, and will need the circle. */
  onStart?: () => void;
  /** Sends the text, and answers with what went wrong, if anything did. */
  onSend: (html: string) => Promise<string | undefined>;
  onCancel?: () => void;
  /** Whether there is something that the person has not sent. */
  onWriting?: (writing: boolean) => void;
}

const drafts = new Map<string, string>();

/** What the person wrote and did not send, by the ID of the field. */
export const draftOf = (id: string) => drafts.get(id);
export function keepDraft(id: string, html: string) {
  if (html) drafts.set(id, html);
  else drafts.delete(id);
}

/** A field for a comment, which may call people with @. The editor comes only when someone is going to write. */
export function TalkField(props: TalkFieldProps) {
  const { id, label, hint, autoFocus = false, onStart } = props;
  const [open, setOpen] = useState(autoFocus || drafts.has(id));
  const [chosen, setChosen] = useState(false);
  const closed = (
    <button
      type="button"
      aria-label={label}
      onPointerEnter={() => void load()}
      onClick={() => {
        onStart?.();
        setChosen(true);
        setOpen(true);
      }}
      className="block w-full cursor-text truncate rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2.5 text-start text-sm leading-[1.6] text-[var(--text-secondary)] focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)]"
    >
      {hint}
    </button>
  );
  if (!open) return closed;

  return (
    <Suspense fallback={closed}>
      <TalkEditor {...props} autoFocus={autoFocus || chosen} onClose={() => setOpen(false)} />
    </Suspense>
  );
}
