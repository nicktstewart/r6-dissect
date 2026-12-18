// r6-dissect 2D round viewer. Loads a round export (r6-dissect -m round.rec) or parses a .rec in the
// browser with the WebAssembly build, then draws every player on the calibrated floor plans.
"use strict";

// The Pages build loads this file as viewer.js?v=<commit>; the same tag goes on every file it fetches, so a
// browser never mixes a cached old file with a new one after a deploy.
const VERSION = (document.currentScript && new URL(document.currentScript.src).searchParams.get("v")) || "";
const V = VERSION ? `?v=${VERSION}` : "";
const CALIBRATION_URLS = [
  "../maps/calibration.json", // repository checkout served over HTTP
  `calibration.json${V}`, // GitHub Pages build (copied next to this file)
  "https://raw.githubusercontent.com/nicktstewart/r6-dissect/main/maps/calibration.json",
];
const TEAM_COLORS = { Attack: "#e8742c", Defense: "#2f8fe0" };
const NEUTRAL = "#8a93a0";
const ROUND_SECONDS = 180; // the action phase in ranked and pro rounds (the replay does not say)
const TRAIL_SECONDS = 5;
const KILL_LINE_SECONDS = 4;
const PING_SECONDS = 6;
const GAITS = ["idle", "slow", "walk", "run", "sprint", "airborne"];
const STATE_LABELS = {
  phone: "on drone/cam", downed: "downed", dead: "dead", rappel: "rappel", vault: "vaulting",
  ladder: "ladder", interact: "interacting", revive: "reviving",
};
const WIN_LABELS = {
  KilledOpponents: "eliminated the other team", Time: "ran out the clock", DefusedBomb: "the defuser went off",
  DisabledDefuser: "disabled the defuser",
};
const LAYER_IDS = ["trails", "aim", "names", "others", "killLines", "shots", "effects", "sounds", "pings", "gadgets", "fortify", "bullets", "blood", "heatmap"];
const SHOT_SECONDS = 0.25;
const EFFECT_SECONDS = 1.5;
const SOUND_SECONDS = 0.6;
const GADGET_ACTIONS = new Set(["throw", "deploy", "drone", "ability", "reinforce"]);
const ACTION_LABELS = { throw: "threw", deploy: "deployed", drone: "launched", ability: "used", reinforce: "reinforced" };
const SOUND_COLORS = { actor: "#e6e6e6", weapon: "#ff5a4f", hit_feedback: "#ffb03b", gadget_ambient: "#b48cff", actor_voice: "#7fd6ff" };
const FORTIFY_TYPES = new Set(["reinforcement", "barricade", "hatch cover", "hatch reinforcement"]);
const imageCache = new Map();

const $ = (id) => document.getElementById(id);
const canvas = $("map");
const ctx = canvas.getContext("2d");

const state = {
  calibration: null,
  round: null, // the export
  players: [], // see buildPlayers
  byName: new Map(),
  events: [], // feed events {kind, t, actor, target, ...}
  pings: [], decals: [], gadgets: [],
  floors: [], // calibration floors for the round's map, each with a loaded image
  floor: 0,
  follow: null, // username the floor follows
  t: 0,
  tMin: 0,
  tMax: 1,
  playing: false,
  view: { scale: 1, x: 0, y: 0 },
  hits: [], // hover targets of the last draw, in image units
  hover: null, // mouse position on the canvas (CSS px)
};

// ---------- loading ----------

async function loadCalibration() {
  for (const url of CALIBRATION_URLS) {
    try {
      const res = await fetch(url);
      if (res.ok) return await res.json();
    } catch (_) { /* try the next one */ }
  }
  throw new Error("could not load maps/calibration.json");
}

// ---------- parsing (Web Workers) ----------

const WORKERS = Math.max(1, Math.min(2, (navigator.hardwareConcurrency || 2) - 1));
const pool = { workers: [], idle: [], queue: [], nextId: 1, pending: new Map() };

function parseInWorker(buffer) {
  if (!pool.workers.length) {
    for (let i = 0; i < WORKERS; i++) {
      const w = new Worker(`worker.js${V}`);
      w.onmessage = (e) => {
        const job = pool.pending.get(e.data.id);
        pool.pending.delete(e.data.id);
        pool.idle.push(w);
        if (e.data.error) job.reject(new Error(e.data.error)); else job.resolve(e.data.json);
        pump();
      };
      pool.workers.push(w);
      pool.idle.push(w);
    }
  }
  return new Promise((resolve, reject) => {
    pool.queue.push({ id: pool.nextId++, buffer, resolve, reject });
    pump();
  });
}

function pump() {
  while (pool.idle.length && pool.queue.length) {
    const job = pool.queue.shift();
    pool.pending.set(job.id, job);
    pool.idle.pop().postMessage({ id: job.id, buffer: job.buffer, movement: true }, [job.buffer]);
    job.buffer = null;
  }
}

// ---------- match: one or more rounds ----------

// match.rounds: {file, label, number, prefix, status: queued|parsing|done|error, json, summary, error}.
// Rounds group into matches by the header's match ID: a client that reconnects saves the rest of a match
// in new folders, so one match can span several Match-… prefixes (docs/format/header.md).
const match = { rounds: [], current: -1, token: 0, group: null };
const UNNAMED = "(unnamed)";
const nm = (n) => (n === "" ? UNNAMED : n || "");

function roundNumberOf(name) {
  const m = /-R(\d+)\.(rec|json)$/i.exec(name);
  return m ? Number(m[1]) : null;
}

function openFiles(files) {
  const rounds = [...files]
    .filter((f) => /\.(rec|json)$/i.test(f.name))
    .map((f) => ({ file: f, number: roundNumberOf(f.name), prefix: f.name.replace(/-R\d+\.(rec|json)$/i, ""), status: "queued", json: null, summary: null }))
    .sort((a, b) => a.prefix.localeCompare(b.prefix) || (a.number ?? 1e9) - (b.number ?? 1e9) || a.file.name.localeCompare(b.file.name));
  if (!rounds.length) {
    setStatus("No .rec or .json files there. Open a round replay, several rounds, or a match folder.");
    return;
  }
  rounds.forEach((r, i) => { r.label = r.number != null ? `R${r.number}` : `#${i + 1}`; });
  const token = ++match.token;
  match.rounds = rounds;
  match.current = -1;
  match.group = groupKey(rounds[0]);
  $("matchStats").hidden = true;
  renderRounds();
  setStatus(rounds.length > 1 ? `Parsing ${rounds.length} rounds in the browser…` : `Parsing ${rounds[0].file.name} in the browser…`);
  // Rounds queue in order, so the first one is ready first; the rest fill the round strip as they finish.
  for (const r of rounds) loadRound(r, token);
  selectRound(0);
}

function loadRound(r, token) {
  if (r.promise) return r.promise;
  r.promise = (async () => {
    try {
      if (/\.json$/i.test(r.file.name)) {
        r.json = await r.file.text();
      } else {
        const buffer = await r.file.arrayBuffer();
        if (token !== match.token) return;
        r.status = "parsing";
        renderRounds();
        r.json = await parseInWorker(buffer);
      }
      if (token !== match.token) return;
      r.summary = summarize(JSON.parse(r.json));
      r.status = "done";
    } catch (err) {
      if (token !== match.token) return;
      console.error(err);
      r.status = "error";
      r.error = err.message || String(err);
    }
    renderRounds();
    updateMatchStatus();
  })();
  return r.promise;
}

function cleanName(s) { return (s || "").replace(/​/g, "").trim(); }

// summarize keeps what the round strip and the match stats need, so a round's full JSON is parsed again
// only when it is shown.
function summarize(round) {
  const teams = (round.teams || []).map((t) => ({ name: cleanName(t.name), score: t.score, start: t.startingScore, won: t.won, role: t.role, how: t.winCondition }));
  const winner = teams.find((t) => t.won);
  const present = (round.players || []).filter((p) => !p.replacedBy);
  const kills = (round.matchFeedback || []).filter((u) => typeName(u) === "Kill")
    .map((u) => ({ k: nm(u.username ?? ""), v: nm(u.target ?? ""), hs: !!u.headshot, s: u.seconds || 0, tick: u.tick || 0 }))
    .sort((a, b) => a.tick - b.tick);
  const team = new Map(present.map((p) => [nm(p.username ?? ""), p.teamIndex]));
  const dead = new Set((round.deaths || []).map((d) => nm(d.username ?? "")));
  for (const k of kills) dead.add(k.v);
  const planters = new Set((round.defuserActions || []).filter((a) => a.kind === "plant" && a.completed).map((a) => nm(a.player ?? "")));
  const board = new Map((round.scoreboard || []).map((b) => [nm(b.username ?? ""), b]));
  const enemyKills = kills.filter((k) => team.has(k.k) && team.has(k.v) && team.get(k.k) !== team.get(k.v));
  const first = enemyKills[0];
  const players = present.map((p) => {
    const name = nm(p.username ?? "");
    const mine = enemyKills.filter((k) => k.k === name);
    const died = dead.has(name);
    const death = kills.find((k) => k.v === name);
    // traded: a teammate killed the killer within 5 s (frame seconds; Y11S2+)
    const traded = !!death && death.s > 0 && enemyKills.some((k) => k.v === death.k && team.get(k.k) === p.teamIndex && k.s >= death.s && k.s - death.s <= 5);
    const b = board.get(name);
    const assists = b ? Math.max(0, b.end.assists - b.start.assists) : 0;
    return {
      name, team: p.teamIndex, op: p.operator ? p.operator.name : "", kills: mine.length, hs: mine.filter((k) => k.hs).length,
      deaths: died ? 1 : 0, assists, entryKill: !!first && first.k === name, entryDeath: !!first && first.v === name,
      kost: mine.length > 0 || assists > 0 || !died || traded || planters.has(name),
    };
  });
  return {
    site: cleanName(round.site), teams, winnerRole: winner ? winner.role : null, how: winner ? winner.how : null,
    matchID: round.matchID || "", number: round.roundNumber, map: round.map ? round.map.name : "", mode: round.gamemode ? round.gamemode.name : "",
    matchType: round.matchType ? round.matchType.name : "", inferred: !!round.resultInferred, players,
    firstBlood: first ? `${first.k} ▸ ${first.v}` : "",
  };
}

// groupKey is a round's match: its match ID once parsed (shared by the other rounds of its folder),
// else its file prefix.
function groupKey(r) {
  if (r.summary && r.summary.matchID) return r.summary.matchID;
  const sib = match.rounds.find((o) => o.prefix === r.prefix && o.summary && o.summary.matchID);
  return sib ? sib.summary.matchID : r.prefix;
}

// groupRounds returns the indexes of a match's rounds in round order.
function groupRounds(key = match.group) {
  const idx = match.rounds.map((r, i) => i).filter((i) => groupKey(match.rounds[i]) === key);
  const num = (i) => { const r = match.rounds[i]; return r.summary && r.summary.number != null ? r.summary.number : (r.number ?? 1) - 1; };
  return idx.sort((a, b) => num(a) - num(b) || a - b);
}

function groupKeys() {
  const keys = [];
  for (const r of match.rounds) { const k = groupKey(r); if (!keys.includes(k)) keys.push(k); }
  return keys;
}

// resultOf gives a round's winner, inferring it from the next round's starting scores when the
// recording ended before the result.
function resultOf(i, order) {
  const s = match.rounds[i].summary;
  if (!s) return null;
  const w = s.teams.findIndex((t) => t.won);
  if (w >= 0) return { team: w, role: s.teams[w].role, inferred: s.inferred, how: s.how };
  const next = match.rounds[order[order.indexOf(i) + 1]];
  const n = next && next.summary;
  if (n && n.teams.length === 2 && s.teams.length === 2) {
    for (let k = 0; k < 2; k++) {
      if (n.teams[k].start === s.teams[k].score + 1 && n.teams[1 - k].start === s.teams[1 - k].score) return { team: k, role: s.teams[k].role, inferred: true };
    }
  }
  return { team: -1, cut: s.mode !== "TeamDeathmatchMode" };
}

async function selectRound(i) {
  const r = match.rounds[i];
  if (!r) return;
  match.current = i;
  renderRounds();
  togglePlay(false);
  const token = match.token;
  if (r.status !== "done") setStatus(`Parsing ${r.file.name}…`);
  await loadRound(r, token);
  if (token !== match.token || match.current !== i) return;
  if (r.status === "error") {
    setStatus(`Could not open ${r.file.name}: ${r.error}`);
    return;
  }
  try {
    await showRound(JSON.parse(r.json), r.file.name);
    updateMatchStatus();
  } catch (err) {
    console.error(err);
    setStatus(`Could not open ${r.file.name}: ${err.message || err}`);
  }
}

function updateMatchStatus() {
  if (match.rounds.length < 2 || !state.round) return;
  const done = match.rounds.filter((r) => r.status === "done" || r.status === "error").length;
  const r = match.rounds[match.current];
  if (!r) return;
  const order = groupRounds();
  const base = `${roundLabel(r)} (${order.indexOf(match.current) + 1} of ${order.length}): ${state.round.map.name}, ${cleanName(state.round.site)}`;
  const grid = state.floors.length === 1 && state.floors[0].grid ? " · no floor plan yet: all floors on a 5 m grid" : "";
  setStatus((done < match.rounds.length ? `${base} · parsed ${done}/${match.rounds.length} rounds…` : base) + grid);
}

function roundLabel(r) {
  return r.summary && r.summary.number != null ? `R${r.summary.number + 1}` : r.label;
}

function matchTitle(key) {
  const rs = match.rounds.filter((r) => groupKey(r) === key);
  const s = (rs.find((r) => r.summary) || {}).summary;
  const when = (rs[0].prefix.match(/(\d{4}-\d{2}-\d{2})_(\d{2})-(\d{2})/) || []).slice(1);
  const order = groupRounds(key);
  const last = order.map((i) => match.rounds[i]).reverse().find((r) => r.summary);
  const score = last && last.summary.teams.length === 2 ? ` ${last.summary.teams[0].score}–${last.summary.teams[1].score}` : "";
  return `${when.length ? `${when[0]} ${when[1]}:${when[2]}` : rs[0].prefix} · ${s ? `${s.map} · ${s.matchType}` : "parsing…"}${score} · ${rs.length} round${rs.length === 1 ? "" : "s"}`;
}

function renderRounds() {
  const nav = $("rounds");
  const keys = groupKeys();
  if (match.current >= 0 && match.rounds[match.current]) match.group = groupKey(match.rounds[match.current]); // follows a prefix turning into a match ID
  else if (!keys.includes(match.group) && keys.length) match.group = keys[0];
  const order = groupRounds();
  nav.hidden = match.rounds.length < 2;
  if (nav.hidden) return;
  const sel = $("matchSelect");
  sel.hidden = keys.length < 2;
  if (!sel.hidden) {
    sel.innerHTML = keys.map((k) => `<option value="${esc(k)}"${k === match.group ? " selected" : ""}>${esc(matchTitle(k))}</option>`).join("");
  }
  // Match score from the last parsed round (team 0 and team 1 keep their index across rounds).
  const last = order.map((i) => match.rounds[i]).reverse().find((r) => r.summary);
  const head = $("matchScore");
  const t = last && last.summary.teams;
  head.textContent = t && t.length === 2 ? `${t[0].name} ${t[0].score} – ${t[1].score} ${t[1].name}` : "Match";
  const list = $("roundList");
  list.innerHTML = "";
  for (const i of order) {
    const r = match.rounds[i];
    const b = document.createElement("button");
    b.className = "round";
    b.setAttribute("aria-pressed", String(i === match.current));
    const s = r.summary;
    const res = resultOf(i, order);
    const bump = (k) => (res && res.inferred && !s.inferred && res.team === k ? 1 : 0); // the result the header missed
    const score = s && s.teams.length === 2 ? `${s.teams[0].score + bump(0)}–${s.teams[1].score + bump(1)}` : r.status === "error" ? "error" : "…";
    b.innerHTML = `<span class="rl"></span><span class="rs"></span>`;
    b.children[0].textContent = roundLabel(r);
    b.children[1].textContent = res && res.cut ? "cut" : score;
    if (res && res.role) b.style.setProperty("--win", TEAM_COLORS[res.role] || "transparent");
    if (res && res.inferred) b.classList.add("inferred");
    if (res && res.cut) b.classList.add("cut");
    b.title = s ? `${roundLabel(r)}: ${s.site}${res && res.role ? ` · ${res.role} won${res.inferred ? " (from the next round's score: the recording ended early)" : ""}` : ""}` +
      `${s.how && WIN_LABELS[s.how] ? ` (${WIN_LABELS[s.how]})` : ""}${res && res.cut ? " · the recording ended before the result" : ""}`
      : r.status === "error" ? r.error : `${r.label}: parsing`;
    b.onclick = () => selectRound(i);
    list.appendChild(b);
  }
  if (!$("matchStats").hidden) renderMatchStats();
}

function stepRound(d) {
  const order = groupRounds();
  const k = order.indexOf(match.current);
  if (k >= 0 && order[k + d] !== undefined) selectRound(order[k + d]);
}

// Collects files from a drop, walking into folders.
async function droppedFiles(dt) {
  const entries = [...(dt.items || [])].map((it) => it.webkitGetAsEntry && it.webkitGetAsEntry()).filter(Boolean);
  if (!entries.length) return [...dt.files];
  const out = [];
  const walk = async (entry) => {
    if (entry.isFile) {
      out.push(await new Promise((res, rej) => entry.file(res, rej)));
    } else if (entry.isDirectory) {
      const reader = entry.createReader();
      for (;;) {
        const batch = await new Promise((res, rej) => reader.readEntries(res, rej));
        if (!batch.length) break;
        for (const e of batch) await walk(e);
      }
    }
  };
  for (const e of entries) await walk(e);
  return out;
}

function setStatus(text) { $("status").textContent = text; }

// ---------- round model ----------

function teamRole(round, teamIndex) {
  const team = (round.teams || [])[teamIndex];
  return team && team.role ? team.role : teamIndex === 0 ? "Attack" : "Defense";
}

function buildTickClock(round) {
  // tick -> round time (seconds; negative in prep), from every movement sample and timed record.
  const pairs = new Map();
  for (const m of round.movement || []) for (const s of m.samples) pairs.set(s.tick, s.time);
  // records with both a tick and a round time cover what the tracks do not (Team Deathmatch after first deaths)
  for (const list of [round.timeline, round.pings, round.decals]) for (const e of list || []) if (e.tick > 0 && Number.isFinite(e.time) && !pairs.has(e.tick)) pairs.set(e.tick, e.time);
  const ticks = [...pairs.keys()].sort((a, b) => a - b);
  return (tick) => {
    if (!ticks.length) return 0;
    let lo = 0, hi = ticks.length - 1;
    if (tick <= ticks[0]) return pairs.get(ticks[0]);
    if (tick >= ticks[hi]) return pairs.get(ticks[hi]);
    while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (ticks[mid] <= tick) lo = mid; else hi = mid; }
    const a = ticks[lo], b = ticks[hi], ta = pairs.get(a), tb = pairs.get(b);
    return ta + ((tick - a) / (b - a)) * (tb - ta);
  };
}

// stepAt returns the last element of arr (sorted by .t) with t <= time, or null.
function stepAt(arr, time) {
  if (!arr || !arr.length || arr[0].t > time) return null;
  let lo = 0, hi = arr.length - 1;
  if (arr[hi].t <= time) return arr[hi];
  while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (arr[mid].t <= time) lo = mid; else hi = mid; }
  return arr[lo];
}

const typeName = (u) => (u.type && (u.type.name || u.type)) || "";

function buildPlayers(round, tickTime) {
  const headerPlayers = round.players || [];
  const deaths = new Map((round.deaths || []).map((d) => [d.username || "", d]));
  const health = new Map((round.health || []).map((h) => [h.username || "", h]));
  const board = new Map((round.scoreboard || []).map((s) => [s.username || "", s]));
  const players = round.movement.map((m) => {
    const hp = headerPlayers.find((p) => (p.username || "") === (m.username || "") && !p.replacedBy) || {};
    const team = hp.role || teamRole(round, m.teamIndex);
    // Team Deathmatch tracks list lives (docs/format/entities.md): a respawned body sends one position
    // where it is created, then nothing until the player deploys, so samples before deployTick are skipped.
    const lives = (m.lives || []).map((l) => ({ life: l.life, deploy: l.deployTick || 0, death: l.deathTick || 0 }));
    const lifeOf = new Map(lives.map((l) => [l.life, l]));
    const samples = m.samples.filter((q) => { const l = q.life && lifeOf.get(q.life); return !l || l.life === 1 || q.tick >= l.deploy; })
      .sort((a, b) => a.time - b.time);
    // dead from each death until the next life's first position
    const deadWindows = lives.filter((l) => l.death).map((l) => {
      const next = samples.find((q) => q.life === l.life + 1);
      return { t0: tickTime(l.death), t1: next ? next.time : Infinity };
    });
    const h = health.get(m.username || "");
    const d = deaths.get(m.username || "");
    return {
      name: nm(m.username || ""),
      team,
      color: TEAM_COLORS[team] || NEUTRAL,
      op: hp.operator ? hp.operator.name : "",
      loadout: hp.loadout || null,
      samples,
      death: d || null,
      deathTime: lives.length ? null : d ? tickTime(d.tick) : null,
      deadWindows,
      lives: lives.length,
      maxHP: h ? h.max : 0,
      health: h ? (h.timeline || []).map((x) => ({ t: tickTime(x.tick), hp: x.health, max: x.max, state: x.state })).sort((a, b) => a.t - b.t) : [],
      damage: h ? (h.events || []).filter((e) => e.type === "damage").map((e) => ({ t: tickTime(e.tick), amount: e.amount, source: e.source, weapon: e.weaponName, headshot: e.headshot })) : [],
      postures: (m.postures || []).map((p) => ({ t: p.time, state: p.state || "", gait: p.gait || 0, lean: p.lean || 0, ads: !!p.ads })).sort((a, b) => a.t - b.t),
      reloads: (round.reloads || []).filter((r) => (r.username || "") === (m.username || ""))
        .map((r) => ({ t0: r.start.time, t1: r.end ? r.end.time : Infinity, weapon: r.weaponName || r.slot, refilled: r.refilled })),
      board: board.get(m.username || "") || null,
    };
  });
  players.sort((a, b) => (a.team === b.team ? a.name.localeCompare(b.name) : a.team === "Attack" ? -1 : 1));
  return players;
}

// buildEvents collects the round's feed: kills (kill feed), deaths without a kill row, downs and revives
// (timeline), and completed plants and disables.
function buildEvents(round, tickTime) {
  const ev = [];
  const killed = new Set();
  for (const u of round.matchFeedback || []) {
    if (typeName(u) !== "Kill") continue;
    killed.add(u.target + "@" + u.tick);
    ev.push({
      kind: "kill", t: tickTime(u.tick), actor: nm(u.username ?? ""), target: nm(u.target ?? ""), weapon: u.weaponName || "",
      headshot: !!u.headshot, credited: u.creditedTo || "", from: u.from || "",
    });
  }
  for (const d of round.deaths || []) {
    if (ev.some((e) => e.kind === "kill" && e.target === nm(d.username ?? ""))) continue;
    ev.push({ kind: "kill", t: tickTime(d.tick), actor: "", target: nm(d.username ?? ""), weapon: "", headshot: !!d.hitHead });
  }
  for (const e of round.timeline || []) {
    if (e.type === "down" || e.type === "revive") ev.push({ kind: e.type, t: tickTime(e.tick), actor: e.actor || "", target: e.target || "" });
  }
  for (const a of round.actions || []) {
    if (!GADGET_ACTIONS.has(a.action) || !a.start) continue;
    ev.push({ kind: "gadget", sub: a.action, t: a.start.time, actor: nm(a.username ?? ""), item: a.action === "reinforce" ? "" : a.item || (a.itemId ? `item ${a.itemId}` : "") });
  }
  for (const a of round.defuserActions || []) {
    if (!a.completed) continue;
    ev.push({ kind: "defuser", sub: a.kind, t: a.end.time, actor: a.player || "", position: a.position });
  }
  // the death record's hit details go on the kill
  for (const e of ev) {
    if (e.kind !== "kill") continue;
    const d = (round.deaths || []).find((x) => nm(x.username ?? "") === e.target);
    if (d) { e.hitZone = d.hitHead ? "head" : d.hitZone != null ? "body" : ""; e.hitSide = d.hitSide || ""; e.hitDamage = d.hitDamage || ""; }
  }
  return ev.sort((a, b) => a.t - b.t);
}

function buildGadgets(round) {
  const out = [];
  for (const e of round.entities || []) {
    if (!e.type || e.type === "dropped weapon") continue;
    const start = (e.placed || e.spawned || {}).time;
    // lastSeen is only the last position update (a static object sends one): an object stays until removed
    const endT = (e.removed || {}).time;
    if (start == null) continue;
    const drone = /drone/i.test(e.type);
    const samples = (e.samples || []).filter((s) => Number.isFinite(s.x)).map((s) => ({ t: s.time, x: s.x, y: s.y, z: s.z, yaw: s.yaw || 0 })).sort((a, b) => a.t - b.t);
    const moving = samples.length > 2 && samples.some((s) => Math.hypot(s.x - samples[0].x, s.y - samples[0].y) > 0.5);
    const placedYaw = yawOf(e.rotation);
    if (drone) fillYaw(samples, placedYaw);
    const p = e.position || (samples[0] ? samples[0] : null);
    if (!p) continue;
    const last = samples[samples.length - 1];
    const pos = { x: p.x, y: p.y, z: p.z, yaw: last ? last.yaw : placedYaw ?? 0 };
    out.push({
      type: e.type, owner: e.owner || e.ownerGuess || "", start, end: endT == null ? Infinity : endT,
      removed: !!e.removed, pos, rotation: e.rotation || null,
      // drones keep their path even when they only turn on the spot: the drone camera looks where they face
      samples: moving || (drone && samples.length > 1) ? samples : null, fortify: FORTIFY_TYPES.has(e.type), drone,
    });
  }
  return out;
}

async function showRound(round, name) {
  if (!round.movement || !round.movement.length) {
    throw new Error("no movement in this export: export with r6-dissect -m round.rec");
  }
  state.calibration = state.calibration || (await loadCalibration());
  const mapName = round.map && round.map.name;
  const cal = state.calibration.maps[mapName];

  const tickTime = buildTickClock(round);
  state.round = round;
  state.roundName = name;
  state.players = buildPlayers(round, tickTime);
  state.byName = new Map(state.players.map((p) => [p.name, p]));
  state.events = buildEvents(round, tickTime);
  state.pings = (round.pings || []).filter((p) => p.position && (p.kind === "yellow" || p.kind === "smart"))
    .map((p) => ({ t: p.time, kind: p.kind, player: p.player || "", pos: p.position }));
  state.spotted = (round.pings || []).filter((p) => p.kind === "spotted" && !p.cleared && p.target).map((p) => ({ t: p.time, target: p.target }));
  state.decals = (round.decals || []).filter((d) => d.type === "bullet" || d.type === "blood" || d.type === "bloodTrail")
    .map((d) => ({ t: d.time, type: d.type, pos: d.position, surface: d.surface || "" })).sort((a, b) => a.t - b.t);
  state.gadgets = buildGadgets(round);
  state.heat = null;
  state.shots = (round.shots || []).filter((q) => q.origin && q.direction)
    .map((q) => ({ t: q.time, player: nm(q.username ?? ""), o: q.origin, d: q.direction, r: Math.min(q.range || 50, 80), weapon: q.weaponName || "" }))
    .sort((a, b) => a.t - b.t);
  state.effects = (round.effects || []).filter((e) => e.position && (e.kind === "explosion" || e.kind === "breach"))
    .map((e) => ({ t: tickTime(e.tick), name: e.name || e.class, kind: e.kind, player: e.player || "", pos: e.position }))
    .sort((a, b) => a.t - b.t);
  // blasts: explosives and breaching tools going off, with what they can destroy (docs/format/destruction.md)
  state.blasts = (round.blasts || []).filter((e) => e.position && e.destroys && e.destroys !== "none")
    .map((e) => ({ t: tickTime(e.tick), gadget: e.gadget || e.class, destroys: e.destroys, pos: e.position, surface: e.surface || "" }))
    .sort((a, b) => a.t - b.t);
  // sounds are arrays: [tick, end, category, id, player, x, y, z, material, weapon, event] (docs/format/sounds.md)
  state.sounds = (round.sounds || []).filter((a) => a[5] != null && SOUND_COLORS[a[2]])
    .map((a) => ({ t: tickTime(a[0]), cat: a[2], player: a[4] || "", pos: { x: a[5], y: a[6], z: a[7] }, material: a[8] || "", weapon: a[9] || "" }))
    .sort((a, b) => a.t - b.t);
  for (const p of state.players) {
    p.actions = (round.actions || []).filter((a) => nm(a.username ?? "") === p.name && a.start)
      .map((a) => ({ action: a.action, item: a.item || "", t0: a.start.time, t1: a.end ? a.end.time : Infinity, steps: (a.steps || []).map((x) => ({ step: x.step, t: x.time })), source: a.source || "" }));
    p.shotTimes = state.shots.filter((q) => q.player === p.name).map((q) => q.t);
  }

  const all = state.players.filter((p) => p.samples.length).flatMap((p) => [p.samples[0].time, p.samples[p.samples.length - 1].time]);
  state.tMin = Math.min(...all);
  state.tMax = Math.max(...all, ...state.events.map((e) => e.t)); // Team Deathmatch kills run past the tracks
  state.t = Math.max(state.tMin, Math.min(0, state.tMax)); // start of the action phase
  state.follow = null;

  const sameMap = state.mapName === mapName;
  state.mapName = mapName;
  const base = state.calibration._about.imageBase;
  // the desktop app draws floor plans from the level it built (window.R6V_PLANS); they win over the published floor
  // plans unless the user picked those (localStorage "r6v-plan" = "published")
  let plans = null;
  const pick = localStorage.getItem("r6v-plan") || "clean";
  if (window.R6V_PLANS && pick !== "published") {
    try { plans = await window.R6V_PLANS(mapName, cal ? cal.floors.map((f) => ({ name: f.name, z: f.z })) : null); } catch (e) { console.warn("floor plans:", e); }
  }
  const src = (f) => f.url || base + f.file;
  const keepGrid = !cal && !plans && sameMap && state.floors.length === 1 && state.floors[0].grid; // same grid across a match's rounds
  const clean = plans && pick === "clean" && plans.clean && plans.clean.length ? plans.clean : null;
  const source = clean || (plans ? plans.floors : cal ? cal.floors : null);
  state.planSource = clean ? "clean" : plans ? "drawn" : cal ? "published" : "grid";
  state.floors = source ? source.map((f) => ({ ...f, img: imageCache.get(src(f)) || null })) : keepGrid ? state.floors : [gridFloor(state.players)];
  await Promise.all(state.floors.map((f) => f.img || f.grid || f.vector ? null : new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.onload = () => { f.img = img; imageCache.set(src(f), img); resolve(); };
    img.onerror = () => resolve();
    img.src = src(f);
  })));
  // floor of every static item, once
  for (const d of state.decals) d.floor = floorOf(d.pos.z);
  for (const p of state.pings) p.floor = floorOf(p.pos.z);
  for (const g of state.gadgets) g.floor = floorOf(g.pos.z);
  for (const e of state.effects) e.floor = floorOf(e.pos.z);
  for (const q of state.sounds) q.floor = floorOf(q.pos.z);
  for (const q of state.shots) q.floor = floorOf(q.o.z);
  state.floor = busiestFloor();

  $("drop").classList.add("hidden");
  const slider = $("time");
  slider.min = state.tMin; slider.max = state.tMax; slider.value = state.t;
  renderFloors();
  renderRoundInfo();
  renderPlayers();
  renderFeed();
  renderMarks();
  renderLegend();
  if (!sameMap) fitView(); // keep the zoom between rounds of one match
  if (window.R6V3D) window.R6V3D.round();
  setStatus(`${name}: ${mapName}, round ${round.roundNumber != null ? round.roundNumber + 1 : "?"}, ${state.players.length} players` +
    (plans ? " · floor plans drawn from your 3D level" : cal ? "" : ` (no floor plan for ${mapName} yet: all floors on a 5 m grid)`) +
    (round.matchType && round.matchType.name === "TeamDeathmatch" ? ` · Team Deathmatch: ${state.players.reduce((a, p) => a + (p.lives || 0), 0)} lives followed` : ""));
  draw();
}

// gridFloor is the stand-in for a map without a calibrated floor plan: every floor on one plain grid,
// 20 px per metre, sized to the players' positions.
function gridFloor(players) {
  let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
  for (const p of players) for (const s of p.samples) {
    minX = Math.min(minX, s.x); maxX = Math.max(maxX, s.x); minY = Math.min(minY, s.y); maxY = Math.max(maxY, s.y);
  }
  const ppm = 20, margin = 30; // metres around the positions (room for other rounds of the match)
  const x0 = minX - margin, x1 = maxX + margin, y0 = minY - margin, y1 = maxY + margin;
  return {
    name: "All floors", z: [null, null], img: null, grid: 5 * ppm,
    matrix: [[ppm, 0], [0, -ppm]], offset: [-x0 * ppm, y1 * ppm],
    width: (x1 - x0) * ppm, height: (y1 - y0) * ppm,
  };
}

function floorOf(z) {
  const i = state.floors.findIndex((f) => (f.z[0] === null || z >= f.z[0]) && (f.z[1] === null || z < f.z[1]));
  return i < 0 ? 0 : i;
}

function busiestFloor() {
  const counts = state.floors.map(() => 0);
  for (const p of state.players) {
    const s = sampleAt(p, state.t);
    if (s) counts[floorOf(s.z)]++;
  }
  return counts.indexOf(Math.max(...counts));
}

function lerpAngle(a, b, f) {
  let d = ((b - a + 540) % 360) - 180;
  return a + d * f;
}

function deadWindowAt(p, t) {
  return p.deadWindows && p.deadWindows.length ? p.deadWindows.find((w) => t >= w.t0 && t < w.t1) || null : null;
}

function isDead(p, t) {
  return (p.deathTime !== null && t >= p.deathTime) || !!deadWindowAt(p, t);
}

function sampleAt(p, t) {
  const s = p.samples;
  if (!s.length || t < s[0].time) return null;
  const w = deadWindowAt(p, t);
  if (w) { // between a death and the next life: the body where it fell
    const before = s.filter((q) => q.time <= w.t0 + 0.05);
    return before.length ? { ...before[before.length - 1], dead: true } : null;
  }
  const end = p.deathTime !== null ? p.deathTime : s[s.length - 1].time;
  if (t > end + 0.05 && p.deathTime === null) return { ...s[s.length - 1], gone: true };
  let lo = 0, hi = s.length - 1;
  if (t >= s[hi].time) return { ...s[hi], dead: p.deathTime !== null && t >= p.deathTime };
  while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (s[mid].time <= t) lo = mid; else hi = mid; }
  const a = s[lo], b = s[hi];
  const f = b.time > a.time ? (t - a.time) / (b.time - a.time) : 0;
  return {
    x: a.x + (b.x - a.x) * f,
    y: a.y + (b.y - a.y) * f,
    z: a.z + (b.z - a.z) * f,
    yaw: lerpAngle(a.yaw, b.yaw, f),
    aimYaw: lerpAngle(a.aimYaw, b.aimYaw, f),
    aimPitch: (a.aimPitch || 0) + ((b.aimPitch || 0) - (a.aimPitch || 0)) * f,
    stance: (a.stance ?? 1) + ((b.stance ?? 1) - (a.stance ?? 1)) * f,
    dead: p.deathTime !== null && t >= p.deathTime,
  };
}

// statusAt is a player's health and posture at time t.
function statusAt(p, t) {
  const h = stepAt(p.health, t);
  const po = stepAt(p.postures, t) || { state: "", gait: 0, lean: 0, ads: false };
  const reload = p.reloads.find((r) => r.t0 <= t && t < r.t1) || null;
  const dead = isDead(p, t);
  const hp = dead ? 0 : h ? h.hp : p.maxHP;
  const max = (h && h.max) || p.maxHP || 100;
  const downed = !dead && ((h && h.state === "downed") || po.state === "downed");
  return { hp, max, downed, dead, posture: po, reload };
}

// yawOf: the facing of a placed object's rotation (quaternion x, y, z, w), degrees counterclockwise from +X. Its
// forward is the object's own +Y, as for characters (drones drive along it).
function yawOf(q) {
  if (!q) return null;
  const [x, y, z, w] = q;
  const fx = 2 * (x * y - w * z), fy = 1 - 2 * (x * x + z * z);
  return Math.hypot(fx, fy) < 1e-6 ? null : (Math.atan2(fy, fx) * 180) / Math.PI;
}

// fillYaw: a drone sample without a rotation keeps the facing before it. Exports made before r6-dissect carried the
// facing forward write 0 there (an exact 0 from a real rotation is rare enough to read the same way).
function fillYaw(samples, placed) {
  const first = samples.find((s) => s.yaw !== 0);
  let yaw = first ? first.yaw : placed ?? 0;
  for (const s of samples) { if (s.yaw !== 0) yaw = s.yaw; else s.yaw = yaw; }
}

// gadgetPos: where a gadget is at time t, with its facing (yaw, degrees) for drones
function gadgetPos(g, t) {
  if (!g.samples) return g.pos;
  const s = g.samples;
  if (t <= s[0].t) return s[0];
  if (t >= s[s.length - 1].t) return s[s.length - 1];
  let lo = 0, hi = s.length - 1;
  while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (s[mid].t <= t) lo = mid; else hi = mid; }
  const a = s[lo], b = s[hi], f = b.t > a.t ? (t - a.t) / (b.t - a.t) : 0;
  const turn = ((((b.yaw ?? 0) - (a.yaw ?? 0)) % 360) + 540) % 360 - 180;
  return { x: a.x + (b.x - a.x) * f, y: a.y + (b.y - a.y) * f, z: a.z + (b.z - a.z) * f, yaw: (a.yaw ?? 0) + turn * f };
}

function colorOf(name) {
  const p = state.byName.get(name);
  return p ? p.color : NEUTRAL;
}

// ---------- drawing ----------

function worldToImage(floor, x, y) {
  const m = floor.matrix, o = floor.offset;
  return [m[0][0] * x + m[0][1] * y + o[0], m[1][0] * x + m[1][1] * y + o[1]];
}

function screenAngle(floor, deg) {
  // Yaw is degrees counterclockwise from +X; push the direction through the floor's linear transform.
  const r = (deg * Math.PI) / 180, m = floor.matrix;
  const dx = Math.cos(r), dy = Math.sin(r);
  return Math.atan2(m[1][0] * dx + m[1][1] * dy, m[0][0] * dx + m[0][1] * dy);
}

function resize() {
  const dpr = window.devicePixelRatio || 1;
  const r = canvas.getBoundingClientRect();
  canvas.width = Math.round(r.width * dpr);
  canvas.height = Math.round(r.height * dpr);
  draw();
}

function fitView() {
  const f = state.floors[state.floor];
  if (!f || !(f.img || f.grid || f.vector)) return;
  const w = f.img ? f.img.width : f.width, h = f.img ? f.img.height : f.height;
  const r = canvas.getBoundingClientRect();
  const s = Math.min(r.width / w, r.height / h) * 0.95;
  state.view = { scale: s, x: (r.width - w * s) / 2, y: (r.height - h * s) / 2 };
}

function drawGrid(floor, px) {
  ctx.fillStyle = getComputedStyle(document.body).getPropertyValue("--grid-bg").trim() || "#1d2126";
  ctx.fillRect(0, 0, floor.width, floor.height);
  ctx.strokeStyle = getComputedStyle(document.body).getPropertyValue("--grid-line").trim() || "rgba(255,255,255,0.08)";
  ctx.lineWidth = px;
  ctx.beginPath();
  for (let x = 0; x <= floor.width; x += floor.grid) { ctx.moveTo(x, 0); ctx.lineTo(x, floor.height); }
  for (let y = 0; y <= floor.height; y += floor.grid) { ctx.moveTo(0, y); ctx.lineTo(floor.width, y); }
  ctx.stroke();
}

function opts() {
  const o = {};
  for (const id of LAYER_IDS) o[id] = $(id).checked;
  return o;
}

function hit(x, y, r, html) { state.hits.push({ x, y, r, html }); }

const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const nameHTML = (n) => n ? `<b style="color:${colorOf(n)}">${esc(n)}</b>` : "<i>unknown</i>";

// drawHeatmap draws where players stood over the whole round on this floor (the followed player only
// when one is followed), from a cached offscreen canvas.
function drawHeatmap(floor) {
  const key = `${state.floor}|${state.follow || ""}`;
  if (!state.heat || state.heat.key !== key) state.heat = { key, canvas: buildHeatmap(floor) };
  ctx.globalAlpha = 0.85;
  ctx.drawImage(state.heat.canvas, 0, 0);
  ctx.globalAlpha = 1;
}

function buildHeatmap(floor) {
  const w = floor.img ? floor.img.width : floor.width, h = floor.img ? floor.img.height : floor.height;
  const c = document.createElement("canvas");
  c.width = w; c.height = h;
  const g = c.getContext("2d");
  g.globalCompositeOperation = "lighter";
  const ppm = Math.hypot(floor.matrix[0][0], floor.matrix[1][0]) || 20; // image px per metre
  const r = 1.2 * ppm;
  const players = state.follow ? state.players.filter((p) => p.name === state.follow) : state.players;
  for (const p of players) {
    const rgb = p.team === "Attack" ? "232,116,44" : p.team === "Defense" ? "47,143,224" : "160,160,160";
    const grad = g.createRadialGradient(0, 0, 0, 0, 0, r);
    grad.addColorStop(0, `rgba(${rgb},${state.follow ? 0.22 : 0.12})`);
    grad.addColorStop(1, `rgba(${rgb},0)`);
    g.fillStyle = grad;
    let lastT = -1e9;
    for (const q of p.samples) {
      if (q.time - lastT < 0.25) continue; // about 4 per second, so standing still and moving weigh by time
      if (p.deathTime !== null && q.time > p.deathTime) break;
      lastT = q.time;
      if (floorOf(q.z) !== state.floor) continue;
      const [x, y] = worldToImage(floor, q.x, q.y);
      g.setTransform(1, 0, 0, 1, x, y);
      g.fillRect(-r, -r, 2 * r, 2 * r);
    }
  }
  return c;
}

function drawDecals(floor, px, o) {
  if (!o.bullets && !o.blood) return;
  for (const d of state.decals) {
    if (d.t > state.t) break;
    if (d.floor !== state.floor) continue;
    const isBlood = d.type !== "bullet";
    if (isBlood ? !o.blood : !o.bullets) continue;
    const [x, y] = worldToImage(floor, d.pos.x, d.pos.y);
    if (isBlood) {
      ctx.fillStyle = d.type === "bloodTrail" ? "rgba(150,20,20,.45)" : "rgba(190,25,25,.7)";
      ctx.beginPath(); ctx.arc(x, y, (d.type === "bloodTrail" ? 2.5 : 3.5) * px, 0, Math.PI * 2); ctx.fill();
    } else {
      ctx.fillStyle = "rgba(40,40,40,.55)";
      ctx.fillRect(x - px, y - px, 2 * px, 2 * px);
    }
  }
}

function drawGadgets(floor, px, o) {
  if (!o.gadgets && !o.fortify) return;
  const t = state.t;
  for (const g of state.gadgets) {
    if (t < g.start || t > g.end) continue;
    if (g.fortify ? !o.fortify : !o.gadgets) continue;
    const pos = gadgetPos(g, t);
    if (floorOf(pos.z) !== state.floor) continue;
    const [x, y] = worldToImage(floor, pos.x, pos.y);
    const c = colorOf(g.owner);
    ctx.lineWidth = 1.5 * px;
    if (g.fortify) {
      ctx.fillStyle = "rgba(120,130,140,.55)";
      ctx.fillRect(x - 3 * px, y - 3 * px, 6 * px, 6 * px);
    } else if (g.drone) {
      ctx.strokeStyle = c; ctx.fillStyle = "rgba(0,0,0,.35)";
      ctx.beginPath(); ctx.arc(x, y, 4 * px, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
      ctx.beginPath(); ctx.moveTo(x - 2 * px, y); ctx.lineTo(x + 2 * px, y); ctx.moveTo(x, y - 2 * px); ctx.lineTo(x, y + 2 * px); ctx.stroke();
    } else {
      const d = 4 * px;
      ctx.fillStyle = c; ctx.strokeStyle = "rgba(0,0,0,.6)";
      ctx.beginPath(); ctx.moveTo(x, y - d); ctx.lineTo(x + d, y); ctx.lineTo(x, y + d); ctx.lineTo(x - d, y); ctx.closePath();
      ctx.fill(); ctx.stroke();
    }
    hit(x, y, 6 * px, `${esc(g.type)}${g.owner ? ` · ${nameHTML(g.owner)}` : ""}<br><span class="m">placed ${fmtT(g.start)}${g.end !== Infinity ? ` · ${g.removed ? "removed" : "last seen"} ${fmtT(g.end)}` : ""}</span>`);
  }
}

function drawDefuser(floor, px) {
  for (const a of state.round.defuserActions || []) {
    if (!a.position || state.t < a.start.time) continue;
    if (floorOf(a.position.z) !== state.floor) continue;
    const [x, y] = worldToImage(floor, a.position.x, a.position.y);
    ctx.fillStyle = a.kind === "plant" ? "#c93" : "#3a9";
    ctx.globalAlpha = a.completed ? 1 : 0.5;
    ctx.fillRect(x - 7 * px, y - 7 * px, 14 * px, 14 * px);
    ctx.globalAlpha = 1;
    hit(x, y, 9 * px, `${a.kind === "plant" ? "Plant" : "Disable"} ${a.completed ? "completed" : "attempt"}${a.player ? ` · ${nameHTML(a.player)}` : ""}<br><span class="m">${fmtT(a.start.time)} – ${fmtT(a.end.time)}</span>`);
  }
}

function drawKillLines(floor, px) {
  for (const e of state.events) {
    if (e.kind !== "kill" || !e.actor) continue;
    const age = state.t - e.t;
    if (age < 0 || age > KILL_LINE_SECONDS) continue;
    const k = state.byName.get(e.actor), v = state.byName.get(e.target);
    if (!k || !v) continue;
    const a = sampleAt(k, e.t - 0.01), b = sampleAt(v, e.t - 0.01);
    if (!a || !b) continue;
    if (floorOf(a.z) !== state.floor && floorOf(b.z) !== state.floor) continue;
    const [x1, y1] = worldToImage(floor, a.x, a.y), [x2, y2] = worldToImage(floor, b.x, b.y);
    ctx.globalAlpha = 1 - age / KILL_LINE_SECONDS;
    ctx.strokeStyle = k.color;
    ctx.lineWidth = 2.5 * px;
    ctx.setLineDash([6 * px, 4 * px]);
    ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.stroke();
    ctx.setLineDash([]);
    ctx.globalAlpha = 1;
  }
}

// firstAfter returns the index of the first item of a time-sorted list at or after t.
function firstAfter(list, t) {
  let lo = 0, hi = list.length;
  while (lo < hi) { const m = (lo + hi) >> 1; if (list[m].t < t) lo = m + 1; else hi = m; }
  return lo;
}

// drawShots draws each shot's trace for a moment: from the muzzle along its direction to its range.
function drawShots(floor, px) {
  for (let i = firstAfter(state.shots, state.t - SHOT_SECONDS); i < state.shots.length; i++) {
    const q = state.shots[i];
    if (q.t > state.t) break;
    if (q.floor !== state.floor) continue;
    const p = state.byName.get(q.player);
    const [x1, y1] = worldToImage(floor, q.o.x, q.o.y);
    const [x2, y2] = worldToImage(floor, q.o.x + q.d.x * q.r, q.o.y + q.d.y * q.r);
    const g = ctx.createLinearGradient(x1, y1, x2, y2);
    const c = p ? p.color : "#ffd27a";
    g.addColorStop(0, c); g.addColorStop(1, "rgba(255,255,255,0)");
    ctx.globalAlpha = 1 - (state.t - q.t) / SHOT_SECONDS;
    ctx.strokeStyle = g; ctx.lineWidth = 1.6 * px;
    ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.stroke();
  }
  ctx.globalAlpha = 1;
}

// drawEffects draws explosions and breaches from the FX channel as an expanding burst.
function drawEffects(floor, px) {
  for (let i = firstAfter(state.effects, state.t - EFFECT_SECONDS); i < state.effects.length; i++) {
    const e = state.effects[i];
    if (e.t > state.t) break;
    if (e.floor !== state.floor) continue;
    const age = (state.t - e.t) / EFFECT_SECONDS;
    const [x, y] = worldToImage(floor, e.pos.x, e.pos.y);
    const ppm = Math.hypot(floor.matrix ? floor.matrix[0][0] : 20, floor.matrix ? floor.matrix[1][0] : 0) || 20;
    const r = (0.5 + 2.5 * Math.sqrt(age)) * ppm;
    ctx.globalAlpha = 0.55 * (1 - age);
    ctx.fillStyle = e.kind === "breach" ? "#ffcf4a" : "#ff6a2b";
    ctx.beginPath(); ctx.arc(x, y, r, 0, Math.PI * 2); ctx.fill();
    ctx.globalAlpha = 1 - age; ctx.strokeStyle = "#fff"; ctx.lineWidth = 1.5 * px; ctx.stroke();
    ctx.globalAlpha = 1;
    hit(x, y, Math.max(r, 8 * px), `${esc(e.name)} <span class="m">${e.kind}</span>${e.player ? ` · ${nameHTML(e.player)}` : ""}<br><span class="m">${fmtT(e.t)}</span>`);
  }
}

// drawSounds draws a ripple where each footstep, gunshot, hit or voice line was heard.
function drawSounds(floor, px) {
  for (let i = firstAfter(state.sounds, state.t - SOUND_SECONDS); i < state.sounds.length; i++) {
    const q = state.sounds[i];
    if (q.t > state.t) break;
    if (q.floor !== state.floor) continue;
    const age = (state.t - q.t) / SOUND_SECONDS;
    const [x, y] = worldToImage(floor, q.pos.x, q.pos.y);
    ctx.globalAlpha = 0.8 * (1 - age);
    ctx.strokeStyle = SOUND_COLORS[q.cat]; ctx.lineWidth = 1.2 * px;
    ctx.beginPath(); ctx.arc(x, y, (3 + age * (q.cat === "weapon" ? 26 : 12)) * px, 0, Math.PI * 2); ctx.stroke();
  }
  ctx.globalAlpha = 1;
}

// actionAt returns what the player is doing with an item at t (the latest action that has started and not ended).
function actionAt(p, t, kinds) {
  let best = null;
  for (const a of p.actions || []) {
    if (a.t0 > t) break;
    if (t <= a.t1 && (!kinds || kinds.has(a.action))) best = a;
  }
  return best;
}
const HAND_ACTIONS = new Set(["throw", "deploy", "drone", "ability", "reinforce", "plant", "pickup"]);
const VIEW_ACTIONS = new Set(["observe", "spectate"]);

function actionText(a, t) {
  if (!a) return "";
  if (a.action === "observe") return "watching through a drone or camera";
  if (a.action === "spectate") return "spectating a teammate";
  const step = a.steps.filter((x) => x.t <= t).pop();
  const verb = { throw: "throwing", deploy: "deploying", drone: "droning", ability: "using", reinforce: "reinforcing", plant: "planting", pickup: "picking up" }[a.action] || a.action;
  return `${verb}${a.item && a.action !== "reinforce" ? ` ${a.item}` : ""}${step && typeof step.step === "string" ? ` (${step.step.replace("_", " ")})` : ""}`;
}

function drawPings(floor, px) {
  for (const p of state.pings) {
    const age = state.t - p.t;
    if (age < 0 || age > PING_SECONDS || p.floor !== state.floor) continue;
    const [x, y] = worldToImage(floor, p.pos.x, p.pos.y);
    const fade = 1 - age / PING_SECONDS;
    ctx.globalAlpha = 0.35 + 0.65 * fade;
    ctx.fillStyle = "#f5c518"; ctx.strokeStyle = "rgba(0,0,0,.7)"; ctx.lineWidth = 1.2 * px;
    // a pin: circle head and a point
    const r = 5 * px;
    ctx.beginPath();
    ctx.moveTo(x, y);
    ctx.lineTo(x - r * 0.8, y - r * 1.6);
    ctx.arc(x, y - r * 2, r, Math.PI * 0.8, Math.PI * 0.2);
    ctx.closePath(); ctx.fill(); ctx.stroke();
    if (p.kind === "smart") { ctx.fillStyle = "#222"; ctx.beginPath(); ctx.arc(x, y - r * 2, r * 0.4, 0, Math.PI * 2); ctx.fill(); }
    // ripple on placement
    if (age < 1) {
      ctx.strokeStyle = "#f5c518"; ctx.globalAlpha = 1 - age;
      ctx.beginPath(); ctx.arc(x, y, (4 + age * 14) * px, 0, Math.PI * 2); ctx.stroke();
    }
    ctx.globalAlpha = 1;
    hit(x, y - r * 2, 7 * px, `${p.kind === "smart" ? "Smart ping" : "Ping"} · ${nameHTML(p.player)}<br><span class="m">${fmtT(p.t)}</span>`);
  }
}

function drawPlayers(floor, px, o) {
  const t = state.t;
  for (const p of state.players) {
    const s = sampleAt(p, t);
    if (!s || s.gone) continue;
    const onFloor = floorOf(s.z) === state.floor;
    if (!onFloor && !o.others) continue;
    const alpha = onFloor ? 1 : 0.25;
    const st = statusAt(p, t);

    if (o.trails && !s.dead) {
      ctx.strokeStyle = p.color;
      ctx.globalAlpha = 0.5 * alpha;
      ctx.lineWidth = 2 * px;
      ctx.beginPath();
      let started = false, life = null;
      for (const q of p.samples) {
        if (q.time < t - TRAIL_SECONDS) continue;
        if (q.time > t) break;
        if (q.life !== life) { started = false; life = q.life; }
        if (floorOf(q.z) !== state.floor) { started = false; continue; }
        const [x, y] = worldToImage(floor, q.x, q.y);
        if (started) ctx.lineTo(x, y); else { ctx.moveTo(x, y); started = true; }
      }
      ctx.stroke();
    }

    const [x, y] = worldToImage(floor, s.x, s.y);
    ctx.globalAlpha = alpha;
    if (s.dead) {
      ctx.strokeStyle = p.color;
      ctx.lineWidth = 3 * px;
      const d = 6 * px;
      ctx.beginPath();
      ctx.moveTo(x - d, y - d); ctx.lineTo(x + d, y + d);
      ctx.moveTo(x + d, y - d); ctx.lineTo(x - d, y + d);
      ctx.stroke();
    } else {
      const po = st.posture;
      if (o.aim && !st.downed) {
        const a = screenAngle(floor, s.aimYaw || s.yaw);
        ctx.strokeStyle = p.color;
        ctx.lineWidth = (po.ads ? 2.2 : 1.5) * px;
        const len = (po.ads ? 70 : 40) * px;
        ctx.setLineDash(po.state === "phone" ? [3 * px, 3 * px] : []);
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.lineTo(x + Math.cos(a) * len, y + Math.sin(a) * len);
        ctx.stroke();
        ctx.setLineDash([]);
        if (po.lean) { // a short tick on the leaning side of the aim line
          const side = a + (po.lean > 0 ? Math.PI / 2 : -Math.PI / 2);
          ctx.beginPath();
          ctx.moveTo(x + Math.cos(a) * 9 * px, y + Math.sin(a) * 9 * px);
          ctx.lineTo(x + Math.cos(a) * 9 * px + Math.cos(side) * 6 * px, y + Math.sin(a) * 9 * px + Math.sin(side) * 6 * px);
          ctx.stroke();
        }
      }
      const r = (s.stance < -0.5 ? 4 : s.stance < 0.5 ? 5 : 6) * px; // prone, crouched, standing
      if (st.downed) {
        ctx.strokeStyle = p.color; ctx.lineWidth = 2.5 * px;
        ctx.setLineDash([3 * px, 2 * px]);
        ctx.beginPath(); ctx.arc(x, y, 6 * px, 0, Math.PI * 2); ctx.stroke();
        ctx.setLineDash([]);
      } else {
        ctx.fillStyle = p.color;
        ctx.beginPath();
        ctx.arc(x, y, r, 0, Math.PI * 2);
        ctx.fill();
        ctx.lineWidth = (p.name === state.follow ? 3 : 1.5) * px;
        ctx.strokeStyle = p.name === state.follow ? "#fff" : "rgba(0,0,0,.6)";
        ctx.stroke();
      }
      // health ring: the missing part shows red
      if (!st.downed && st.max && st.hp < st.max) {
        ctx.lineWidth = 2 * px;
        ctx.strokeStyle = "rgba(220,40,40,.9)";
        const f = Math.max(0, st.hp / st.max);
        ctx.beginPath(); ctx.arc(x, y, r + 3 * px, -Math.PI / 2 + f * Math.PI * 2, Math.PI * 1.5); ctx.stroke();
      }
      if (st.reload) { // a white arc that fills during the reload
        const f = st.reload.t1 === Infinity ? 0.5 : Math.min(1, (t - st.reload.t0) / (st.reload.t1 - st.reload.t0));
        ctx.lineWidth = 1.5 * px; ctx.strokeStyle = "#fff";
        ctx.beginPath(); ctx.arc(x, y, r + 6 * px, -Math.PI / 2, -Math.PI / 2 + f * Math.PI * 2); ctx.stroke();
      }
    }
    // spotted marker on this player
    const spot = state.spotted && state.spotted.find((sp) => sp.target === p.name && sp.t <= t && t < (p.deathTime ?? Infinity));
    if (spot && !s.dead) {
      ctx.strokeStyle = "#ff3b30"; ctx.lineWidth = 1.5 * px;
      const d = 10 * px;
      ctx.beginPath(); ctx.moveTo(x, y - d - 6 * px); ctx.lineTo(x - 4 * px, y - d - 12 * px); ctx.lineTo(x + 4 * px, y - d - 12 * px); ctx.closePath(); ctx.stroke();
    }
    if (o.names) {
      ctx.font = `${12 * px}px system-ui, sans-serif`;
      ctx.lineWidth = 3 * px;
      ctx.strokeStyle = "rgba(0,0,0,.7)";
      ctx.fillStyle = "#fff";
      const label = p.op ? `${p.name} · ${p.op}` : p.name;
      ctx.strokeText(label, x + 9 * px, y - 7 * px);
      ctx.fillText(label, x + 9 * px, y - 7 * px);
    }
    ctx.globalAlpha = 1;
    if (onFloor) hit(x, y, 8 * px, playerTip(p, st, s), p.name);
  }
}

function playerTip(p, st, s) {
  const bits = [];
  if (s.dead) {
    const k = state.events.filter((e) => e.kind === "kill" && e.target === p.name && e.t <= state.t + 0.5).pop();
    bits.push(k && k.actor ? `killed by ${nameHTML(k.actor)}${k.weapon ? ` · ${esc(k.weapon)}` : ""}${k.headshot ? " · headshot" : ""}` : "dead");
  } else {
    bits.push(`${Math.round(st.hp)} / ${st.max} HP${st.downed ? " · downed" : ""}`);
    const po = st.posture;
    const doing = [STATE_LABELS[po.state] || po.state, po.gait ? GAITS[po.gait] : "", po.ads ? "aiming" : "", po.lean ? "leaning" : "",
      st.reload ? `reloading ${st.reload.weapon}` : ""].filter(Boolean);
    if (doing.length) bits.push(esc(doing.join(" · ")));
  }
  const act = actionText(actionAt(p, state.t, VIEW_ACTIONS) || (s.dead ? null : actionAt(p, state.t, HAND_ACTIONS)), state.t);
  if (act) bits.push(esc(act));
  return `${nameHTML(p.name)}${p.op ? ` · ${esc(p.op)}` : ""}<br><span class="m">${bits.join("<br>")}</span>`;
}

// The clean plan as shapes (r6-sight's Simple::vector, in its pixel grid), drawn crisp at any zoom: white walls,
// grey low cover, windows, yellow dashed soft walls, steps, and hatches as a dashed square with a marked centre.
const WALL_M = 0.24; // a wall's drawn width, in metres
// r6replay's own plan colours: the app's green-black, chalk walls, sand for what can be opened up
const VEC = { bg: "#0f1413", wall: "#e4e9e3", half: "#8d9893", window: "#7fb2cf", obj: "#27302e", objEdge: "#56625e",
  step: "#6f7c77", soft: "#c9a26b" };
function vectorPaths(f) {
  if (f.paths) return f.paths;
  const v = f.vector;
  const fill = (list) => { const p = new Path2D(); for (const [x, y, w, h] of list || []) p.rect(x, y, w, h); return p; };
  const line = (list) => { const p = new Path2D(); for (const [x0, y0, x1, y1] of list || []) { p.moveTo(x0, y0); p.lineTo(x1, y1); } return p; };
  const objects = new Path2D();
  for (const q of v.objects || []) { objects.moveTo(q[0][0], q[0][1]); for (let i = 1; i < q.length; i++) objects.lineTo(q[i][0], q[i][1]); objects.closePath(); }
  // soft walls: a band along the panel's long side
  const soft = (v.soft || []).map(([x, y, w, h]) => w >= h ? { x0: x, y0: y + h / 2, x1: x + w, y1: y + h / 2 } : { x0: x + w / 2, y0: y, x1: x + w / 2, y1: y + h });
  return (f.paths = { wall: fill(v.wall), wallLines: line(v.wallLines), lowLines: line(v.lowLines), low: fill(v.low),
    window: fill(v.window), windowLines: line(v.windowLines), step: fill(v.step), objects, soft });
}
function drawVector(f, px) {
  const P = vectorPaths(f);
  const ppm = f.matrix ? Math.abs(f.matrix[0][0]) : 16;
  const W = WALL_M * ppm;
  ctx.fillStyle = VEC.bg;
  ctx.fillRect(0, 0, f.width, f.height);
  ctx.save();
  // furniture: blocks with a fine edge
  ctx.fillStyle = VEC.obj; ctx.fill(P.objects); ctx.fill(P.low);
  ctx.strokeStyle = VEC.objEdge; ctx.lineWidth = Math.max(px, 0.03 * ppm); ctx.stroke(P.objects);
  ctx.fillStyle = VEC.step; ctx.fill(P.step);
  // half walls: thinner and grey; windows: a thin blue line; walls: one width, square ends so corners close
  ctx.lineCap = "butt";
  ctx.strokeStyle = VEC.half; ctx.lineWidth = 0.6 * W; ctx.stroke(P.lowLines);
  ctx.strokeStyle = VEC.window; ctx.lineWidth = 0.4 * W; ctx.stroke(P.windowLines);
  ctx.fillStyle = VEC.window; ctx.fill(P.window);
  ctx.lineCap = "square";
  ctx.strokeStyle = VEC.wall; ctx.lineWidth = W; ctx.stroke(P.wallLines);
  ctx.fillStyle = VEC.wall; ctx.fill(P.wall);
  // soft walls: an outlined band with diagonal stripes (breakable)
  ctx.lineCap = "butt";
  for (const s of P.soft) {
    const len = Math.hypot(s.x1 - s.x0, s.y1 - s.y0);
    if (len < 1) continue;
    const ux = (s.x1 - s.x0) / len, uy = (s.y1 - s.y0) / len, nx = -uy * W / 2, ny = ux * W / 2;
    ctx.beginPath();
    ctx.moveTo(s.x0 + nx, s.y0 + ny); ctx.lineTo(s.x1 + nx, s.y1 + ny); ctx.lineTo(s.x1 - nx, s.y1 - ny); ctx.lineTo(s.x0 - nx, s.y0 - ny); ctx.closePath();
    ctx.fillStyle = VEC.bg; ctx.fill();
    ctx.strokeStyle = VEC.soft; ctx.lineWidth = Math.max(px, 0.035 * ppm); ctx.stroke();
    ctx.save(); ctx.clip();
    ctx.beginPath();
    for (let t = -W; t < len + W; t += 0.28 * ppm) {
      ctx.moveTo(s.x0 + ux * t + nx, s.y0 + uy * t + ny); ctx.lineTo(s.x0 + ux * (t + W) - nx, s.y0 + uy * (t + W) - ny);
    }
    ctx.stroke(); ctx.restore();
  }
  // hatches: the opening's outline and a cross through it
  ctx.strokeStyle = VEC.soft; ctx.lineWidth = Math.max(1.5 * px, 0.06 * ppm);
  for (const [x, y, w, h] of f.vector.hatch || []) {
    ctx.strokeRect(x, y, w, h);
    ctx.beginPath(); ctx.moveTo(x, y); ctx.lineTo(x + w, y + h); ctx.moveTo(x + w, y); ctx.lineTo(x, y + h); ctx.stroke();
  }
  ctx.restore();
}

function draw() {
  const dpr = window.devicePixelRatio || 1;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  state.hits = [];
  if (!state.round) return;
  const floor = state.floors[state.floor];
  const v = state.view;
  ctx.setTransform(dpr * v.scale, 0, 0, dpr * v.scale, dpr * v.x, dpr * v.y);
  if (floor.img) ctx.drawImage(floor.img, 0, 0);
  const px = 1 / v.scale; // one screen pixel in image units
  if (floor.vector) drawVector(floor, px);
  if (floor.grid) drawGrid(floor, px);

  const o = opts();
  if (o.heatmap) drawHeatmap(floor);
  drawDecals(floor, px, o);
  drawGadgets(floor, px, o);
  drawDefuser(floor, px);
  if (o.sounds) drawSounds(floor, px);
  if (o.effects) drawEffects(floor, px);
  if (o.killLines) drawKillLines(floor, px);
  if (o.shots) drawShots(floor, px);
  if (o.pings) drawPings(floor, px);
  drawPlayers(floor, px, o);
  updateClock();
  updatePlayerList();
  updateCard();
  updateFeedCursor();
  updateTip();
  if (window.R6V3D) window.R6V3D.frame();
}

function updateClock() {
  const t = state.t;
  let label;
  if (t < 0) label = `Prep ${fmt(-t)}`;
  else {
    const acts = state.round.defuserActions || [];
    const plant = acts.find((a) => a.kind === "plant" && a.completed);
    const disable = acts.find((a) => a.kind === "disable" && a.completed);
    label = disable && t >= disable.end.time ? `Disabled +${fmt(t - disable.end.time)}`
      : plant && t >= plant.end.time ? `Planted +${fmt(t - plant.end.time)}` : `Action ${fmt(t)}`;
  }
  $("clock").textContent = label;
  $("time").value = t;
  // the broadcast clock counts down: prep, then the round's 3 minutes, then the defuser's 45 seconds once planted
  const acts = (state.round && state.round.defuserActions) || [];
  const plant = acts.find((x) => x.kind === "plant" && x.completed);
  const planted = t >= 0 && plant && t >= plant.end.time;
  const left = t < 0 ? -t : planted ? Math.max(0, 45 - (t - plant.end.time)) : Math.max(0, ROUND_SECONDS - t);
  const ht = $("hudTime");
  ht.textContent = `${Math.floor(left / 60)}:${String(Math.floor(left % 60)).padStart(2, "0")}`;
  ht.className = t < 0 ? "prep" : planted ? "planted" : "";
}

function fmt(sec) {
  const s = Math.max(0, sec);
  return `${Math.floor(s / 60)}:${(s % 60).toFixed(1).padStart(4, "0")}`;
}

// fmtT is a round time for lists: "P 0:12.3" in prep.
const fmtT = (t) => (t < 0 ? `P ${fmt(-t)}` : fmt(t));

// ---------- hover ----------

function updateTip() {
  const tip = $("tip");
  if (!state.hover || !state.hits.length) { tip.hidden = true; return; }
  const v = state.view;
  const ix = (state.hover.x - v.x) / v.scale, iy = (state.hover.y - v.y) / v.scale;
  let best = null, bd = Infinity;
  for (const h of state.hits) {
    const d = Math.hypot(h.x - ix, h.y - iy);
    if (d <= h.r && d < bd) { best = h; bd = d; }
  }
  if (!best) { tip.hidden = true; canvas.style.cursor = ""; return; }
  tip.innerHTML = best.html;
  tip.hidden = false;
  const stage = canvas.getBoundingClientRect();
  const left = Math.min(state.hover.x + 14, stage.width - tip.offsetWidth - 8);
  const top = Math.min(state.hover.y + 14, stage.height - tip.offsetHeight - 8);
  tip.style.left = `${left}px`; tip.style.top = `${top}px`;
}

function hitAt(cx, cy) {
  const v = state.view;
  const ix = (cx - v.x) / v.scale, iy = (cy - v.y) / v.scale;
  let best = null, bd = Infinity;
  for (const h of state.hits) {
    const d = Math.hypot(h.x - ix, h.y - iy);
    if (d <= h.r && d < bd) { best = h; bd = d; }
  }
  return best;
}

// ---------- side panels ----------

function renderFloors() {
  const el = $("floors");
  el.innerHTML = "";
  state.floors.forEach((f, i) => {
    const b = document.createElement("button");
    b.className = "btn";
    b.textContent = f.name;
    b.setAttribute("aria-pressed", String(i === state.floor));
    b.onclick = () => { state.follow = null; setFloor(i); };
    el.appendChild(b);
  });
  // in the desktop app: our drawing from the 3D level, or the published floor plan, for comparing
  if (window.R6V_PLANS && state.planSource !== "grid") {
    const t = document.createElement("button");
    t.className = "btn plan-source";
    const NEXT = { clean: "drawn", drawn: "published", published: "clean" };
    const LABEL = { clean: "Clean", drawn: "Detailed", published: "Published" };
    t.textContent = LABEL[state.planSource];
    t.title = `${{ clean: "Clean floor plan drawn from your 3D level", drawn: "Detailed floor plan drawn from your 3D level", published: "Published floor plan" }[state.planSource]}. Click for the ${LABEL[NEXT[state.planSource]].toLowerCase()} one.`;
    t.onclick = async () => {
      localStorage.setItem("r6v-plan", NEXT[state.planSource]);
      const [at, floor, follow] = [state.t, state.floor, state.follow];
      await showRound(state.round, state.roundName);
      if (floor < state.floors.length) setFloor(floor);
      fitView();
      state.follow = follow;
      seek(at);
    };
    el.appendChild(t);
  }
}

function setFloor(i) {
  if (i === state.floor) return;
  state.floor = i;
  [...$("floors").children].filter((b) => !b.classList.contains("plan-source")).forEach((b, j) => b.setAttribute("aria-pressed", String(j === i)));
  draw();
}

function renderRoundInfo() {
  const r = state.round;
  const el = $("roundInfo");
  const teams = r.teams || [];
  const winner = teams.find((t) => t.won);
  const rows = [];
  const mode = [r.gamemode && r.gamemode.name, r.matchType && r.matchType.name].filter(Boolean).join(" · ");
  rows.push(`<div class="ri-head">${esc(r.map ? r.map.name : "")}${r.roundNumber != null ? ` · round ${r.roundNumber + 1}` : ""}</div>`);
  if (mode) rows.push(`<div class="m">${esc(mode)}</div>`);
  if (r.site) rows.push(`<div><span class="m">Site</span> ${esc(cleanName(r.site))}</div>`);
  if (teams.length === 2) {
    rows.push(`<div class="ri-score">${teams.map((t) => `<span style="color:${TEAM_COLORS[t.role] || NEUTRAL}">${esc(cleanName(t.name))} ${t.score}</span>`).join(" – ")}</div>`);
  }
  if (winner) {
    rows.push(`<div><b style="color:${TEAM_COLORS[winner.role] || NEUTRAL}">${esc(winner.role || cleanName(winner.name))}</b> won${winner.winCondition ? `: ${esc(WIN_LABELS[winner.winCondition] || winner.winCondition)}` : ""}</div>`);
  }
  const bans = r.bans || [];
  if (bans.length) {
    rows.push(`<div class="bans"><span class="m">Bans</span> ${bans.map((b) => `<span class="ban" style="border-color:${TEAM_COLORS[b.role] || NEUTRAL}">${esc(b.operator ? b.operator.name : "?")}</span>`).join("")}</div>`);
  }
  el.innerHTML = rows.join("");
  el.hidden = false;
  // the score as the round started, as the broadcast shows it
  const [A, B] = hudSides();
  for (const [[role, team], id] of [[A, "scoreA"], [B, "scoreB"]]) {
    $(id).textContent = team ? (team.startingScore ?? "") : "";
    $(id).style.background = TEAM_COLORS[role] || NEUTRAL;
  }
  $("hudSub").textContent = [r.roundNumber != null ? `Round ${r.roundNumber + 1}` : "", r.site ? cleanName(r.site) : ""].filter(Boolean).join(" · ");
  $("hudSub").title = $("hudSub").textContent;
}

// The scoreboard over the map, after the broadcast's: each team's five players in a row (name, operator, health,
// kills, weapon), the score and the clock between them. Team 0 stays on the left across rounds.
function hudSides() {
  const teams = state.round.teams || [];
  const roles = [...new Set(state.players.map((p) => p.team))];
  const left = (teams[0] && teams[0].role) || roles[0];
  const right = (teams[1] && teams[1].role) || roles.find((r) => r !== left);
  return [[left, teams[0], "hudA"], [right, teams[1], "hudB"]];
}

const short = (role) => ({ Attack: "ATK", Defense: "DEF" }[role] || role || "");

function renderPlayers() {
  for (const [role, team, id] of hudSides()) {
    const el = $(id);
    el.style.setProperty("--team", TEAM_COLORS[role] || NEUTRAL);
    el.innerHTML = `<div class="hud-team"><span class="tn"></span><span class="role">${esc(short(role))}</span></div><div class="hud-cards"></div>`;
    el.querySelector(".tn").textContent = team ? cleanName(team.name) : role || "";
    const cards = el.querySelector(".hud-cards");
    for (const p of state.players.filter((q) => q.team === role)) {
      const b = document.createElement("button");
      b.className = "pc";
      b.dataset.name = p.name;
      b.title = `Follow ${p.name}`;
      const gun = p.loadout && p.loadout.primary && p.loadout.primary.name;
      b.innerHTML = `<span class="pc-top"><span class="pc-n"></span><span class="pc-kd" title="Kills so far"></span></span>
        <span class="pc-hp"><span class="hpfill"></span></span>
        <span class="pc-bot"><span class="pc-op"></span><span class="pc-gun"></span><span class="pstate"></span><span class="pc-hpn"></span></span>`;
      b.querySelector(".pc-op").textContent = p.op || "?";
      b.querySelector(".pc-n").textContent = p.name;
      b.querySelector(".pc-gun").textContent = gun || "";
      b.onclick = () => { state.follow = state.follow === p.name ? null : p.name; followFloor(); draw(); };
      cards.appendChild(b);
    }
  }
  $("hud").hidden = false;
}

function killsBy(name, t) {
  const p = state.byName.get(name);
  return state.events.filter((e) => e.kind === "kill" && e.actor === name && e.t <= t &&
    (!p || !state.byName.get(e.target) || state.byName.get(e.target).team !== p.team)).length;
}

function updatePlayerList() {
  const t = state.t;
  for (const li of $("hud").querySelectorAll(".pc")) {
    const p = state.byName.get(li.dataset.name);
    if (!p) continue;
    const st = statusAt(p, t);
    li.classList.toggle("dead", st.dead);
    li.classList.toggle("downed", !!st.downed);
    li.classList.toggle("selected", p.name === state.follow);
    const f = st.max ? Math.max(0, Math.min(1, st.hp / st.max)) : 0;
    li.querySelector(".hpfill").style.width = `${st.dead ? 0 : f * 100}%`;
    li.querySelector(".pc-hpn").textContent = st.dead || !st.max ? "" : `${Math.round(st.hp)}`;
    const po = st.posture;
    const tags = st.dead ? ["dead"] : [st.downed ? "downed" : "", STATE_LABELS[po.state] && po.state !== "downed" ? STATE_LABELS[po.state] : "",
      st.reload ? "reloading" : "", po.ads ? "ADS" : ""].filter(Boolean);
    li.querySelector(".pstate").textContent = tags.join(" · ");
    li.querySelector(".pc-kd").textContent = `${killsBy(p.name, t)}`;
  }
}

function followFloor() {
  if (!state.follow) return;
  const p = state.byName.get(state.follow);
  const s = p && sampleAt(p, state.t);
  if (s && !s.dead) setFloor(floorOf(s.z));
}

function updateCard() {
  const el = $("card");
  const p = state.follow && state.byName.get(state.follow);
  if (!p) { el.hidden = true; return; }
  const t = state.t;
  const st = statusAt(p, t);
  const lo = p.loadout || {};
  const gun = (g) => g && g.name ? `${esc(g.name)}${g.loaded || g.magazine ? ` <span class="m">${g.loaded || g.magazine} / ${g.reserve ?? "?"}</span>` : ""}` : "";
  const rows = [];
  rows.push(`<div class="card-head"><span class="swatch" style="background:${p.color}"></span><b>${esc(p.name)}</b><span class="op">${esc(p.op)}</span></div>`);
  rows.push(`<div>${st.dead ? "Dead" : `${Math.round(st.hp)} / ${st.max} HP${st.downed ? " · downed" : ""}`}</div>`);
  const list = [["Primary", gun(lo.primary)], ["Secondary", gun(lo.secondary)], ["Gadget", lo.gadget ? esc(lo.gadget.name) : ""],
    ["Gadget 2", lo.secondaryGadget ? esc(lo.secondaryGadget.name) : ""]].filter((x) => x[1]);
  if (list.length) rows.push(`<dl>${list.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join("")}</dl>`);
  const kills = state.events.filter((e) => e.kind === "kill" && e.actor === p.name && e.t <= t);
  const taken = p.damage.filter((d) => d.t <= t).reduce((a, d) => a + (d.amount || 0), 0);
  const reloads = p.reloads.filter((r) => r.t0 <= t).length;
  const act = actionText(actionAt(p, t, VIEW_ACTIONS) || (st.dead ? null : actionAt(p, t, HAND_ACTIONS)), t);
  if (act) rows.push(`<div class="doing">${esc(act[0].toUpperCase() + act.slice(1))}</div>`);
  const shots = p.shotTimes ? firstAfter(p.shotTimes.map((x) => ({ t: x })), t + 1e-6) : 0;
  const used = (p.actions || []).filter((a) => GADGET_ACTIONS.has(a.action) && a.t0 <= t).length;
  rows.push(`<div class="m">${kills.length} kill${kills.length === 1 ? "" : "s"} · ${shots} shot${shots === 1 ? "" : "s"} · ${Math.round(taken)} damage taken · ${reloads} reload${reloads === 1 ? "" : "s"} · ${used} gadget use${used === 1 ? "" : "s"}</div>`);
  if (p.board) {
    const e = p.board.end;
    rows.push(`<div class="m">Round end: ${e.kills} K · ${e.deaths} D · ${e.assists} A · ${e.score} score (match totals)</div>`);
  }
  for (const k of kills) rows.push(`<div class="ck">${fmtT(k.t)} ▸ ${nameHTML(k.target)}${k.weapon ? ` · ${esc(k.weapon)}` : ""}${k.headshot ? " · HS" : ""}</div>`);
  if (p.death && st.dead) {
    const k = state.events.find((e) => e.kind === "kill" && e.target === p.name);
    rows.push(`<div class="ck">Killed ${k && k.actor ? `by ${nameHTML(k.actor)}` : ""}${k && k.weapon ? ` · ${esc(k.weapon)}` : ""}${p.death.hitRegion ? ` · ${esc(p.death.hitRegion)}` : ""}${p.death.hitSide ? ` · hit from the ${esc(p.death.hitSide)}` : ""}</div>`);
  }
  el.innerHTML = rows.join("");
  el.hidden = false;
}

function eventHTML(e) {
  switch (e.kind) {
    case "kill": {
      if (!e.actor) return `${nameHTML(e.target)} died`;
      const tk = state.byName.get(e.actor) && state.byName.get(e.target) && state.byName.get(e.actor).team === state.byName.get(e.target).team;
      const self = e.actor === e.target;
      return `${nameHTML(e.actor)} <span class="ico">${self ? "☠" : "▸"}</span> ${self ? "" : nameHTML(e.target)}` +
        `${e.weapon ? ` <span class="m">${esc(e.weapon)}</span>` : ""}${e.headshot ? ' <span class="tag hs">HS</span>' : ""}` +
        `${tk && !self ? ' <span class="tag tk">TK</span>' : ""}${e.credited ? ` <span class="m">(credit ${esc(e.credited)})</span>` : ""}`;
    }
    case "down": return e.actor === e.target || !e.actor ? `${nameHTML(e.target)} <span class="m">went down${e.actor ? " (self)" : ""}</span>`
      : `${nameHTML(e.actor)} <span class="ico">↓</span> ${nameHTML(e.target)} <span class="m">downed</span>`;
    case "revive": return `${nameHTML(e.actor)} <span class="ico">✚</span> ${nameHTML(e.target)} <span class="m">revived</span>`;
    case "gadget": return `${nameHTML(e.actor)} <span class="m">${ACTION_LABELS[e.sub] || esc(e.sub)}</span>${e.item ? ` ${esc(e.item)}` : ""}`;
    case "defuser": return `${e.actor ? nameHTML(e.actor) + " " : ""}<span class="tag ${e.sub === "plant" ? "pl" : "df"}">${e.sub === "plant" ? "planted" : "disabled"}</span>`;
  }
  return "";
}

function feedKinds() {
  const k = new Set();
  for (const c of $("feedFilter").querySelectorAll("input")) if (c.checked) k.add(c.dataset.kind);
  return k;
}

function renderFeed() {
  const feed = $("feed");
  feed.innerHTML = "";
  const kinds = feedKinds();
  const rows = state.events.filter((e) => kinds.has(e.kind));
  for (const e of rows) {
    const li = document.createElement("li");
    li.className = `ev ev-${e.kind}`;
    li.dataset.t = e.t;
    li.innerHTML = `<span class="t">${fmtT(e.t)}</span><span class="et">${eventHTML(e)}</span>`;
    li.onclick = () => seek(e.t - 2);
    feed.appendChild(li);
  }
}

// The feed over the map shows what has happened so far, newest on top, as the broadcast's kill feed does.
const FEED_ROWS = 7;
function updateFeedCursor() {
  const rows = [...$("feed").children];
  const past = rows.filter((li) => Number(li.dataset.t) <= state.t);
  const shown = new Set(past.slice(-FEED_ROWS));
  for (const li of rows) li.hidden = !shown.has(li);
}

function renderMarks() {
  const marks = $("marks");
  marks.innerHTML = "";
  const span = state.tMax - state.tMin || 1;
  const mark = (t, cls, title) => {
    const m = document.createElement("span");
    m.className = cls;
    m.style.left = `${Math.max(0, Math.min(100, ((t - state.tMin) / span) * 100))}%`;
    if (title) m.title = title;
    marks.appendChild(m);
  };
  // action start
  if (state.tMin < 0 && state.tMax > 0) mark(0, "start", "Action phase");
  for (const e of state.events) {
    if (e.kind === "gadget") continue; // too many for the timeline; they are in the feed
    const tc = e.kind === "kill" && e.actor ? `kill ${state.byName.get(e.actor) ? state.byName.get(e.actor).team.toLowerCase() : ""}` : e.kind === "defuser" ? e.sub : e.kind;
    mark(e.t, tc, e.kind === "kill" ? `${e.actor || "?"} ▸ ${e.target}` : e.kind);
  }
}

function renderLegend() {
  const el = $("legend");
  el.innerHTML = `<span><i class="lg dot"></i>player (size: stance)</span><span><i class="lg ring"></i>downed</span>` +
    `<span><i class="lg pin"></i>ping</span><span><i class="lg dia"></i>gadget</span><span><i class="lg drone"></i>drone</span>` +
    `<span><i class="lg kl"></i>kill</span>` +
    (state.shots.length ? `<span><i class="lg shot"></i>shot</span>` : "") + (state.effects.length ? `<span><i class="lg boom"></i>explosion</span>` : "");
  el.hidden = false;
}

// ---------- match stats ----------

function renderMatchStats() {
  const el = $("matchStats");
  const order = groupRounds();
  const rounds = order.map((i) => match.rounds[i]).filter((r) => r.summary);
  if (!rounds.length) { el.innerHTML = "<p class='m'>No round parsed yet.</p>"; return; }
  const last = rounds[rounds.length - 1].summary;
  const teamNames = last.teams.map((t) => t.name);
  const agg = new Map();
  for (const r of rounds) {
    for (const p of r.summary.players) {
      const a = agg.get(p.name) || { name: p.name, team: p.team, ops: [], rounds: 0, kills: 0, deaths: 0, assists: 0, hs: 0, ek: 0, ed: 0, kost: 0 };
      a.rounds++; a.kills += p.kills; a.deaths += p.deaths; a.assists += p.assists; a.hs += p.hs;
      a.ek += p.entryKill ? 1 : 0; a.ed += p.entryDeath ? 1 : 0; a.kost += p.kost ? 1 : 0; a.team = p.team;
      if (p.op && !a.ops.includes(p.op)) a.ops.push(p.op);
      agg.set(p.name, a);
    }
  }
  const tdm = last.mode === "TeamDeathmatchMode";
  const rows = [...agg.values()].sort((a, b) => a.team - b.team || b.kills - a.kills || a.deaths - b.deaths);
  const pct = (n, d) => (d ? `${Math.round((100 * n) / d)}%` : "–");
  let html = `<div class="ms-head"><b>${esc(teamNames[0] || "Team 0")} ${last.teams[0] ? last.teams[0].score : ""} – ${last.teams[1] ? last.teams[1].score : ""} ${esc(teamNames[1] || "Team 1")}</b>` +
    `<span class="m">${esc(last.map)} · ${esc(last.matchType)} · ${rounds.length} round${rounds.length === 1 ? "" : "s"} parsed</span>` +
    `<button class="btn" id="msClose">Close</button></div>`;
  html += `<table class="ms"><thead><tr><th>Player</th><th>Operators</th><th title="Kills">K</th><th title="Deaths">D</th><th title="Kills minus deaths">±</th>` +
    `<th title="Assists">A</th><th title="Headshot kills">HS</th>${tdm ? "" : `<th title="Opening kills – opening deaths">Entry</th><th title="Rounds with a kill, assist, plant, survival or being traded within 5 s">KOST</th>`}<th title="Rounds played">Rds</th></tr></thead><tbody>`;
  let lastTeam = null;
  for (const a of rows) {
    if (a.team !== lastTeam) {
      html += `<tr class="ms-team"><td colspan="${tdm ? 7 : 9}">${esc(teamNames[a.team] || `Team ${a.team}`)}</td></tr>`;
      lastTeam = a.team;
    }
    const color = TEAM_COLORS[(last.teams[a.team] || {}).role] || NEUTRAL;
    const pm = a.kills - a.deaths;
    html += `<tr><td><span class="swatch" style="background:${color}"></span>${esc(a.name)}</td><td class="m">${esc(a.ops.join(", "))}</td>` +
      `<td>${a.kills}</td><td>${a.deaths}</td><td class="${pm > 0 ? "pos" : pm < 0 ? "neg" : ""}">${pm > 0 ? "+" : ""}${pm}</td><td>${a.assists}</td><td>${pct(a.hs, a.kills)}</td>` +
      `${tdm ? "" : `<td>${a.ek}–${a.ed}</td><td>${pct(a.kost, a.rounds)}</td>`}<td>${a.rounds}</td></tr>`;
  }
  html += "</tbody></table>";
  if (!tdm) {
    html += `<table class="ms rounds-table"><thead><tr><th>Round</th><th>Winner</th><th>How</th><th>Site</th><th>Opening kill</th></tr></thead><tbody>`;
    for (const i of order) {
      const r = match.rounds[i];
      if (!r.summary) continue;
      const res = resultOf(i, order) || {};
      const s = r.summary;
      const who = res.team >= 0 ? `<span style="color:${TEAM_COLORS[res.role] || NEUTRAL}">${esc(s.teams[res.team].name)} (${esc(res.role || "")})</span>${res.inferred ? ' <span class="m" title="The recording ended early; from the next round\'s score">inferred</span>' : ""}`
        : '<span class="m">recording ended early</span>';
      html += `<tr data-i="${i}"><td>${roundLabel(r)}</td><td>${who}</td><td class="m">${esc(WIN_LABELS[s.how] || "")}</td><td>${esc(s.site)}</td><td class="m">${esc(s.firstBlood)}</td></tr>`;
    }
    html += "</tbody></table>";
  }
  html += `<p class="m">Kills, deaths and headshots from the kill feed; assists from the scoreboard. Players who left are counted for the rounds they played.</p>`;
  el.innerHTML = html;
  $("msClose").onclick = () => { el.hidden = true; };
  for (const tr of el.querySelectorAll("tr[data-i]")) tr.onclick = () => { el.hidden = true; selectRound(Number(tr.dataset.i)); };
}

// ---------- interaction ----------

function seek(t) {
  state.t = Math.max(state.tMin, Math.min(state.tMax, t));
  followFloor();
  draw();
}

let last = 0;
function tick(now) {
  if (state.playing) {
    const dt = last ? (now - last) / 1000 : 0;
    seek(state.t + dt * Number($("speed").value));
    if (state.t >= state.tMax) togglePlay(false);
  }
  last = now;
  requestAnimationFrame(tick);
}

function togglePlay(on = !state.playing) {
  if (!state.round) return;
  if (on && state.t >= state.tMax) state.t = state.tMin;
  state.playing = on;
  $("play").textContent = on ? "Pause" : "Play";
}

// layer choices persist between visits
const LAYER_KEY = "r6dissect.viewer.layers";
try {
  const saved = JSON.parse(localStorage.getItem(LAYER_KEY) || "{}");
  for (const id of LAYER_IDS) if (typeof saved[id] === "boolean") $(id).checked = saved[id];
} catch (_) { /* ignore */ }
function saveLayers() {
  try { localStorage.setItem(LAYER_KEY, JSON.stringify(opts())); } catch (_) { /* ignore */ }
}

for (const id of ["file", "folder"]) {
  $(id).addEventListener("change", (e) => { if (e.target.files.length) openFiles(e.target.files); e.target.value = ""; });
}
$("play").addEventListener("click", () => togglePlay());
$("matchSelect").addEventListener("change", (e) => { const order = groupRounds(e.target.value); if (order.length) selectRound(order[0]); });
$("statsBtn").addEventListener("click", () => { const el = $("matchStats"); el.hidden = !el.hidden; if (!el.hidden) renderMatchStats(); });
$("time").addEventListener("input", (e) => seek(Number(e.target.value)));
for (const id of LAYER_IDS) $(id).addEventListener("change", () => { saveLayers(); draw(); });
for (const c of $("feedFilter").querySelectorAll("input")) c.addEventListener("change", () => { if (state.round) { renderFeed(); updateFeedCursor(); } });
document.addEventListener("keydown", (e) => {
  if (e.target.tagName === "INPUT" && e.target.type !== "range" && e.target.type !== "checkbox") return;
  if (e.target.tagName === "SELECT") return;
  if (e.code === "Space") { e.preventDefault(); togglePlay(); }
  if (e.code === "ArrowRight") { e.preventDefault(); seek(state.t + 1); }
  if (e.code === "ArrowLeft") { e.preventDefault(); seek(state.t - 1); }
  if (e.code === "Period") seek(state.t + 0.1);
  if (e.code === "Comma") seek(state.t - 0.1);
  if (e.code === "BracketRight" || e.code === "PageDown") stepRound(1);
  if (e.code === "BracketLeft" || e.code === "PageUp") stepRound(-1);
  if (e.code === "Escape") { if (!$("matchStats").hidden) $("matchStats").hidden = true; else { state.follow = null; draw(); } }
  if (/^Digit[1-9]$/.test(e.code)) { const i = Number(e.code.slice(5)) - 1; if (i < state.floors.length) { state.follow = null; setFloor(i); } }
});

const stage = document.querySelector(".stage");
stage.addEventListener("dragover", (e) => { e.preventDefault(); $("drop").classList.add("over"); });
stage.addEventListener("dragleave", () => $("drop").classList.remove("over"));
stage.addEventListener("drop", (e) => {
  e.preventDefault();
  $("drop").classList.remove("over");
  droppedFiles(e.dataTransfer).then(openFiles, (err) => setStatus(`Could not read the drop: ${err.message || err}`));
});

let drag = null;
canvas.addEventListener("pointerdown", (e) => {
  drag = { x: e.clientX, y: e.clientY, vx: state.view.x, vy: state.view.y, moved: false };
  canvas.setPointerCapture(e.pointerId);
});
canvas.addEventListener("pointermove", (e) => {
  const r = canvas.getBoundingClientRect();
  state.hover = { x: e.clientX - r.left, y: e.clientY - r.top };
  if (!drag) { updateTip(); return; }
  if (Math.hypot(e.clientX - drag.x, e.clientY - drag.y) > 4) { drag.moved = true; canvas.classList.add("dragging"); }
  state.view.x = drag.vx + e.clientX - drag.x;
  state.view.y = drag.vy + e.clientY - drag.y;
  draw();
});
canvas.addEventListener("pointerup", (e) => {
  if (drag && !drag.moved) { // a click: follow the player under the pointer
    const r = canvas.getBoundingClientRect();
    const h = hitAt(e.clientX - r.left, e.clientY - r.top);
    const name = h && h.html && state.players.find((p) => h.html.startsWith(nameHTML(p.name)));
    if (name) { state.follow = state.follow === name.name ? null : name.name; draw(); }
  }
  drag = null; canvas.classList.remove("dragging");
});
canvas.addEventListener("pointerleave", () => { state.hover = null; $("tip").hidden = true; });
canvas.addEventListener("wheel", (e) => {
  e.preventDefault();
  const r = canvas.getBoundingClientRect();
  const mx = e.clientX - r.left, my = e.clientY - r.top;
  const k = Math.exp(-e.deltaY * 0.0015);
  const v = state.view;
  v.x = mx - (mx - v.x) * k;
  v.y = my - (my - v.y) * k;
  v.scale *= k;
  draw();
}, { passive: false });
canvas.addEventListener("dblclick", () => { fitView(); draw(); });

window.addEventListener("resize", resize);
resize();
requestAnimationFrame(tick);

// ?round=<url> opens an export by URL (for sharing a hosted JSON).
const roundUrl = new URLSearchParams(location.search).get("round");
if (roundUrl) {
  fetch(roundUrl).then((r) => r.json()).then((j) => showRound(j, roundUrl.split("/").pop())).catch((e) => setStatus(`Could not open ${roundUrl}: ${e.message}`));
}

// the 3D view (viewer3d.js, an ES module) reads the round through this
window.R6V = { state, sampleAt, statusAt, isDead, floorOf, actionAt, colorOf, gadgetPos, draw, seek, setFloor, esc, fmtT, nm, SHOT_SECONDS, EFFECT_SECONDS };
