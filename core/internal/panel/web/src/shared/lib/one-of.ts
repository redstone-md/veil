/**
 * The value typed as one of `values`, or undefined when it is none of them.
 * For what arrives as a plain string: Select and ToggleGroup values, form
 * fields and URL parameters.
 */
export function oneOf<const T extends string>(
  values: readonly T[],
  value: string | null | undefined,
): T | undefined {
  return values.find((v) => v === value);
}
