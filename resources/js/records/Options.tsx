import { currentLocale, moduleText } from '../../../web/ui-kit';
import { optionText, type Option } from './types';

/** The options of a select, under the titles of their groups. */
export function Options({ options }: { options: Option[] }) {
  if (options.some((option) => option.as === 'country')) options = byName(options);
  const groups = [...new Set(options.map((option) => option.group ?? ''))];

  return groups.map((group) => {
    const own = options
      .filter((option) => (option.group ?? '') === group)
      .map((option) => (
        <option key={option.value} value={option.value}>
          {optionText(option)}
        </option>
      ));

    return group ? (
      <optgroup key={group} label={moduleText(group)}>
        {own}
      </optgroup>
    ) : (
      own
    );
  });
}

/** Countries come by their codes, and people look for them by their names. What is no country stays first. */
export const byName = (options: Option[]): Option[] =>
  options.toSorted(
    (a, b) =>
      Number(a.as === 'country') - Number(b.as === 'country') ||
      (a.as === 'country' ? optionText(a).localeCompare(optionText(b), currentLocale()) : 0),
  );
