import { test } from "node:test";
import assert from "node:assert/strict";
import { countMonitors, readVitals, ctxLevel, shortTokens, ctxTooltip, plural } from "../mods/devkit-agents/vitals.js";

const now = 1_800_000_000_000;

test("countMonitors keeps monitors before their deadline and those without one", () => {
  assert.equal(countMonitors(`0,${now + 1},${now}`, now), 2);
  assert.equal(countMonitors(`${now - 5}`, now), 0);
  assert.equal(countMonitors("0", now), 1);
});

test("countMonitors ignores what is not a deadline", () => {
  assert.equal(countMonitors("", now), 0);
  assert.equal(countMonitors(undefined, now), 0);
  assert.equal(countMonitors(`abc,-5,1.5,,${now + 1}`, now), 1);
});

test("readVitals reads every label", () => {
  const v = readVitals({
    "vitals.ctx": "42",
    "vitals.tokens": "420000",
    "vitals.window": "1000000",
    "vitals.subagents": "2",
    "vitals.monitors": `0,${now + 60_000}`,
    "herdr.space": "sp1",
  }, now);
  assert.deepEqual(v, { ctx: { pct: 42, tokens: 420000, window: 1000000, compactAt: null }, subagents: 2, monitors: 2 });
});

test("readVitals is null when the labels say nothing", () => {
  assert.equal(readVitals(null, now), null);
  assert.equal(readVitals(undefined, now), null);
  assert.equal(readVitals({}, now), null);
  assert.equal(readVitals({ "herdr.space": "sp1" }, now), null);
  assert.equal(readVitals({ "vitals.monitors": `${now - 1}` }, now), null);
  assert.equal(readVitals({ "vitals.subagents": "0" }, now), null);
});

test("readVitals shows counts without a context reading", () => {
  assert.deepEqual(readVitals({ "vitals.subagents": "1" }, now), { ctx: null, subagents: 1, monitors: 0 });
});

test("readVitals tolerates bad values", () => {
  const v = readVitals({ "vitals.ctx": "250", "vitals.tokens": "x", "vitals.subagents": "-1" }, now);
  assert.deepEqual(v, { ctx: { pct: 100, tokens: null, window: null, compactAt: null }, subagents: 0, monitors: 0 });
  assert.equal(readVitals({ "vitals.ctx": "4.2" }, now), null);
});

test("ctxLevel", () => {
  assert.equal(ctxLevel(0), "ok");
  assert.equal(ctxLevel(59), "ok");
  assert.equal(ctxLevel(60), "warn");
  assert.equal(ctxLevel(79), "warn");
  assert.equal(ctxLevel(80), "high");
  assert.equal(ctxLevel(100), "high");
});

test("shortTokens", () => {
  assert.equal(shortTokens(950), "950");
  assert.equal(shortTokens(42_400), "42k");
  assert.equal(shortTokens(200_000), "200k");
  assert.equal(shortTokens(1_000_000), "1M");
  assert.equal(shortTokens(1_500_000), "1.5M");
});

test("readVitals reads where compaction runs", () => {
  const v = readVitals({ "vitals.ctx": "50", "vitals.tokens": "183500", "vitals.window": "1000000", "vitals.compact": "367000" }, now);
  assert.deepEqual(v.ctx, { pct: 50, tokens: 183500, window: 1000000, compactAt: 367000 });
});

test("ctxTooltip", () => {
  assert.equal(ctxTooltip({ pct: 42, tokens: 420_000, window: 1_000_000, compactAt: null }), "420k of 1M tokens (42%)");
  assert.equal(ctxTooltip({ pct: 42, tokens: null, window: null, compactAt: null }), "42% of the context window");
  assert.equal(ctxTooltip({ pct: 50, tokens: 183_500, window: 1_000_000, compactAt: 367_000 }), "184k of ~367k before compacting (50%) · 1M window");
  assert.equal(ctxTooltip({ pct: 50, tokens: 183_500, window: null, compactAt: 367_000 }), "184k of ~367k before compacting (50%)");
  assert.equal(ctxTooltip({ pct: 50, tokens: null, window: null, compactAt: 367_000 }), "50% of the way to compacting");
});

test("plural", () => {
  assert.equal(plural(1, "subagent"), "1 subagent");
  assert.equal(plural(2, "monitor"), "2 monitors");
});
