import { useEffect, useRef, useState } from "react";
import { Icon } from "./Icon.tsx";

/** The search of a toolbar: it filters while one types, `delay` milliseconds after the last key (0 for a list that is already here). */
export function SearchField({ value, label, placeholder, delay = 300, maxLength = 200, onChange }: {
  value: string;
  label: string;
  placeholder?: string;
  delay?: number;
  maxLength?: number;
  onChange: (value: string) => void;
}) {
  const [text, setText] = useState(value);
  const [seen, setSeen] = useState(value);
  if (seen !== value) {
    // Changed from outside: a step back, the filters taken away.
    setSeen(value);
    if (text.trim() !== value.trim()) setText(value);
  }
  const send = useRef(onChange);
  useEffect(() => {
    send.current = onChange;
  });
  useEffect(() => {
    if (text.trim() === value.trim()) return;
    const timer = window.setTimeout(() => send.current(text.trim()), delay);
    return () => window.clearTimeout(timer);
  }, [text, value, delay]);
  return (
    <label className="ui-find">
      <Icon name="search" />
      <input type="search" value={text} placeholder={placeholder ?? label} aria-label={label} maxLength={maxLength} autoComplete="off" spellCheck={false} onChange={(e) => setText(e.target.value)} />
    </label>
  );
}

/** A filter that is on, in a toolbar: pressing it takes it away. */
export function FilterTag({ label, remove, onRemove }: { label: string; remove: string; onRemove: () => void }) {
  return (
    <button type="button" className="ui-tag" aria-label={remove} title={remove} onClick={onRemove}>
      <span>{label}</span>
      <Icon name="x" />
    </button>
  );
}
