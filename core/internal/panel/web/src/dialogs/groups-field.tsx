import { useGroupOptions } from '../api/queries';

/** Adds or takes away one group, keeping the order they were picked in. */
const toggle = (ids: readonly string[], id: string) =>
  ids.includes(id) ? ids.filter((g) => g !== id) : [...ids, id];

/** Whether two lists name the same groups, in any order. */
export const sameGroups = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((id) => b.includes(id));

/**
 * "Groups": a checkbox per group, for a user or a node. With `required`,
 * the one group left checked cannot be unchecked.
 */
export function GroupsField({
  value,
  onChange,
  required,
}: {
  value: readonly string[];
  onChange: (next: string[]) => void;
  required?: boolean;
}) {
  const groups = useGroupOptions().data;
  return (
    <fieldset>
      <legend>Groups</legend>
      <div class="checks">
        {groups?.map((group) => (
          <label key={group.value} class="check">
            <input
              type="checkbox"
              checked={value.includes(group.value)}
              disabled={required && value.length === 1 && value[0] === group.value}
              onChange={() => onChange(toggle(value, group.value))}
            />
            <span>{group.label}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
