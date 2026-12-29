export interface AgencyMarkProps {
  name: string;
  /** The address of the symbol. The first letters take its place without one. */
  image?: string;
  large?: boolean;
}

/** The symbol of the agency beside its name, which must be on the screen too: screen readers skip the symbol. */
export function AgencyMark({ name, image, large = false }: AgencyMarkProps) {
  const size = large ? 'size-14 text-xl' : 'size-7 text-xs';
  if (image) return <img src={image} alt="" className={`${size} shrink-0 rounded-md object-contain`} />;

  return (
    <span
      aria-hidden="true"
      className={`${size} inline-flex shrink-0 items-center justify-center rounded-md [background:var(--accent-fill)] font-semibold text-[var(--accent-on-fill)]`}
    >
      {name.slice(0, 2).toUpperCase()}
    </span>
  );
}
