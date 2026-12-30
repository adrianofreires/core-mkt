import { useRef, useState, type ReactNode } from 'react';
import {
  Button,
  FormatField,
  Notice,
  checkNumber,
  moduleText,
  numberKey,
  t,
  type Format,
  type TextFieldProps,
} from '../../../web/ui-kit';
import { FoundCompany } from './FoundCompany';
import { ask, fill, kindOf, placeOf, type Detail, type Details, type Finding, type Pack } from './country';

/** The numbers of a form that the country checks. */
export type Numbered = 'document' | 'postalCode';
type Values = Details & { document: string };

interface Numbers {
  pack?: Pack;
  /** What the form has now. */
  data: Values;
  /** The numbers that the server has: one that was already wrong may stay. */
  had: Record<Numbered, string>;
  /** Changes these fields and keeps the others as they are when it runs, which may be after an answer. */
  set: (part: Partial<Values>) => void;
}

/** The number of a company and a postal code, which a Country Pack checks and may look up to fill in the rest. */
export function useNumbers({ pack, data, had, set }: Numbers) {
  /** What the answer of a service filled in, or what to say about it. */
  const [company, setCompany] = useState<{ found: Finding; part: Partial<Details> }>();
  const [says, setSays] = useState<Partial<Record<Numbered, string>>>({});
  const [asking, setAsking] = useState<Numbered>();
  // A person sees that a number is wrong when they leave it, and not while they write.
  const [left, setLeft] = useState<Partial<Record<Numbered, boolean>>>({});
  // An answer that comes after the person changed the number is of another one.
  const turn = useRef(0);
  const latest = useRef(data);
  latest.current = data;
  const forget = () => {
    turn.current++;
    setCompany(undefined);
    setSays({});
    setAsking(undefined);
  };
  const look = async (name: Numbered, format: Format) => {
    forget();
    setAsking(name);
    const mine = turn.current;
    const { result, found } = await ask(pack!.code, kindOf(format), data[name]);
    if (mine !== turn.current) return;
    setAsking(undefined);
    const now = latest.current;
    if (result !== 'found') {
      setSays({
        [name]: result === 'missing' ? moduleText(`${format.label}_missing`) : t(`core.lookup.${result}`),
      });
    } else if (name === 'document') {
      const part = fill(found, now);
      setCompany({ found, part });
      set(part);
    } else {
      set(placeOf(found));
      setSays({
        postalCode: !found.street
          ? moduleText(`${format.label}_partial`)
          : now.number
            ? t('core.lookup.address_filled')
            : moduleText(`${format.label}_filled`),
      });
    }
  };
  /** A number with its marks, its error, and the button that looks it up. */
  const field = (
    name: Numbered,
    format: Format,
    {
      onChange,
      ...shared
    }: Omit<TextFieldProps, 'label' | 'value' | 'onChange'> & { onChange: (text: string) => void },
  ): ReactNode => {
    const now = data[name];
    const right = checkNumber(format, now) !== null;
    const same = numberKey(now) === numberKey(had[name]);
    const wrong = !!numberKey(now) && !right;

    return (
      <div className="flex items-start gap-2 max-sm:flex-wrap">
        <div className="min-w-0 flex-1 max-sm:basis-full">
          <FormatField
            label={moduleText(format.label)}
            {...shared}
            value={now}
            format={format}
            error={wrong && !same && left[name] ? moduleText(`${format.label}_wrong`) : shared.error}
            hint={wrong && same ? moduleText(`${format.label}_kept`) : shared.hint}
            onBlur={() => setLeft({ ...left, [name]: true })}
            onChange={(text) => {
              setLeft({ ...left, [name]: false });
              forget();
              onChange(text);
            }}
          />
        </div>
        {pack?.lookups.includes(kindOf(format)) && (
          <Button
            className="shrink-0 sm:mt-[26px]"
            disabled={!right || !!asking}
            onClick={() => void look(name, format)}
          >
            {asking === name ? t('core.lookup.busy_now') : moduleText(`${format.label}_find`)}
          </Button>
        )}
      </div>
    );
  };
  const undo = () => {
    // What the person changed after the answer is theirs.
    const back = Object.entries(company?.part ?? {}).filter(([name, value]) => data[name as Detail] === value);
    set(Object.fromEntries(back.map(([name]) => [name, ''])));
    setCompany(undefined);
  };

  return {
    field,
    forget,
    /** Shows what is wrong, as when somebody leaves both fields. */
    leave: () => setLeft({ document: true, postalCode: true }),
    /** What to say about the document, for an element with the role of status. */
    aboutDocument: (
      <>
        {says.document && <Notice tone="warning">{says.document}</Notice>}
        {company && (
          <FoundCompany
            found={company.found}
            filled={Object.keys(company.part) as Detail[]}
            now={data}
            names={pack?.postalCode ? { postalCode: moduleText(pack.postalCode.label) } : {}}
            onUse={set}
            onUndo={undo}
          />
        )}
      </>
    ),
    aboutPostalCode: says.postalCode,
  };
}
