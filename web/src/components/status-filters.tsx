import styles from "./status-filters.module.css";

type StatusOption<Key extends string> = {
  value: Key;
  label: string;
  count: number;
  tone?: "good" | "bad" | "live" | "waiting";
};

export function StatusFilters<Key extends string>({ label, options, value, onChange }: {
  label: string;
  options: StatusOption<Key>[];
  value: Key;
  onChange: (next: Key) => void;
}) {
  return <div className={styles.filters} role="group" aria-label={label}>
    {options.map(option => <button key={option.value} type="button" aria-pressed={option.value === value}
      data-tone={option.tone} onClick={() => onChange(option.value === value ? options[0].value : option.value)}>
      {option.label}<span>{option.count}</span>
    </button>)}
  </div>;
}
