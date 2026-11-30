/** A row of mutually exclusive options, announced as a radio group. */
export function Segmented<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="segmented" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === value} aria-pressed={o.value === value} onClick={() => onChange(o.value)} style={{ fontFamily: "var(--font-ui)" }}>
          {o.label}
        </button>
      ))}
    </div>
  );
}
