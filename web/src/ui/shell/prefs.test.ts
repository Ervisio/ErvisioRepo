import assert from "node:assert/strict";
import { test } from "node:test";
import { parsePrefs } from "./prefs.ts";

test("parsePrefs keeps the known themes and falls back to system", () => {
  assert.equal(parsePrefs({ theme: "oled" }).theme, "black");
  assert.equal(parsePrefs({ theme: "grid" }).theme, "system");
  assert.equal(parsePrefs(undefined).theme, "system");
});
