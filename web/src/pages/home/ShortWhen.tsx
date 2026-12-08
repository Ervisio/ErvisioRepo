const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "always", style: "narrow" });
const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];

function narrow(d: Date) {
  const s = (d.getTime() - Date.now()) / 1000;
  const [unit, secs] = steps.find(([, n]) => Math.abs(s) >= n) ?? ["minute", 60];
  return rtf.format(Math.round(s / secs), unit);
}

/** Relative time in its narrow form, for rows and chips with little room. */
export function ShortWhen({ iso }: { iso: string }) {
  const d = new Date(iso);
  return (
    <time dateTime={iso} title={d.toLocaleString()}>
      {narrow(d)}
    </time>
  );
}
