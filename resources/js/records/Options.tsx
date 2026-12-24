import { moduleText } from '../../../web/ui-kit';
import { optionText, type Option } from './types';

/** The options of a select, under the titles of their groups. */
export function Options({ options }: { options: Option[] }) {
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
