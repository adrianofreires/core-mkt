import { Suspense, lazy, type ReactNode, type Ref } from 'react';
import type { PaperField, PaperLook } from './paper';

const PaperEditor = lazy(() => import('./PaperEditor'));

export interface PaperHandle {
  /** Puts a field where the cursor is. */
  insert: (field: PaperField) => void;
}

export interface PaperWriterProps {
  label: string;
  /** Where the editor starts. It keeps its own text after that. */
  value: string;
  fields: PaperField[];
  numbers: PaperLook['numbers'];
  /** How the heading of a clause starts, with {number}. */
  clause: string;
  /** At the end of the bar, such as a button that opens the fields on a phone. */
  extra?: ReactNode;
  handle?: Ref<PaperHandle>;
  /** How the editor writes the value that it started with, to know whether something changed. */
  onStart: (html: string) => void;
  onChange: (html: string) => void;
}

/** The editor of the text of a document: sdk.Paper. PaperEditor is the only file that knows which editor this is. */
export function PaperWriter(props: PaperWriterProps) {
  return (
    <Suspense
      fallback={<div className="h-96 rounded-lg border border-[var(--border-strong)] bg-[var(--surface-base)]" />}
    >
      <PaperEditor {...props} />
    </Suspense>
  );
}
