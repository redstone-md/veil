import { useGroupOptions } from '../api/queries';

/** Adds or takes away one group, keeping the order they were picked in. */
const toggle = (ids: readonly string[], id: string) =>
  ids.includes(id) ? ids.filter((g) => g !== id) : [...ids, id];

/** "Groups": a checkbox per group. The user's link carries every node of the ones checked. */
export function GroupsField({
  value,
  onChange,
}: {
  value: readonly string[];
  onChange: (next: string[]) => void;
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
              onChange={() => onChange(toggle(value, group.value))}
            />
            <span>{group.label}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
