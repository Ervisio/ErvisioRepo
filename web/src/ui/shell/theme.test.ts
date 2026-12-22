import assert from "node:assert/strict";
import { test } from "node:test";
import { parseTheme } from "./theme.ts";

test("parseTheme keeps the known themes and falls back to system", () => {
  assert.equal(parseTheme("oled"), "oled");
  assert.equal(parseTheme("grid"), "system");
  assert.equal(parseTheme(undefined), "system");
});
