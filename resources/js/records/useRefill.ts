import { useRef, useState } from 'react';
import { router, type InertiaFormProps } from '@inertiajs/react';
import { refill, type Values } from './fields';
import type { Field } from './types';

/**
 * The fields of a new record. When the person changes one that changes the others, such as the template, the
 * server says what the form is with it, in a prop of the page.
 */
export function useRefill(
  first: Field[],
  refills: string[] | null | undefined,
  form: InertiaFormProps<Values>,
  prop: 'fields' | 'form' | 'children' = 'fields',
) {
  // What the server said, and the same fields with what the person wrote, for those that keep their own text.
  const [known, setKnown] = useState({ said: first, fields: first });
  const names = refills ?? [];
  // The person may write while the server answers.
  const latest = useRef(form.data);

  const change = (name: string, value: string[]) => {
    const now = { ...latest.current, [name]: value };
    latest.current = now;
    form.setData(now);
    if (!names.includes(name)) return;
    const url = new URL(window.location.href);
    if (prop !== 'fields') url.searchParams.set('new', '1');
    // One that follows this one starts again, so the server decides it.
    const follows = (one: string) => known.said.some((field) => field.name === one && field.follows === name);
    for (const one of names) {
      if (one in now && !follows(one)) url.searchParams.set(one, now[one]?.[0] ?? '');
      else url.searchParams.delete(one);
    }
    router.visit(url, {
      only: [prop],
      preserveState: true,
      preserveScroll: true,
      preserveUrl: true,
      onSuccess: ({ props }) => {
        const said = (prop === 'children' ? (props.children as { form?: Field[] })?.form : props[prop]) as
          | Field[]
          | undefined;
        if (!said) return;
        const values = refill(known.said, said, latest.current, names, name);
        latest.current = values;
        form.setData(values);
        setKnown({ said, fields: said.map((field) => ({ ...field, value: values[field.name] })) });
      },
    });
  };

  return { fields: known.fields, change };
}
