#!/usr/bin/env node
// Analyse and rank every team and individual from a game's turn logs.
//
//   node analytics/analyse.mjs                 # newest game in analytics/logs
//   node analytics/analyse.mjs <game-folder>   # a specific game
//   node analytics/analyse.mjs <game-folder> --out <folder>
//
// Reads turns.csv and agents.csv (written by analytics/turnlog) and writes into
// <game-folder>/report/ (gitignored with the logs):
//   leaderboard.html    interactive chart: ranking over time, click a day to inspect it
//   team_summary.csv    final standings with detailed per-team numbers
//   agent_summary.csv   every individual ranked by game score
//   team_daily.csv      each team's numbers on every turn
//   monthly.csv         each team's mean score per month
// A text leaderboard is also printed to the terminal.

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const logRoot = process.env.TURN_LOG_DIR && process.env.TURN_LOG_DIR !== "off" ? process.env.TURN_LOG_DIR : path.join(here, "logs");

// ---------- input ----------
const args = process.argv.slice(2);
let gameDir = null;
let outDir = null;
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--out") outDir = args[++i];
  else if (args[i] === "-h" || args[i] === "--help") {
    console.log(fs.readFileSync(fileURLToPath(import.meta.url), "utf8").split("\n").slice(1, 17).map((l) => l.replace(/^\/\/ ?/, "")).join("\n"));
    process.exit(0);
  } else gameDir = args[i];
}
gameDir ??= newestGame(logRoot);
if (!gameDir) fail(`No game logs found in ${logRoot}. Play a game first, or pass a game folder.`);
outDir ??= path.join(gameDir, "report");
for (const f of ["turns.csv", "agents.csv"]) {
  if (!fs.existsSync(path.join(gameDir, f))) fail(`${path.join(gameDir, f)} is missing.`);
}

function newestGame(root) {
  if (!fs.existsSync(root)) return null;
  let best = null;
  for (const d of fs.readdirSync(root, { withFileTypes: true })) {
    const file = path.join(root, d.name, "turns.csv");
    if (!d.isDirectory() || !fs.existsSync(file)) continue;
    const t = fs.statSync(file).mtimeMs;
    if (!best || t > best.t) best = { dir: path.join(root, d.name), t };
  }
  return best?.dir ?? null;
}
function fail(msg) {
  console.error(msg);
  process.exit(1);
}

function parseCSV(text) {
  const rows = [];
  let row = [], field = "", quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"') {
        if (text[i + 1] === '"') { field += '"'; i++; } else quoted = false;
      } else field += c;
    } else if (c === '"') quoted = true;
    else if (c === ",") { row.push(field); field = ""; }
    else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      row.push(field); field = "";
      if (row.length > 1 || row[0] !== "") rows.push(row);
      row = [];
    } else field += c;
  }
  if (field !== "" || row.length) { row.push(field); rows.push(row); }
  const [header, ...body] = rows;
  return body.map((r) => Object.fromEntries(header.map((h, i) => [h, r[i] ?? ""])));
}

// ---------- load ----------
const agents = [];
for (const r of parseCSV(fs.readFileSync(path.join(gameDir, "agents.csv"), "utf8"))) {
  agents[+r.agent] = { id: +r.agent, team: +r.team, teamName: r.team_name, policy: r.policy, name: r.name };
}
const teamMap = new Map();
for (const a of agents) {
  if (!a) continue;
  if (!teamMap.has(a.team)) teamMap.set(a.team, { id: a.team, name: a.teamName || `Team ${a.team + 1}`, policy: a.policy, members: [] });
  teamMap.get(a.team).members.push(a.id);
}
const teams = [...teamMap.values()].sort((a, b) => a.id - b.id);
const teamIndex = new Map(teams.map((t, i) => [t.id, i]));
const T = teams.length;

// Later rows win, so a day logged twice after a server restart counts once.
const byTurn = new Map();
for (const r of parseCSV(fs.readFileSync(path.join(gameDir, "turns.csv"), "utf8"))) {
  const turn = +r.turn;
  if (!byTurn.has(turn)) byTurn.set(turn, { month: +r.month, day: +r.day, rows: new Map() });
  byTurn.get(turn).rows.set(+r.agent, {
    plot: +r.plot, alive: r.alive === "1", food: +r.food, mind: +r.mind, harvested: +r.harvested,
    eaten: +r.eaten, score: +r.score, exclusions: +r.exclusions, error: r.error === "1",
  });
}
const turnKeys = [...byTurn.keys()].sort((a, b) => a - b);
if (!turnKeys.length) fail("turns.csv has no rows yet.");
const N = turnKeys.length;

// ---------- per-agent running state ----------
const st = agents.map(() => ({
  month: null, monthScore: 0, monthExcl: 0, banked: 0, cum: 0, gain: 0, excl: 0, months: {},
  harvested: 0, eaten: 0, aliveDays: 0, errorDays: 0, mindSum: 0, foodSum: 0, days: 0, alive: true, bestDay: 0,
}));
const closeMonth = (s) => {
  if (s.month === null) return;
  s.banked += s.monthScore;
  s.excl += s.monthExcl;
  s.months[s.month] = s.monthScore;
};

const make = () => teams.map(() => new Array(N).fill(0));
const S = { mean: make(), gain: make(), alive: make(), lead: make(), rank: make(), food: make(), mind: make(), harvested: make(), eaten: make(), errors: make() };
const cls = make();
const best = make(); // [team][turn] = [agentId, cum]
const top = []; // [turn] = [[agentId, cum, gain], ...]
const turns = [];
const CLASSES = ["brilliant", "great", "best", "excellent", "good", "book", "inaccuracy", "mistake", "blunder"];
const accuracy = teams.map(() => 0);

turnKeys.forEach((key, i) => {
  const { month, day, rows } = byTurn.get(key);
  turns.push({ t: key, m: month, d: day });
  const sums = teams.map(() => ({ cum: 0, gain: 0, alive: 0, food: 0, mind: 0, harvested: 0, eaten: 0, errors: 0, best: null }));
  const everyone = [];
  for (const a of agents) {
    if (!a) continue;
    const s = st[a.id];
    const r = rows.get(a.id);
    if (r) {
      if (s.month !== month) {
        closeMonth(s);
        s.month = month; s.monthScore = 0; s.monthExcl = 0;
      }
      s.gain = r.score - s.monthScore;
      s.monthScore = r.score;
      s.monthExcl = r.exclusions;
      s.cum = s.banked + r.score;
      s.harvested += r.harvested; s.eaten += r.eaten;
      s.aliveDays += r.alive ? 1 : 0; s.errorDays += r.error ? 1 : 0;
      s.mindSum += r.mind; s.foodSum += r.food; s.days++;
      s.alive = r.alive;
      s.bestDay = Math.max(s.bestDay, s.gain);
      const x = sums[teamIndex.get(a.team)];
      x.alive += r.alive ? 1 : 0; x.food += r.food; x.mind += r.mind; x.harvested += r.harvested; x.eaten += r.eaten; x.errors += r.error ? 1 : 0;
    } else s.gain = 0;
    const x = sums[teamIndex.get(a.team)];
    x.cum += s.cum; x.gain += s.gain;
    if (!x.best || s.cum > x.best[1]) x.best = [a.id, round(s.cum)];
    everyone.push([a.id, round(s.cum), round(s.gain)]);
  }
  everyone.sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  top.push(everyone.slice(0, 5));

  teams.forEach((t, k) => {
    const n = t.members.length, x = sums[k];
    S.mean[k][i] = x.cum / n; S.gain[k][i] = x.gain / n; S.alive[k][i] = (100 * x.alive) / n;
    S.food[k][i] = x.food / n; S.mind[k][i] = x.mind / n; S.harvested[k][i] = x.harvested / n; S.eaten[k][i] = x.eaten / n;
    S.errors[k][i] = x.errors; best[k][i] = x.best;
  });
  const field = S.mean.reduce((a, s) => a + s[i], 0) / T;
  const order = teams.map((_, k) => k).sort((a, b) => S.mean[b][i] - S.mean[a][i] || a - b);
  order.forEach((k, r) => { S.rank[k][i] = r + 1; S.lead[k][i] = S.mean[k][i] - field; });

  // chess.com-style move quality: each team's daily gain against the best and worst team that day.
  const gains = teams.map((_, k) => S.gain[k][i]);
  const hi = Math.max(...gains), lo = Math.min(...gains), spread = hi - lo;
  const second = [...gains].sort((a, b) => b - a)[1] ?? hi;
  teams.forEach((t, k) => {
    const loss = spread < 1e-9 ? 0 : (hi - gains[k]) / spread;
    let c;
    if (spread < 1e-9) c = "book";
    else if (loss === 0) {
      const tookLead = S.rank[k][i] === 1 && i > 0 && S.rank[k][i - 1] !== 1;
      c = tookLead ? "brilliant" : (hi - second) / spread >= 0.5 ? "great" : "best";
    } else if (loss < 0.15) c = "excellent";
    else if (loss < 0.35) c = "good";
    else if (loss < 0.6) c = "inaccuracy";
    else if (loss < 0.85) c = "mistake";
    else c = "blunder";
    cls[k][i] = CLASSES.indexOf(c);
    accuracy[k] += 1 - loss;
  });
});
for (const s of st) closeMonth(s);

// ---------- summaries ----------
const months = [...new Set(turns.map((t) => t.m))];
const last = N - 1;
const finalOrder = teams.map((_, k) => k).sort((a, b) => S.rank[a][last] - S.rank[b][last]);

const monthly = months.map((m) => {
  const means = teams.map((t) => t.members.reduce((a, id) => a + (st[id].months[m] ?? 0), 0) / t.members.length);
  const win = means.indexOf(Math.max(...means));
  return { month: m, means, winner: win };
});

const teamSummary = finalOrder.map((k, place) => {
  const t = teams[k];
  const scores = t.members.map((id) => st[id].cum).sort((a, b) => a - b);
  const mean = avg(scores);
  const sd = Math.sqrt(avg(scores.map((v) => (v - mean) ** 2)));
  const bestId = t.members.reduce((a, id) => (st[id].cum > st[a].cum ? id : a), t.members[0]);
  const worstId = t.members.reduce((a, id) => (st[id].cum < st[a].cum ? id : a), t.members[0]);
  const days = t.members.reduce((a, id) => a + st[id].days, 0) || 1;
  const harvested = t.members.reduce((a, id) => a + st[id].harvested, 0);
  const eaten = t.members.reduce((a, id) => a + st[id].eaten, 0);
  const counts = Object.fromEntries(CLASSES.map((c) => [c, 0]));
  cls[k].forEach((c) => counts[CLASSES[c]]++);
  return {
    rank: place + 1, team: t.name, policy: t.policy, individuals: t.members.length,
    score_per_individual: round(mean), total_score: round(scores.reduce((a, v) => a + v, 0)),
    median: round(median(scores)), stdev: round(sd),
    best_individual: agents[bestId].name, best_score: round(st[bestId].cum),
    worst_individual: agents[worstId].name, worst_score: round(st[worstId].cum),
    accuracy_pct: round((100 * accuracy[k]) / N, 1),
    average_rank: round(avg(S.rank[k]), 2), days_in_lead: S.rank[k].filter((r) => r === 1).length,
    months_won: monthly.filter((m) => m.winner === k).length,
    survival_pct: round((100 * t.members.reduce((a, id) => a + st[id].aliveDays, 0)) / days, 1),
    exclusions: t.members.reduce((a, id) => a + st[id].excl, 0),
    harvested_per_day: round(harvested / days), eaten_per_day: round(eaten / days),
    eaten_per_harvested: harvested ? round(eaten / harvested) : 0,
    avg_food_store: round(t.members.reduce((a, id) => a + st[id].foodSum, 0) / days),
    avg_mind: round(t.members.reduce((a, id) => a + st[id].mindSum, 0) / days),
    best_daily_gain: round(Math.max(...S.gain[k])), worst_daily_gain: round(Math.min(...S.gain[k])),
    error_agent_days: t.members.reduce((a, id) => a + st[id].errorDays, 0),
    ...Object.fromEntries(CLASSES.map((c) => [`${c}_days`, counts[c]])),
    _k: k,
  };
});

const agentSummary = agents.filter(Boolean)
  .map((a) => {
    const s = st[a.id];
    const ms = Object.values(s.months);
    return {
      agent: a.id, name: a.name, team: teams[teamIndex.get(a.team)].name, score: round(s.cum),
      best_month: round(Math.max(0, ...ms)), worst_month: round(ms.length ? Math.min(...ms) : 0),
      best_day: round(s.bestDay), survival_pct: round((100 * s.aliveDays) / (s.days || 1), 1), exclusions: s.excl,
      harvested: s.harvested, eaten: s.eaten, avg_mind: round(s.mindSum / (s.days || 1)), error_days: s.errorDays,
      _team: teamIndex.get(a.team),
    };
  })
  .sort((a, b) => b.score - a.score || a.agent - b.agent)
  .map((r, i) => ({ rank: i + 1, ...r }));

// ---------- write ----------
fs.mkdirSync(outDir, { recursive: true });
const strip = (rows) => rows.map((r) => Object.fromEntries(Object.entries(r).filter(([k]) => !k.startsWith("_"))));
writeCSV("team_summary.csv", strip(teamSummary));
writeCSV("agent_summary.csv", strip(agentSummary));
writeCSV("monthly.csv", monthly.flatMap((m) => teams.map((t, k) => ({ month: m.month, team: t.name, score_per_individual: round(m.means[k]), won: m.winner === k ? 1 : 0 }))));
writeCSV("team_daily.csv", turns.flatMap((tn, i) => teams.map((t, k) => ({
  turn: tn.t, month: tn.m, day: tn.d, team: t.name, rank: S.rank[k][i], score_per_individual: round(S.mean[k][i]),
  lead_vs_field: round(S.lead[k][i]), daily_gain: round(S.gain[k][i]), alive_pct: round(S.alive[k][i], 1),
  food: round(S.food[k][i]), mind: round(S.mind[k][i]), harvested: round(S.harvested[k][i]), eaten: round(S.eaten[k][i]),
  errors: S.errors[k][i], move: CLASSES[cls[k][i]],
}))));

const data = {
  game: path.basename(path.resolve(gameDir)), generated: new Date().toISOString(), classes: CLASSES,
  teams: teams.map((t) => ({ name: t.name, policy: t.policy, size: t.members.length })),
  turns, cls, best, top,
  series: Object.fromEntries(Object.entries(S).map(([k, v]) => [k, v.map((s) => s.map((x) => round(x)))])),
  agents: agents.map((a) => (a ? [a.name, teamIndex.get(a.team)] : null)),
  summary: teamSummary, individuals: agentSummary, monthly,
};
const template = fs.readFileSync(path.join(here, "leaderboard.html"), "utf8");
const json = JSON.stringify(data).replace(/</g, "\\u003c");
fs.writeFileSync(path.join(outDir, "leaderboard.html"), template.replace(">__DATA__<", () => `>${json}<`));

printReport();

function printReport() {
  const g = (r) => `${r.rank}`.padStart(2) + "  " + r.team.padEnd(14).slice(0, 14) + `${r.score_per_individual}`.padStart(9) + `${r.accuracy_pct}%`.padStart(9)
    + `${r.average_rank}`.padStart(8) + `${r.days_in_lead}`.padStart(6) + `${r.months_won}`.padStart(6) + `${r.survival_pct}%`.padStart(9) + `${r.exclusions}`.padStart(6);
  console.log(`\nGame ${data.game}: ${T} teams, ${agentSummary.length} individuals, ${N} turns over ${months.length} month(s)\n`);
  console.log(" #  Team              Score  Accuracy  AvgRank  Lead  Won  Survival  Excl");
  console.log(" " + "-".repeat(76));
  for (const r of teamSummary) console.log(g(r));
  console.log("\nTop individuals");
  for (const r of agentSummary.slice(0, 5)) console.log(`${String(r.rank).padStart(3)}. ${r.name.padEnd(18)} ${String(r.score).padStart(8)}  (${r.team})`);
  console.log(`\nReport written to ${path.resolve(outDir)}`);
  console.log(`Open ${path.resolve(outDir, "leaderboard.html")} in a browser.\n`);
}
function writeCSV(name, rows) {
  if (!rows.length) return;
  const cols = Object.keys(rows[0]);
  const esc = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));
  fs.writeFileSync(path.join(outDir, name), [cols.join(","), ...rows.map((r) => cols.map((c) => esc(r[c])).join(","))].join("\n") + "\n");
}
function round(x, dp = 2) { const f = 10 ** dp; return Math.round(x * f) / f; }
function avg(a) { return a.length ? a.reduce((s, v) => s + v, 0) / a.length : 0; }
function median(a) { const m = a.length >> 1; return a.length % 2 ? a[m] : (a[m - 1] + a[m]) / 2; }
