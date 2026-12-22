// Reading of job log rows: workflow command markers ("::error::", "##[group]"), groups and terminal
// colours. Pure functions, no React.
import type { ActionsLogLine } from "../../api/actions.ts";

/** What a row is once its marker is read; hidden rows are runner plumbing nobody wants to see. */
export type RowKind = "text" | "command" | "error" | "warning" | "notice" | "debug" | "group" | "endgroup" | "hidden";
export type LogRow = { index: number; time: string; kind: RowKind; text: string; title?: string; file?: string };

const ESC = String.fromCharCode(27);
const BEL = String.fromCharCode(7);
const SGR = new RegExp(`${ESC}\\[([0-9;]*)m`, "g");
// Cursor moves and other control sequences, and OSC strings such as window titles and hyperlinks.
const OTHER = new RegExp(`${ESC}\\[[0-9;?]*[A-Za-ln-z]|${ESC}\\][^${BEL}${ESC}]*(?:${BEL}|${ESC}\\\\)`, "g");

const kinds = new Set<RowKind>(["error", "warning", "notice", "debug", "group", "endgroup", "command"]);
// The runner acts on these; what they set is not part of the output.
const plumbing = new Set(["set-output", "save-state", "add-matcher", "remove-matcher", "add-mask", "add-path", "set-env", "stop-commands", "echo"]);

const unescape = (s: string) => s.replace(/%0D/gi, "\r").replace(/%0A/gi, "\n").replace(/%3A/gi, ":").replace(/%2C/gi, ",").replace(/%25/g, "%");

export const stripAnsi = (s: string) => s.replace(OTHER, "").replace(SGR, "");

/** A progress bar rewrites its line with carriage returns: only the last state counts. */
function lastState(s: string): string {
  const t = s.replace(/\r+$/, "");
  return t.slice(t.lastIndexOf("\r") + 1);
}

export function parseRow(l: ActionsLogLine): LogRow {
  const row = (kind: RowKind, text: string, more?: Partial<LogRow>): LogRow => ({ index: l.index, time: l.time, kind, text, ...more });
  const plain = stripAnsi(l.content);
  const [, mark = "", marked = ""] = /^##\[([a-z]+)\]([\s\S]*)$/.exec(plain) ?? [];
  if (kinds.has(mark as RowKind)) return row(mark as RowKind, marked);
  const cmd = /^::([a-zA-Z-]+)(?: (.*?))?::([\s\S]*)$/.exec(plain);
  if (cmd) {
    const [, word = "", list = "", message = ""] = cmd;
    const name = word.toLowerCase();
    if (plumbing.has(name)) return row("hidden", "");
    if (kinds.has(name as RowKind)) {
      const props = new Map(list.split(",").map((p) => [p.slice(0, p.indexOf("=")).trim(), unescape(p.slice(p.indexOf("=") + 1))]));
      const at = props.get("file");
      return row(name as RowKind, unescape(message), {
        title: props.get("title") || undefined,
        file: at ? (props.get("line") ? `${at}:${props.get("line")}` : at) : undefined,
      });
    }
  }
  return row("text", lastState(l.content.replace(OTHER, "")));
}

export type LogGroup = { head: LogRow; rows: LogRow[] };
export type LogItem = LogRow | LogGroup;
export const isGroup = (i: LogItem): i is LogGroup => "head" in i;

/** Folds the rows between a group marker and its end (or the next group: they do not nest). */
export function foldGroups(rows: LogRow[]): LogItem[] {
  const out: LogItem[] = [];
  let open: LogGroup | undefined;
  for (const r of rows) {
    if (r.kind === "hidden") continue;
    if (r.kind === "group") {
      open = { head: r, rows: [] };
      out.push(open);
    } else if (r.kind === "endgroup") {
      open = undefined;
    } else if (open) {
      open.rows.push(r);
    } else {
      out.push(r);
    }
  }
  return out;
}

export type Span = { text: string; className?: string; color?: string };

// The eight terminal colours as classes that follow the theme (.ax-c1 … .ax-c7).
const basic = (n: number) => (n === 0 || n === 7 ? "" : `ax-c${n}`);
const cube = (n: number) => (n === 0 ? 0 : 55 + n * 40);

/** A colour of the 256 colour palette or a true colour, softened towards the text colour to stay readable. */
const mixed = (r: number, g: number, b: number) => `color-mix(in srgb, rgb(${r} ${g} ${b}) 75%, var(--ink))`;

function palette(n: number): { cls?: string; color?: string } {
  if (n < 16) return { cls: basic(n % 8) };
  if (n > 231) {
    const v = 8 + (n - 232) * 10;
    return { color: mixed(v, v, v) };
  }
  const i = n - 16;
  return { color: mixed(cube(Math.floor(i / 36)), cube(Math.floor(i / 6) % 6), cube(i % 6)) };
}

/** Splits a row at its colour escapes. Backgrounds are dropped: they seldom suit the page. */
export function ansiSpans(text: string): Span[] {
  if (!text.includes(ESC)) return [{ text }];
  const out: Span[] = [];
  let fg: { cls?: string; color?: string } = {};
  let bold = false;
  let dim = false;
  let italic = false;
  let underline = false;
  let at = 0;
  const push = (s: string) => {
    if (!s) return;
    const cls = [fg.cls, bold && "ax-b", dim && "ax-dim", italic && "ax-i", underline && "ax-u"].filter(Boolean).join(" ");
    out.push({ text: s, className: cls || undefined, color: fg.color });
  };
  for (const m of text.matchAll(SGR)) {
    push(text.slice(at, m.index));
    at = m.index + m[0].length;
    const codes = (m[1] || "0").split(";").map(Number);
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i] ?? 0;
      if (c === 0) {
        fg = {};
        bold = dim = italic = underline = false;
      } else if (c === 1) bold = true;
      else if (c === 2) dim = true;
      else if (c === 3) italic = true;
      else if (c === 4) underline = true;
      else if (c === 22) bold = dim = false;
      else if (c === 23) italic = false;
      else if (c === 24) underline = false;
      else if (c === 39) fg = {};
      else if (c >= 30 && c <= 37) fg = { cls: basic(c - 30) };
      else if (c >= 90 && c <= 97) fg = c === 90 ? { cls: "ax-dim" } : { cls: basic(c - 90) };
      else if (c === 38 || c === 48) {
        const next: typeof fg = codes[i + 1] === 5 ? palette(codes[i + 2] ?? 0) : { color: mixed(codes[i + 2] ?? 0, codes[i + 3] ?? 0, codes[i + 4] ?? 0) };
        i += codes[i + 1] === 5 ? 2 : 4;
        if (c === 38) fg = next;
      }
    }
  }
  push(text.slice(at));
  return out;
}
