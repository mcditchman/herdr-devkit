// Reads the labels herdr-app-vitals' Claude Code hooks write on a terminal
// (see internal/vitals in the repo). No host calls here, so it runs under
// Node's test runner as well as in Herdr.

const LABEL = {
  ctx: "vitals.ctx",
  tokens: "vitals.tokens",
  window: "vitals.window",
  compact: "vitals.compact",
  subagents: "vitals.subagents",
  monitors: "vitals.monitors",
};

// A label's whole non-negative number, or null.
function count(value) {
  if (typeof value !== "string" || !/^\d+$/.test(value)) return null;
  const n = Number(value);
  return Number.isSafeInteger(n) ? n : null;
}

// Monitors still running at `now` (ms): the label lists each one's deadline,
// 0 for none. A monitor can end with no hook to say so, so its deadline ends it.
export function countMonitors(value, now) {
  if (typeof value !== "string" || value === "") return 0;
  return value.split(",").filter((part) => {
    const deadline = count(part);
    return deadline !== null && (deadline === 0 || deadline > now);
  }).length;
}

// What a terminal's labels say, or null when they say nothing worth a line.
export function readVitals(labels, now) {
  if (!labels || typeof labels !== "object") return null;
  const pct = count(labels[LABEL.ctx]);
  const ctx = pct === null ? null : {
    pct: Math.min(pct, 100),
    tokens: count(labels[LABEL.tokens]),
    window: count(labels[LABEL.window]),
    // Where auto-compaction runs, which pct is a share of; null when it is off.
    compactAt: count(labels[LABEL.compact]),
  };
  const subagents = count(labels[LABEL.subagents]) ?? 0;
  const monitors = countMonitors(labels[LABEL.monitors], now);
  if (!ctx && subagents === 0 && monitors === 0) return null;
  return { ctx, subagents, monitors };
}

// How full the context is, for its color.
export function ctxLevel(pct) {
  if (pct >= 80) return "high";
  if (pct >= 60) return "warn";
  return "ok";
}

// Token counts the way people say them: 950, 42k, 1M, 1.5M.
export function shortTokens(n) {
  if (n >= 1_000_000) return `${trim(n / 1_000_000)}M`;
  if (n >= 1_000) return `${Math.round(n / 1_000)}k`;
  return String(n);
}

const trim = (x) => String(Math.round(x * 10) / 10);

export function ctxTooltip(ctx) {
  if (ctx.tokens === null) return ctx.compactAt ? `${ctx.pct}% of the way to compacting` : `${ctx.pct}% of the context window`;
  if (ctx.compactAt) {
    const window = ctx.window === null ? "" : ` · ${shortTokens(ctx.window)} window`;
    return `${shortTokens(ctx.tokens)} of ~${shortTokens(ctx.compactAt)} before compacting (${ctx.pct}%)${window}`;
  }
  if (ctx.window === null) return `${ctx.pct}% of the context window`;
  return `${shortTokens(ctx.tokens)} of ${shortTokens(ctx.window)} tokens (${ctx.pct}%)`;
}

export const plural = (n, one) => `${n} ${one}${n === 1 ? "" : "s"}`;
