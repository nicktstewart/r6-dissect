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
const TRAIL_SECONDS = 5;
const imageCache = new Map();

const $ = (id) => document.getElementById(id);
const canvas = $("map");
const ctx = canvas.getContext("2d");

const state = {
  calibration: null,
  round: null, // the export
  players: [], // {name, team, color, op, samples, deathTime}
  floors: [], // calibration floors for the round's map, each with a loaded image
  floor: 0,
  follow: null, // username the floor follows
  t: 0,
  tMin: 0,
  tMax: 1,
  playing: false,
  view: { scale: 1, x: 0, y: 0 },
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

// match.rounds: {file, label, number, status: queued|parsing|done|error, json, summary, error}
const match = { rounds: [], current: -1, token: 0 };

function roundNumberOf(name) {
  const m = /-R(\d+)\.(rec|json)$/i.exec(name);
  return m ? Number(m[1]) : null;
}

function openFiles(files) {
  const rounds = [...files]
    .filter((f) => /\.(rec|json)$/i.test(f.name))
    .map((f) => ({ file: f, number: roundNumberOf(f.name), status: "queued", json: null, summary: null }))
    .sort((a, b) => (a.number ?? 1e9) - (b.number ?? 1e9) || a.file.name.localeCompare(b.file.name));
  if (!rounds.length) {
    setStatus("No .rec or .json files there. Open a round replay, several rounds, or a match folder.");
    return;
  }
  rounds.forEach((r, i) => { r.label = r.number != null ? `R${r.number}` : `#${i + 1}`; });
  const token = ++match.token;
  match.rounds = rounds;
  match.current = -1;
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

function summarize(round) {
  const teams = (round.teams || []).map((t) => ({ name: cleanName(t.name), score: t.score, won: t.won, role: t.role }));
  const winner = teams.find((t) => t.won);
  return { site: cleanName(round.site), teams, winnerRole: winner ? winner.role : null };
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
  const base = `${r.label} of ${match.rounds.length}: ${state.round.map.name}, ${cleanName(state.round.site)}`;
  const grid = state.floors.length === 1 && state.floors[0].grid ? " · no floor plan yet: all floors on a 5 m grid" : "";
  setStatus((done < match.rounds.length ? `${base} · parsed ${done}/${match.rounds.length} rounds…` : base) + grid);
}

function renderRounds() {
  const nav = $("rounds");
  nav.hidden = match.rounds.length < 2;
  if (nav.hidden) return;
  // Match score from the last parsed round (team 0 and team 1 keep their index across rounds).
  const last = [...match.rounds].reverse().find((r) => r.summary);
  const head = $("matchScore");
  const t = last && last.summary.teams;
  head.textContent = t && t.length === 2 ? `${t[0].name} ${t[0].score} – ${t[1].score} ${t[1].name}` : "Match";
  const list = $("roundList");
  list.innerHTML = "";
  match.rounds.forEach((r, i) => {
    const b = document.createElement("button");
    b.className = "round";
    b.setAttribute("aria-pressed", String(i === match.current));
    const s = r.summary;
    const score = s && s.teams.length === 2 ? `${s.teams[0].score}–${s.teams[1].score}` : r.status === "error" ? "error" : "…";
    b.innerHTML = `<span class="rl"></span><span class="rs"></span>`;
    b.children[0].textContent = r.label;
    b.children[1].textContent = score;
    if (s && s.winnerRole) b.style.setProperty("--win", TEAM_COLORS[s.winnerRole] || "transparent");
    b.title = s ? `${r.label}: ${s.site}${s.winnerRole ? ` · ${s.winnerRole} won` : ""}` : r.status === "error" ? r.error : `${r.label}: parsing`;
    b.onclick = () => selectRound(i);
    list.appendChild(b);
  });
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
  // tick -> round time (seconds; negative in prep), from every movement sample.
  const pairs = new Map();
  for (const m of round.movement || []) for (const s of m.samples) pairs.set(s.tick, s.time);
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

async function showRound(round, name) {
  if (!round.movement || !round.movement.length) {
    throw new Error("no movement in this export: export with r6-dissect -m round.rec");
  }
  state.calibration = state.calibration || (await loadCalibration());
  const mapName = round.map && round.map.name;
  const cal = state.calibration.maps[mapName];

  const tickTime = buildTickClock(round);
  const headerPlayers = round.players || [];
  const deaths = new Map((round.deaths || []).map((d) => [d.username, tickTime(d.tick)]));
  state.round = round;
  state.players = round.movement.map((m) => {
    const hp = headerPlayers.find((p) => p.username === m.username) || {};
    const team = hp.role || teamRole(round, m.teamIndex);
    const samples = m.samples.slice().sort((a, b) => a.time - b.time);
    return {
      name: m.username || "(no name)",
      team,
      color: TEAM_COLORS[team] || "#888",
      op: hp.operator ? hp.operator.name : "",
      samples,
      deathTime: deaths.has(m.username) ? deaths.get(m.username) : null,
    };
  });
  state.players.sort((a, b) => (a.team === b.team ? a.name.localeCompare(b.name) : a.team === "Attack" ? -1 : 1));

  const all = state.players.flatMap((p) => [p.samples[0].time, p.samples[p.samples.length - 1].time]);
  state.tMin = Math.min(...all);
  state.tMax = Math.max(...all);
  state.t = Math.max(state.tMin, Math.min(0, state.tMax)); // start of the action phase
  state.follow = null;

  const sameMap = state.mapName === mapName;
  state.mapName = mapName;
  const base = state.calibration._about.imageBase;
  const keepGrid = !cal && sameMap && state.floors.length === 1 && state.floors[0].grid; // same grid across a match's rounds
  state.floors = cal ? cal.floors.map((f) => ({ ...f, img: imageCache.get(base + f.file) || null })) : keepGrid ? state.floors : [gridFloor(state.players)];
  await Promise.all(state.floors.map((f) => f.img ? null : new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.onload = () => { f.img = img; imageCache.set(base + f.file, img); resolve(); };
    img.onerror = () => resolve();
    img.src = base + f.file;
  })));
  state.floor = busiestFloor();

  $("drop").classList.add("hidden");
  const slider = $("time");
  slider.min = state.tMin; slider.max = state.tMax; slider.value = state.t;
  renderFloors();
  renderPlayers();
  renderFeed(tickTime);
  if (!sameMap) fitView(); // keep the zoom between rounds of one match
  setStatus(`${name}: ${mapName}, round ${round.roundNumber != null ? round.roundNumber + 1 : "?"}, ${state.players.length} players` +
    (cal ? "" : ` (no floor plan for ${mapName} yet: all floors on a 5 m grid)`));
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

function sampleAt(p, t) {
  const s = p.samples;
  if (!s.length || t < s[0].time) return null;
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
    stance: a.stance,
    dead: p.deathTime !== null && t >= p.deathTime,
  };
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
  if (!f || !(f.img || f.grid)) return;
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

function draw() {
  const dpr = window.devicePixelRatio || 1;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  if (!state.round) return;
  const floor = state.floors[state.floor];
  const v = state.view;
  ctx.setTransform(dpr * v.scale, 0, 0, dpr * v.scale, dpr * v.x, dpr * v.y);
  if (floor.img) ctx.drawImage(floor.img, 0, 0);
  const px = 1 / v.scale; // one screen pixel in image units
  if (floor.grid) drawGrid(floor, px);

  const opts = { trails: $("trails").checked, aim: $("aim").checked, names: $("names").checked, others: $("others").checked };

  // plants and disables
  for (const a of state.round.defuserActions || []) {
    if (!a.position || state.t < a.start.time) continue;
    if (floorOf(a.position.z) !== state.floor) continue;
    const [x, y] = worldToImage(floor, a.position.x, a.position.y);
    ctx.fillStyle = a.kind === "plant" ? "#c93" : "#3a9";
    ctx.globalAlpha = a.completed ? 1 : 0.5;
    ctx.fillRect(x - 7 * px, y - 7 * px, 14 * px, 14 * px);
    ctx.globalAlpha = 1;
  }

  for (const p of state.players) {
    const s = sampleAt(p, state.t);
    if (!s || s.gone) continue;
    const onFloor = floorOf(s.z) === state.floor;
    if (!onFloor && !opts.others) continue;
    const alpha = onFloor ? 1 : 0.25;

    if (opts.trails && !s.dead) {
      ctx.strokeStyle = p.color;
      ctx.globalAlpha = 0.5 * alpha;
      ctx.lineWidth = 2 * px;
      ctx.beginPath();
      let started = false;
      for (const q of p.samples) {
        if (q.time < state.t - TRAIL_SECONDS) continue;
        if (q.time > state.t) break;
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
      if (opts.aim) {
        const a = screenAngle(floor, s.aimYaw || s.yaw);
        ctx.strokeStyle = p.color;
        ctx.lineWidth = 1.5 * px;
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.lineTo(x + Math.cos(a) * 40 * px, y + Math.sin(a) * 40 * px);
        ctx.stroke();
      }
      const r = (s.stance < -0.5 ? 4 : s.stance < 0.5 ? 5 : 6) * px; // prone, crouched, standing
      ctx.fillStyle = p.color;
      ctx.beginPath();
      ctx.arc(x, y, r, 0, Math.PI * 2);
      ctx.fill();
      ctx.lineWidth = (p.name === state.follow ? 3 : 1.5) * px;
      ctx.strokeStyle = p.name === state.follow ? "#fff" : "rgba(0,0,0,.6)";
      ctx.stroke();
    }
    if (opts.names) {
      ctx.font = `${12 * px}px system-ui, sans-serif`;
      ctx.lineWidth = 3 * px;
      ctx.strokeStyle = "rgba(0,0,0,.7)";
      ctx.fillStyle = "#fff";
      const label = p.op ? `${p.name} · ${p.op}` : p.name;
      ctx.strokeText(label, x + 9 * px, y - 7 * px);
      ctx.fillText(label, x + 9 * px, y - 7 * px);
    }
    ctx.globalAlpha = 1;
  }
  updateClock();
  updatePlayerList();
}

function updateClock() {
  const t = state.t;
  let label;
  if (t < 0) label = `Prep ${fmt(-t)}`;
  else {
    const plant = (state.round.defuserActions || []).find((a) => a.kind === "plant" && a.completed);
    label = plant && t >= plant.end.time ? `Planted +${fmt(t - plant.end.time)}` : `Action ${fmt(t)}`;
  }
  $("clock").textContent = label;
  $("time").value = t;
}

function fmt(sec) {
  const s = Math.max(0, sec);
  return `${Math.floor(s / 60)}:${(s % 60).toFixed(1).padStart(4, "0")}`;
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
}

function setFloor(i) {
  if (i === state.floor) return;
  state.floor = i;
  [...$("floors").children].forEach((b, j) => b.setAttribute("aria-pressed", String(j === i)));
  draw();
}

function renderPlayers() {
  const el = $("players");
  el.innerHTML = "";
  for (const p of state.players) {
    const li = document.createElement("li");
    li.dataset.name = p.name;
    li.innerHTML = `<span class="swatch" style="background:${p.color}"></span><span class="n"></span><span class="op"></span>`;
    li.querySelector(".n").textContent = p.name;
    li.querySelector(".op").textContent = p.op;
    li.title = "Follow this player's floor";
    li.onclick = () => { state.follow = state.follow === p.name ? null : p.name; followFloor(); draw(); };
    el.appendChild(li);
  }
}

function updatePlayerList() {
  for (const li of $("players").children) {
    const p = state.players.find((q) => q.name === li.dataset.name);
    li.classList.toggle("dead", p.deathTime !== null && state.t >= p.deathTime);
    li.classList.toggle("selected", p.name === state.follow);
  }
}

function followFloor() {
  if (!state.follow) return;
  const p = state.players.find((q) => q.name === state.follow);
  const s = p && sampleAt(p, state.t);
  if (s && !s.dead) setFloor(floorOf(s.z));
}

function renderFeed(tickTime) {
  const feed = $("feed"), marks = $("marks");
  feed.innerHTML = ""; marks.innerHTML = "";
  const span = state.tMax - state.tMin || 1;
  const mark = (t, cls) => {
    const m = document.createElement("span");
    if (cls) m.className = cls;
    m.style.left = `${((t - state.tMin) / span) * 100}%`;
    marks.appendChild(m);
  };
  const kills = (state.round.matchFeedback || []).filter((u) => u.type && u.type.name === "Kill");
  const rows = (state.round.deaths || []).map((d) => {
    const k = kills.find((u) => u.target === d.username);
    return { t: tickTime(d.tick), text: k ? `${k.username} ▸ ${d.username}${k.headshot ? " (HS)" : ""}` : `${d.username} died` };
  }).sort((a, b) => a.t - b.t);
  for (const r of rows) {
    const li = document.createElement("li");
    li.innerHTML = `<span class="t"></span><span></span>`;
    li.children[0].textContent = r.t < 0 ? `P ${fmt(-r.t)}` : fmt(r.t);
    li.children[1].textContent = r.text;
    li.onclick = () => seek(r.t - 2);
    feed.appendChild(li);
    mark(r.t);
  }
  for (const a of state.round.defuserActions || []) if (a.kind === "plant" && a.completed) mark(a.end.time, "plant");
  if (!rows.length) feed.innerHTML = "<li>No kills recorded.</li>";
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

for (const id of ["file", "folder"]) {
  $(id).addEventListener("change", (e) => { if (e.target.files.length) openFiles(e.target.files); e.target.value = ""; });
}
$("play").addEventListener("click", () => togglePlay());
$("time").addEventListener("input", (e) => seek(Number(e.target.value)));
for (const id of ["trails", "aim", "names", "others"]) $(id).addEventListener("change", draw);
document.addEventListener("keydown", (e) => {
  if (e.target.tagName === "INPUT" && e.target.type !== "range" && e.target.type !== "checkbox") return;
  if (e.code === "Space") { e.preventDefault(); togglePlay(); }
  if (e.code === "ArrowRight") seek(state.t + 1);
  if (e.code === "ArrowLeft") seek(state.t - 1);
  if (e.code === "BracketRight" || e.code === "PageDown") selectRound(match.current + 1);
  if (e.code === "BracketLeft" || e.code === "PageUp") selectRound(match.current - 1);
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
  drag = { x: e.clientX, y: e.clientY, vx: state.view.x, vy: state.view.y };
  canvas.setPointerCapture(e.pointerId);
  canvas.classList.add("dragging");
});
canvas.addEventListener("pointermove", (e) => {
  if (!drag) return;
  state.view.x = drag.vx + e.clientX - drag.x;
  state.view.y = drag.vy + e.clientY - drag.y;
  draw();
});
canvas.addEventListener("pointerup", () => { drag = null; canvas.classList.remove("dragging"); });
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
