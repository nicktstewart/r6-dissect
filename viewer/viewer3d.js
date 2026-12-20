// r6-dissect viewer: the 3D view.
//
// Everything here comes from the replay itself (docs/format): players' positions, stance and aim, shots,
// explosions, the holes the replay's hits open in walls, and placed reinforcements and barricades. The floor
// plans are drawn as flat layers at each floor's height. A map model is optional: a .glb the user builds from
// their own game installation (docs/3d.md); it stays in this browser and is never uploaded.

import * as THREE from "three";
import { OrbitControls } from "three/addons/controls/OrbitControls.js";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";

const V = window.R6V;
const S = V.state;
const $ = (id) => document.getElementById(id);

const MODE_KEY = "r6dissect.viewer.mode";
// Map models are built from the user's own game files by the r6replay desktop app (r6-maps), never hosted: the
// web viewer offers no way to load one. The desktop app sets window.R6V_DESKTOP (or runs inside Tauri).
const DESKTOP = !!(window.R6V_DESKTOP || window.__TAURI__ || window.__TAURI_INTERNALS__);
const CAMERAS = ["orbit", "follow", "eyes", "drone", "top"];
const CAMERA_LABELS = { orbit: "Free", follow: "Follow", eyes: "Eyes", drone: "Drone", top: "Top" };
const DRONE_EYE = 0.12; // the drone camera over the drone's recorded position, metres
const DRONE_FOV = 78, VIEW_FOV = 55, OVER_FOV = 65;
const DRONE_MODE_KEY = "r6dissect.viewer.droneMode";
const EYE = { stand: 1.62, crouch: 1.05, prone: 0.35 };
const FORTIFY_SIZE = { // metres: width, height, thickness (docs/format/entities.md: anchors)
  reinforcement: [1.15, 2.5, 0.4], // thicker than the panel so it shows on both faces of the wall
  "hatch reinforcement": [1.2, 1.2, 0.3],
  barricade: [1.2, 2.2, 0.04],
  "hatch cover": [1.2, 1.2, 0.04],
};
const COLORS = { reinforcement: 0x4a86d4, barricade: 0xc0503c, hole: 0x111111, floorHole: 0x000000 };

// ---------- setup ----------

const stage = document.querySelector(".stage");
const canvas2d = $("map");
const canvas = document.createElement("canvas");
canvas.id = "map3d";
canvas.hidden = true;
stage.insertBefore(canvas, canvas2d.nextSibling);
const labels = document.createElement("div");
labels.className = "labels3d";
labels.hidden = true;
stage.appendChild(labels);

const renderer = new THREE.WebGLRenderer({ canvas, antialias: true });
renderer.localClippingEnabled = true;
renderer.setClearColor(0x15181d);
const scene = new THREE.Scene();
scene.add(new THREE.HemisphereLight(0xffffff, 0x404850, 2.2));
const sun = new THREE.DirectionalLight(0xffffff, 1.4);
sun.position.set(0.4, -0.6, 1);
scene.add(sun);
const fill = new THREE.DirectionalLight(0xdfe8ff, 0.55); // from the other side, so walls facing away still read
fill.position.set(-0.6, 0.8, 0.35);
scene.add(fill);

const camera = new THREE.PerspectiveCamera(55, 1, 0.05, 2000);
camera.up.set(0, 0, 1);
const controls = new OrbitControls(camera, canvas);
controls.enableDamping = true; // glides to a stop
controls.dampingFactor = 0.15;
controls.screenSpacePanning = false; // right-drag pans along the ground
controls.zoomToCursor = true; // the wheel zooms towards what is under the pointer
controls.minDistance = 0.5;
controls.maxDistance = 900;
controls.addEventListener("change", () => { dirty = true; });
// Frames are drawn by tick() (requestAnimationFrame) only when something changed or the camera is moving.
let dirty = true;

const clip = new THREE.Plane(new THREE.Vector3(0, 0, -1), 1e6); // cuts everything above the shown floor
const clipPlanes = [clip];

const roundGroup = new THREE.Group(); // floors, holes, fortifications: rebuilt per round
const dynGroup = new THREE.Group(); // players, shots, effects: updated per frame
const mapGroup = new THREE.Group(); // the optional map model
scene.add(roundGroup, dynGroup, mapGroup);

const view = {
  on: false,
  camera: "orbit",
  floorZ: [], // floor surface height per calibrated floor
  floorMeshes: [],
  holes: [], // {mesh, t}
  fortify: [], // {mesh, g}
  players: new Map(), // name -> figure
  shots: null,
  effects: [],
  mapName: "",
  model: null, // {name, scene}
  framed: false,
  followInfo: null, // the followed player this frame: {s, eye, ...}
  chase: { yaw: 0, pitch: 0, dist: 4.5 }, // follow camera: the user's swing around the aim, and distance
  camPos: new THREE.Vector3(), // follow and eyes cameras, eased
  camTarget: new THREE.Vector3(),
  camInit: false,
  aimHit: null, // where the followed player's aim meets the level: {dist, point}
  focus: null, // double-click focus: {target, pos} the orbit camera glides to
  xray: true, // players show through walls and floors
  panels: [], // the level's breakable wall and floor panels (r6-maps): {entity, shape, min, max}
  objects: new Set(), // ids of the level's breakable furniture and decor (r6-maps)
  inputs: {}, // the game's destruction inputs by id (r6-maps): {strength, box, radius, fragments}
  clipZ: 1e6, // the cut above the shown floor; lifted while the camera is inside that floor
  drones: [], // {g, group}: every drone of the round
  drone: null, // the drone the drone camera looks through (a gadget of S.gadgets)
  droneLook: { yaw: 0, pitch: 0 }, // the user's look around from the drone's facing, radians
  // the drone camera: "over" sits just behind and above the drone and swings around it (as Follow does for a
  // player), "pov" looks through the drone's own camera (as Eyes does)
  droneMode: "over",
  droneOrbit: { yaw: 0, pitch: 0.5, dist: 1.6 }, // "over": the swing around the drone's facing, radians, and metres
  droneSight: null, // the drone camera's position and facing this frame: {pos, dir}
};
try { if (localStorage.getItem(DRONE_MODE_KEY) === "pov") view.droneMode = "pov"; } catch (_) { /* private mode */ }
try { view.xray = localStorage.getItem("r6dissect.viewer.xray") !== "0"; } catch (_) { /* private mode */ }

// ---------- the mode switch and toolbar ----------

const bar = document.createElement("div");
bar.className = "view3d-bar";
bar.innerHTML = `<div class="seg" role="group" aria-label="View">
    <button class="btn" data-mode="2d" aria-pressed="true">2D</button><button class="btn" data-mode="3d" aria-pressed="false">3D</button>
  </div>
  <div class="seg cams" role="group" aria-label="Camera" hidden>${CAMERAS.map((c) => `<button class="btn" data-cam="${c}" title="${camTitle(c)}">${CAMERA_LABELS[c]}</button>`).join("")}</div>
  <label class="btn model-btn" hidden title="A map model you built from your own game files (docs/3d.md). It stays in this browser.">Map model…<input id="modelFile" type="file" accept=".glb" hidden></label>
  <label class="chk plan-chk" hidden><input id="planUnder" type="checkbox" checked> Floor plan</label>
  <label class="chk xray-chk" hidden title="Players behind walls or on other floors show as outlines"><input id="xray" type="checkbox"> See through</label>`;
stage.appendChild(bar);

// the drone camera's panel: which drone, whose, and who is in its line of sight
const dronePanel = document.createElement("div");
dronePanel.className = "drone3d";
dronePanel.hidden = true;
dronePanel.innerHTML = `<button class="btn" data-step="-1" title="Previous drone (Up)" aria-label="Previous drone">&#8249;</button>
  <div class="who"><div class="seg modes" role="group" aria-label="Drone camera"><button class="btn" data-dmode="over" title="Just behind and above the drone: drag to swing around it, wheel for distance (C switches)">Over the drone</button><button class="btn" data-dmode="pov" title="Through the drone's own camera: drag to look around (C switches)">Drone's view</button></div><div class="name"></div><div class="m when"></div><div class="m sees" title="Players with nothing of the map model between them and the drone's camera. Holes blown in walls and floors are not counted"></div></div>
  <button class="btn" data-step="1" title="Next drone (Down)" aria-label="Next drone">&#8250;</button>
  <button class="btn prep-btn" title="The moment the action phase starts: every prep drone where it was left">End of prep</button>`;
stage.appendChild(dronePanel);
dronePanel.addEventListener("click", (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  if (b.dataset.step) stepDrone(Number(b.dataset.step));
  if (b.dataset.dmode) setDroneMode(b.dataset.dmode);
  if (b.classList.contains("prep-btn")) V.seek(-0.05);
});

function camTitle(c) {
  return {
    orbit: "As in the game's replay: drag to look around, W A S D to move, wheel (or Q and E) down and up, Alt slower, Shift and Ctrl a floor up and down. Double-click a spot to go to it, F to frame the round. V cycles cameras",
    follow: "Behind the followed player, looking where they aim (click a player to follow). Drag to swing around, wheel for distance, double-click to reset",
    eyes: "The followed player's own view along their aim",
    drone: "A drone: from just behind it, or through its own camera (C switches). Up and Down (or the arrows in the panel) flip through the drones out at this moment. Drag to look around, wheel for distance, double-click to reset",
    top: "Straight down: drag to pan, wheel to zoom",
  }[c];
}

bar.addEventListener("click", (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  if (b.dataset.mode) setMode(b.dataset.mode === "3d");
  if (b.dataset.cam) setCamera(b.dataset.cam);
});
$("modelFile").addEventListener("change", (e) => { const f = e.target.files[0]; if (f) loadModelFile(f); e.target.value = ""; });
$("planUnder").addEventListener("change", (e) => {
  try { localStorage.setItem("r6dissect.viewer.plan", e.target.checked ? "1" : "0"); } catch (_) { /* private mode */ }
  applyFloors(); render();
});
$("xray").checked = view.xray;
$("xray").addEventListener("change", (e) => {
  view.xray = e.target.checked;
  try { localStorage.setItem("r6dissect.viewer.xray", view.xray ? "1" : "0"); } catch (_) { /* private mode */ }
  frame();
});

function setMode(on) {
  view.on = on;
  try { localStorage.setItem(MODE_KEY, on ? "3d" : "2d"); } catch (_) { /* private mode */ }
  canvas.hidden = !on;
  canvas2d.hidden = on;
  labels.hidden = !on;
  stage.classList.toggle("is3d", on);
  for (const b of bar.querySelectorAll("[data-mode]")) b.setAttribute("aria-pressed", String((b.dataset.mode === "3d") === on));
  bar.querySelector(".cams").hidden = !on;
  bar.querySelector(".model-btn").hidden = !on || !DESKTOP;
  bar.querySelector(".plan-chk").hidden = !on || !view.model;
  bar.querySelector(".xray-chk").hidden = !on;
  dronePanel.hidden = !on || view.camera !== "drone";
  if (on) {
    resize();
    if (S.round && view.ready && !view.built) buildRound();
    frame();
  } else {
    $("tip").hidden = true;
    V.draw();
  }
}

function setCamera(c) {
  if ((c === "follow" || c === "eyes") && !S.follow) {
    const first = S.players.find((p) => V.sampleAt(p, S.t));
    if (first) S.follow = first.name;
  }
  if (c === "drone" && !view.drone) view.drone = firstDrone();
  const was = view.camera;
  view.camera = c;
  dronePanel.hidden = !view.on || c !== "drone";
  camera.fov = c !== "drone" ? VIEW_FOV : view.droneMode === "pov" ? DRONE_FOV : OVER_FOV;
  camera.updateProjectionMatrix();
  for (const b of bar.querySelectorAll("[data-cam]")) b.setAttribute("aria-pressed", String(b.dataset.cam === c));
  controls.enabled = c === "top"; // the free camera flies on its own (freeLook, fly)
  controls.enableRotate = c !== "top";
  controls.mouseButtons.LEFT = c === "top" ? THREE.MOUSE.PAN : THREE.MOUSE.ROTATE;
  view.focus = null;
  if ((was === "follow" || was === "eyes") && controls.enabled) {
    // carry on from where the follow camera was looking
    controls.target.copy(view.camTarget);
    if (controls.target.distanceTo(camera.position) < 2) controls.target.copy(camera.position).add(camera.getWorldDirection(new THREE.Vector3()).multiplyScalar(4));
  }
  if (c === "orbit") lookAlong(controls.target.clone().sub(camera.position));
  if (c === "top") {
    const t = controls.target;
    camera.position.set(t.x, t.y - 0.01, t.z + Math.max(25, camera.position.distanceTo(t)));
  }
  if (c === "follow" || c === "eyes" || c === "drone") {
    view.chase.yaw = 0; view.chase.pitch = 0;
    view.droneLook.yaw = 0; view.droneLook.pitch = 0;
    Object.assign(view.droneOrbit, { yaw: 0, pitch: 0.5 });
    view.camInit = false;
  }
  frame();
  V.draw();
}

// keys: V cycles cameras, F frames the round. The free camera moves as the game's replay camera does: W A S D
// across the ground where it faces, Q and E (or the wheel) down and up, Alt slower, Shift and Ctrl a floor up and
// down.
const FLY = new Set(["KeyW", "KeyA", "KeyS", "KeyD", "KeyQ", "KeyE"]);
const held = new Set();
window.addEventListener("keydown", (e) => {
  if (!view.on || e.target.closest?.("input, select, textarea") || e.metaKey) return;
  if (e.key === "Alt") { held.add("Alt"); e.preventDefault(); return; }
  if ((e.key === "Shift" || e.key === "Control") && !e.repeat && view.camera === "orbit") { floorStep(e.key === "Shift" ? 1 : -1); e.preventDefault(); return; }
  if (e.ctrlKey || e.altKey) return;
  if (e.code === "KeyV") setCamera(CAMERAS[(CAMERAS.indexOf(view.camera) + 1) % CAMERAS.length]);
  if (e.code === "KeyF") { if (view.camera !== "orbit") setCamera("orbit"); frameRound(); }
  if (view.camera === "drone" && e.code === "KeyC") setDroneMode(view.droneMode === "pov" ? "over" : "pov");
  if (view.camera === "drone" && (e.code === "ArrowUp" || e.code === "ArrowDown")) { stepDrone(e.code === "ArrowDown" ? 1 : -1); e.preventDefault(); }
  if (FLY.has(e.code)) {
    if (view.camera !== "orbit") setCamera("orbit");
    held.add(e.code);
    e.preventDefault();
  }
});
window.addEventListener("keyup", (e) => { held.delete(e.code); if (e.key === "Alt") held.delete("Alt"); });
window.addEventListener("blur", () => held.clear());

// the free camera's heading and pitch (radians): it turns about itself, like a player's view
const look = { yaw: 0, pitch: -0.3 };
function lookAlong(d) {
  if (d.lengthSq() < 1e-8) return;
  look.yaw = Math.atan2(d.y, d.x);
  look.pitch = THREE.MathUtils.clamp(Math.atan2(d.z, Math.hypot(d.x, d.y)), -1.55, 1.55);
  aimFree();
}
function aimFree() {
  const d = new THREE.Vector3(Math.cos(look.pitch) * Math.cos(look.yaw), Math.cos(look.pitch) * Math.sin(look.yaw), Math.sin(look.pitch));
  camera.up.set(0, 0, 1);
  controls.target.copy(camera.position).addScaledVector(d, 4); // others read where the camera looks from the target
  camera.lookAt(controls.target);
  dirty = true;
}

// Shift and Ctrl: the floor above or below, and the camera with it by that floor's height
// Shift and Ctrl: the floor above or below, with the camera at a player's head height on it (as in the game)
const HEAD = 1.6;
function floorStep(dir) {
  const i = S.floor + dir;
  if (i < 0 || i >= S.floors.length) return;
  camera.position.z = standZ(i) + HEAD;
  aimFree();
  S.follow = null;
  V.setFloor(i);
}

// standZ: the height players stand at on a floor, checked against the level when there is one (levelFloors).
function standZ(i) {
  return view.levelFloorZ?.[i] ?? view.floorZ[i] ?? 0;
}

// levelFloors checks each floor's height against the level: the players' most common height when the level has a
// floor there, else the height with the most upward-facing area in the floor's band (from the floor plans; 4 m
// when open above or below).
function levelFloors(g) {
  const area = new Map(); // 10 cm bin -> m²
  // only where the round's players went: the streets and roofs around a building are flat too
  const box = [Infinity, Infinity, -Infinity, -Infinity];
  for (const p of S.players) for (let k = 0; k < p.samples.length; k += 10) {
    const q = p.samples[k];
    box[0] = Math.min(box[0], q.x); box[1] = Math.min(box[1], q.y); box[2] = Math.max(box[2], q.x); box[3] = Math.max(box[3], q.y);
  }
  for (const { pos, idx } of g.parts) {
    for (let t = 0; t < idx.length; t += 3) {
      const a = idx[t] * 3, b = idx[t + 1] * 3, c = idx[t + 2] * 3;
      const cx = (pos[a] + pos[b] + pos[c]) / 3, cy = (pos[a + 1] + pos[b + 1] + pos[c + 1]) / 3;
      if (cx < box[0] || cx > box[2] || cy < box[1] || cy > box[3]) continue;
      const ux = pos[b] - pos[a], uy = pos[b + 1] - pos[a + 1], uz = pos[b + 2] - pos[a + 2];
      const vx = pos[c] - pos[a], vy = pos[c + 1] - pos[a + 1], vz = pos[c + 2] - pos[a + 2];
      const nx = uy * vz - uz * vy, ny = uz * vx - ux * vz, nz = ux * vy - uy * vx;
      const len = Math.hypot(nx, ny, nz);
      if (!len || Math.abs(nz) / len < 0.95) continue;
      const k = Math.round((pos[a + 2] + pos[b + 2] + pos[c + 2]) / 3 / 0.1);
      area.set(k, (area.get(k) || 0) + len / 2);
    }
  }
  return S.floors.map((f, i) => {
    const lo = f.z[0] ?? (f.z[1] !== null ? f.z[1] - 4 : -Infinity);
    const hi = f.z[1] ?? (f.z[0] !== null ? f.z[0] + 4 : Infinity);
    let best = null;
    let near = 0; // area at the players' own height
    for (const [k, m] of area) {
      if (k * 0.1 >= lo && k * 0.1 < hi && (!best || m > best.m)) best = { k, m };
      if (Math.abs(k * 0.1 - view.floorZ[i]) <= 0.15) near += m;
    }
    // where players stand is right when the level has a real floor there (Kafe 1F: 0.0 m, not the street at
    // 0.5 m); a stair landing has little area (Kafe 3F: 6.8 m, the floor is at 8.8 m)
    if (!best || near >= 0.2 * best.m) return view.floorZ[i];
    return best.k * 0.1;
  });
}

const FLY_SPEED = 6, FLY_SLOW = 1.5; // m/s
function fly(dt) {
  if (view.camera !== "orbit" || ![...held].some((k) => FLY.has(k))) return false;
  const fwd = new THREE.Vector3(Math.cos(look.yaw), Math.sin(look.yaw), 0);
  const right = new THREE.Vector3(fwd.y, -fwd.x, 0);
  const m = new THREE.Vector3();
  if (held.has("KeyW")) m.add(fwd);
  if (held.has("KeyS")) m.sub(fwd);
  if (held.has("KeyD")) m.add(right);
  if (held.has("KeyA")) m.sub(right);
  if (held.has("KeyE")) m.z += 1;
  if (held.has("KeyQ")) m.z -= 1;
  if (!m.lengthSq()) return false;
  m.normalize().multiplyScalar((held.has("Alt") ? FLY_SLOW : FLY_SPEED) * dt);
  camera.position.add(m);
  aimFree();
  view.focus = null;
  return true;
}

function resize() {
  const r = stage.getBoundingClientRect();
  renderer.setPixelRatio(Math.min(1.5, window.devicePixelRatio || 1)); // sharper costs a lot of fill on big screens
  renderer.setSize(r.width, r.height, false);
  canvas.style.width = `${r.width}px`;
  canvas.style.height = `${r.height}px`;
  camera.aspect = r.width / Math.max(1, r.height);
  camera.updateProjectionMatrix();
  render();
}
window.addEventListener("resize", resize);

// ---------- a round ----------

function round() {
  view.built = false;
  view.ready = true; // showRound has loaded the floors
  if (view.on) { buildRound(); frame(); }
}

function clear(group) {
  for (const o of [...group.children]) {
    group.remove(o);
    o.traverse((x) => {
      if (x.geometry) x.geometry.dispose();
      if (x.material) for (const m of [].concat(x.material)) { if (!m || !m.dispose) continue; if (m.map) m.map.dispose(); m.dispose(); }
    });
  }
}

function buildRound() {
  view.built = true;
  clear(roundGroup);
  clear(dynGroup);
  labels.innerHTML = "";
  view.players.clear();
  view.holes = [];
  view.fortify = [];
  view.effects = [];
  view.drones = [];
  if (view.drone && !S.gadgets.includes(view.drone)) view.drone = null; // another round
  const r = S.round;

  // floor heights: where players stand most on each floor (a floor's range also holds its stairs, and roofs and
  // basements at other heights: Kafe's 3F range has 2F's roofs at 7 m and the rooms at 8.8 m)
  view.floorZ = S.floors.map((f, i) => {
    const bins = new Map();
    let n = 0;
    for (const p of S.players) for (let k = 0; k < p.samples.length; k += 5) {
      const q = p.samples[k];
      if (V.floorOf(q.z) !== i) continue;
      const b = Math.round(q.z / 0.2);
      if (!bins.has(b)) bins.set(b, []);
      bins.get(b).push(q.z);
      n++;
    }
    if (n > 20) {
      const zs = [...bins.values()].sort((a, b) => b.length - a.length)[0].sort((a, b) => a - b);
      return zs[Math.floor(zs.length / 2)];
    }
    if (f.z[0] !== null) return f.z[0] + 0.5;
    if (f.z[1] !== null) return f.z[1] - 3.5;
    return 0;
  });

  // floor plans as flat layers
  view.floorMeshes = S.floors.map((f, i) => {
    const m = f.matrix, o = f.offset;
    const det = m[0][0] * m[1][1] - m[0][1] * m[1][0];
    const w = f.img ? f.img.width : f.width, h = f.img ? f.img.height : f.height;
    const toWorld = (u, v) => {
      const a = u - o[0], b = v - o[1];
      return [(m[1][1] * a - m[0][1] * b) / det, (-m[1][0] * a + m[0][0] * b) / det];
    };
    const z = view.floorZ[i] - 0.03;
    const corners = [toWorld(0, h), toWorld(w, h), toWorld(w, 0), toWorld(0, 0)];
    if (!corners.every(([x, y]) => Number.isFinite(x) && Number.isFinite(y))) { // the floor plan did not load
      const empty = new THREE.Group(); empty.material = { opacity: 1 }; roundGroup.add(empty); return empty;
    }
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.Float32BufferAttribute(corners.flatMap(([x, y]) => [x, y, z]), 3));
    g.setAttribute("uv", new THREE.Float32BufferAttribute([0, 0, 1, 0, 1, 1, 0, 1], 2));
    g.setIndex([0, 1, 2, 0, 2, 3]);
    let mat;
    if (f.img) {
      const tex = new THREE.Texture(f.img);
      tex.colorSpace = THREE.SRGBColorSpace;
      tex.anisotropy = 4;
      tex.needsUpdate = true;
      mat = new THREE.MeshBasicMaterial({ map: tex, transparent: true, side: THREE.DoubleSide, depthWrite: false });
    } else {
      mat = new THREE.MeshBasicMaterial({ color: 0x2a3038, transparent: true, side: THREE.DoubleSide, depthWrite: false });
    }
    const mesh = new THREE.Mesh(g, mat);
    mesh.renderOrder = -1;
    roundGroup.add(mesh);
    if (f.img) {
      const next = view.floorZ[i + 1];
      const height = Math.max(2.4, Math.min(3.2, next !== undefined ? next - view.floorZ[i] - 0.1 : 3));
      mesh.walls = buildWalls(f, f.img, toWorld, view.floorZ[i], height);
      if (mesh.walls) roundGroup.add(mesh.walls);
    }
    if (f.grid) {
      const grid = new THREE.GridHelper(400, 80, 0x3a414b, 0x2a3038);
      grid.rotation.x = Math.PI / 2;
      grid.position.set(...toWorld(w / 2, h / 2), z + 0.01);
      roundGroup.add(grid);
    }
    return mesh;
  });

  // holes the replay's hits opened (docs/format/destruction.md): a dark panel on the wall, from when it opened
  const holeGeo = new THREE.PlaneGeometry(1, 1);
  for (const hl of r.holes || []) {
    if (!hl.origin || !hl.u || !hl.v || !hl.opened) continue;
    const floorish = hl.surface === "floor" || hl.surface === "ceiling";
    const mat = new THREE.MeshBasicMaterial({ color: floorish ? COLORS.floorHole : COLORS.hole, side: THREE.DoubleSide, transparent: true, opacity: 0.5, clippingPlanes: clipPlanes, polygonOffset: true, polygonOffsetFactor: -2 });
    const mesh = new THREE.Mesh(holeGeo, mat);
    const u = new THREE.Vector3(hl.u.x, hl.u.y, hl.u.z).multiplyScalar(Math.max(0.12, hl.width || 0.3));
    const v = new THREE.Vector3(hl.v.x, hl.v.y, hl.v.z).multiplyScalar(Math.max(0.12, hl.height || 0.3));
    const n = new THREE.Vector3(hl.normal.x, hl.normal.y, hl.normal.z);
    mesh.matrixAutoUpdate = false;
    mesh.matrix.makeBasis(u, v, n).setPosition(hl.origin.x, hl.origin.y, hl.origin.z);
    mesh.visible = false;
    roundGroup.add(mesh);
    view.holes.push({ mesh, t: hl.opened.time });
  }

  // reinforcements and barricades: oriented panels (anchors measured on Y11S4 exports: reinforcements at the
  // floor, barricades at the top of the opening; the object's own axes are Y up)
  for (const g of S.gadgets) {
    if (!g.drone) continue;
    const group = makeDrone(V.colorOf(g.owner));
    group.visible = false;
    roundGroup.add(group);
    view.drones.push({ g, group });
  }

  for (const g of S.gadgets) {
    if (!g.fortify || !g.rotation) continue;
    const size = FORTIFY_SIZE[g.type];
    if (!size) continue;
    let [w, h, d] = size;
    const isBarricade = g.type === "barricade" || g.type === "hatch cover";
    const q = new THREE.Quaternion(g.rotation[0], g.rotation[1], g.rotation[2], g.rotation[3]);
    const geo = new THREE.BoxGeometry(w, h, d);
    if (g.type === "barricade") {
      const fz = view.floorZ[V.floorOf(g.pos.z - 1.2)] ?? g.pos.z - 2.2;
      const above = g.pos.z - fz;
      h = above > 2.35 ? 1.45 : Math.max(1, Math.min(2.4, above)); // windows sit higher than doors
      geo.dispose();
      const gg = new THREE.BoxGeometry(w, h, d);
      gg.translate(0, -h / 2, 0);
      addFortify(gg, q, g, COLORS.barricade, 0.75);
    } else {
      geo.translate(0, isBarricade ? -h / 2 : h / 2, 0);
      addFortify(geo, q, g, isBarricade ? COLORS.barricade : COLORS.reinforcement, 0.92);
    }
  }

  // players
  for (const p of S.players) {
    const fig = makeFigure(p);
    dynGroup.add(fig.group);
    view.players.set(p.name, fig);
  }

  // shots: one buffer of line segments, filled per frame
  const max = 512;
  const sg = new THREE.BufferGeometry();
  sg.setAttribute("position", new THREE.Float32BufferAttribute(new Float32Array(max * 6), 3));
  sg.setAttribute("color", new THREE.Float32BufferAttribute(new Float32Array(max * 6), 3));
  sg.setDrawRange(0, 0);
  view.shots = new THREE.LineSegments(sg, new THREE.LineBasicMaterial({ vertexColors: true, transparent: true, opacity: 0.9 }));
  view.shots.frustumCulled = false;
  view.shots.max = max;
  dynGroup.add(view.shots);

  // explosions and breaches
  const fx = new THREE.SphereGeometry(1, 16, 12);
  for (const e of S.effects) {
    const mesh = new THREE.Mesh(fx, new THREE.MeshBasicMaterial({ color: e.kind === "breach" ? 0xffd166 : 0xff6b3d, transparent: true, opacity: 0.5, depthWrite: false }));
    mesh.position.set(e.pos.x, e.pos.y, e.pos.z);
    mesh.visible = false;
    dynGroup.add(mesh);
    view.effects.push({ mesh, e });
  }

  // a new map: frame it and look for a stored model
  if (view.mapName !== S.mapName) {
    view.mapName = S.mapName;
    view.framed = false;
    setModel(null);
    if (window.R6V_LEVEL) loadDesktopLevel(S.mapName); else loadStoredModel(S.mapName);
  }
  if (!view.framed) frameRound();
  applyFloors();
  fitFortify();
  buildCuts();
}

// buildWalls extrudes the floor plan's wall lines (its darkest pixels) into blocks: a model of the building
// made only from the floor plan, so it can be shown to anyone. Runs of dark cells merge into rectangles.
const WALL_CELL = 0.12; // metres
function buildWalls(f, img, toWorld, z0, height) {
  const m = f.matrix;
  const ppm = Math.hypot(m[0][0], m[1][0]);
  if (!ppm) return null;
  const cell = ppm * WALL_CELL; // image px per cell
  const cw = Math.ceil(img.width / cell), ch = Math.ceil(img.height / cell);
  const c = document.createElement("canvas");
  c.width = cw; c.height = ch;
  const g = c.getContext("2d", { willReadFrequently: true });
  g.imageSmoothingEnabled = true;
  g.drawImage(img, 0, 0, cw, ch);
  let data;
  try { data = g.getImageData(0, 0, cw, ch).data; } catch (_) { return null; } // an image without CORS
  const dark = new Uint8Array(cw * ch);
  for (let k = 0; k < cw * ch; k++) {
    const r = data[4 * k], gg = data[4 * k + 1], b = data[4 * k + 2], a = data[4 * k + 3];
    dark[k] = a > 128 && r < 70 && gg < 70 && b < 70 ? 1 : 0;
  }
  // rectangles: runs along x, then stack identical runs along y
  const rects = [];
  const open = new Map(); // "x0,x1" -> rect still growing
  for (let y = 0; y < ch; y++) {
    const seen = new Set();
    let x = 0;
    while (x < cw) {
      if (!dark[y * cw + x]) { x++; continue; }
      const x0 = x;
      while (x < cw && dark[y * cw + x]) x++;
      const key = `${x0},${x}`;
      seen.add(key);
      const r = open.get(key);
      if (r) r.y1 = y + 1; else open.set(key, { x0, x1: x, y0: y, y1: y + 1 });
    }
    for (const [key, r] of open) if (!seen.has(key)) { rects.push(r); open.delete(key); }
  }
  rects.push(...open.values());
  const keep = rects.filter((r) => (r.x1 - r.x0) * (r.y1 - r.y0) >= 2); // drop single specks (text, icons)
  if (!keep.length) return null;
  const geo = new THREE.BoxGeometry(1, 1, 1);
  geo.translate(0.5, 0.5, 0.5);
  const mat = new THREE.MeshLambertMaterial({ color: 0x59616c, clippingPlanes: clipPlanes });
  const mesh = new THREE.InstancedMesh(geo, mat, keep.length);
  const [ox, oy] = toWorld(0, 0);
  const [ax, ay] = toWorld(cell, 0);
  const [bx, by] = toWorld(0, cell);
  const ex = new THREE.Vector3(ax - ox, ay - oy, 0), ey = new THREE.Vector3(bx - ox, by - oy, 0);
  const mtx = new THREE.Matrix4(), ez = new THREE.Vector3(0, 0, height);
  keep.forEach((r, k) => {
    const u = ex.clone().multiplyScalar(r.x1 - r.x0), v = ey.clone().multiplyScalar(r.y1 - r.y0);
    mtx.makeBasis(u, v, ez).setPosition(ox + ex.x * r.x0 + ey.x * r.y0, oy + ex.y * r.x0 + ey.y * r.y0, z0 - 0.02);
    mesh.setMatrixAt(k, mtx);
  });
  mesh.instanceMatrix.needsUpdate = true;
  mesh.computeBoundingSphere();
  return mesh;
}

function addFortify(geo, q, g, color, opacity) {
  const mat = new THREE.MeshLambertMaterial({ color, transparent: opacity < 1, opacity, clippingPlanes: clipPlanes });
  if (g.type === "reinforcement" || g.type === "hatch reinforcement") cutMaterial(mat, 1); // blasts open them
  const mesh = new THREE.Mesh(geo, mat);
  mesh.quaternion.copy(q);
  mesh.position.set(g.pos.x, g.pos.y, g.pos.z);
  mesh.visible = false;
  mesh.userData.own = { geo, q: q.clone(), pos: mesh.position.clone() };
  roundGroup.add(mesh);
  view.fortify.push({ mesh, g });
}

// fitFortify sizes each reinforcement to the wall panel (or hatch) of the level it sits on: the replay gives only
// its anchor, and panels differ (1.6 to 2.4 m wide, 3 m tall). Without a level, the replay's own shape is kept.
// hatch panels: shape "hatch" since r6-maps format 5; in older levels, a breakable floor at most 2.4 m across
const isHatch = (pn) => !pn.raised && (pn.shape === "hatch" || (pn.shape === "floor" && Math.max(pn.max[0] - pn.min[0], pn.max[1] - pn.min[1]) <= 2.4));
const isSlab = (pn) => !pn.raised && (pn.shape === "floor" || pn.shape === "hatch");

// markRaised flags the "hatch" panels that are not in a floor: breakable table tops, counters and ledges
// (Kafe: 1.64 m tops 0.8 m over the floor). A hatch lies flush with the floor around it, so a ray down just
// outside at least two of its edges meets the floor near its top; the others are left alone (not drawn as
// hatch faces, not opened as hatches, not slabs).
function markRaised(panels, grid0) {
  const down = new THREE.Vector3(0, 0, -1);
  for (const pn of panels) {
    if (pn.shape !== "hatch" && pn.shape !== "floor") continue;
    const top = pn.max[2], cx = (pn.min[0] + pn.max[0]) / 2, cy = (pn.min[1] + pn.max[1]) / 2;
    const out = [[pn.min[0] - 0.3, cy], [pn.max[0] + 0.3, cy], [cx, pn.min[1] - 0.3], [cx, pn.max[1] + 0.3]];
    let flush = 0;
    for (const [x, y] of out) {
      const o = new THREE.Vector3(x, y, top + 0.5);
      const d = walkGrid(o, down, 1.5, grid0, 1e6);
      if (d !== null && Math.abs(o.z - d - top) <= 0.15) flush++;
    }
    pn.raised = flush < 2;
  }
}

function fitFortify() {
  for (const f of view.fortify) {
    const g = f.g, own = f.mesh.userData.own;
    const kind = g.type === "reinforcement" ? "wall" : g.type === "hatch reinforcement" ? "floor" : null;
    if (!kind || !own) continue;
    let best = null;
    for (const pn of view.panels) {
      if (kind === "wall" ? pn.shape !== "wall" : !isHatch(pn)) continue;
      const out = [0, 1, 2].reduce((a, k) => a + Math.max(pn.min[k] - [g.pos.x, g.pos.y, g.pos.z][k], 0, [g.pos.x, g.pos.y, g.pos.z][k] - pn.max[k]) ** 2, 0);
      if (out < 0.3 * 0.3 && (!best || out < best.out)) best = { pn, out };
    }
    if (f.mesh.geometry !== own.geo) f.mesh.geometry.dispose();
    if (!best) {
      f.mesh.geometry = own.geo; f.mesh.quaternion.copy(own.q); f.mesh.position.copy(own.pos);
      continue;
    }
    const { min, max } = best.pn;
    const e = [0, 1, 2].map((k) => max[k] - min[k]);
    const thin = e[0] < e[1] ? 0 : 1; // the wall's thickness axis
    const size = kind === "wall" ? e.map((v, k) => (k === thin ? v + 0.1 : v + 0.02)) : [e[0] + 0.02, e[1] + 0.02, Math.max(0.12, e[2] + 0.1)];
    f.mesh.geometry = new THREE.BoxGeometry(size[0], size[1], size[2]);
    f.mesh.quaternion.identity();
    f.mesh.position.set((min[0] + max[0]) / 2, (min[1] + max[1]) / 2, (min[2] + max[2]) / 2);
  }
}

function frameRound() {
  const box = new THREE.Box3();
  for (const p of S.players) for (let k = 0; k < p.samples.length; k += 10) { const q = p.samples[k]; box.expandByPoint(new THREE.Vector3(q.x, q.y, q.z)); }
  if (box.isEmpty()) return;
  const c = box.getCenter(new THREE.Vector3());
  const size = box.getSize(new THREE.Vector3());
  const r = Math.max(20, Math.hypot(size.x, size.y) * 0.75);
  controls.target.copy(c);
  camera.position.set(c.x - r * 0.35, c.y - r * 0.75, c.z + r * 0.8);
  if (view.camera === "orbit") lookAlong(c.clone().sub(camera.position));
  else controls.update();
  view.framed = true;
}

// ---------- figures ----------

function makeFigure(p) {
  const color = new THREE.Color(p.color);
  const group = new THREE.Group();
  // the figure is cut away above the shown floor like the level; its outline (ghost) is not, and shows through
  const bodyMat = new THREE.MeshLambertMaterial({ color, clippingPlanes: clipPlanes });
  const body = new THREE.Mesh(new THREE.CapsuleGeometry(0.28, 1, 4, 10), bodyMat);
  body.rotation.x = Math.PI / 2; // capsule axis along z
  const head = new THREE.Mesh(new THREE.SphereGeometry(0.17, 12, 10), bodyMat);
  const outline = ghostMaterial(color);
  for (const part of [body, head]) {
    const g = new THREE.Mesh(part.geometry, outline);
    g.renderOrder = 20;
    part.add(g);
  }
  const nose = new THREE.Mesh(new THREE.ConeGeometry(0.12, 0.35, 10), new THREE.MeshBasicMaterial({ color: 0xffffff, clippingPlanes: clipPlanes }));
  nose.rotation.z = -Math.PI / 2; // points along +x
  const aimGeo = new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(), new THREE.Vector3(1, 0, 0)]);
  const aim = new THREE.Line(aimGeo, new THREE.LineBasicMaterial({ color, transparent: true, opacity: 0.85 }));
  aim.frustumCulled = false;
  const ring = new THREE.Mesh(new THREE.TorusGeometry(0.5, 0.05, 6, 24), new THREE.MeshBasicMaterial({ color, clippingPlanes: clipPlanes }));
  ring.visible = false;
  const mark = new THREE.Mesh(new THREE.TorusGeometry(0.6, 0.04, 6, 32), new THREE.MeshBasicMaterial({ color: 0xffffff, depthTest: false, transparent: true }));
  mark.renderOrder = 21;
  mark.visible = false; // the player the followed player is aiming at
  const ghostMat = new THREE.MeshLambertMaterial({ color: 0x5b636e, transparent: true, opacity: 0.6, clippingPlanes: clipPlanes });
  const corpse = new THREE.Mesh(new THREE.CapsuleGeometry(0.25, 1, 4, 8), ghostMat);
  corpse.rotation.z = Math.PI / 2;
  corpse.visible = false;
  const facing = new THREE.Group(); // turns with yaw
  facing.add(nose);
  group.add(body, head, facing, aim, ring, mark, corpse);
  const label = document.createElement("div");
  label.className = "lbl3d";
  label.textContent = p.name;
  label.style.borderColor = p.color;
  labels.appendChild(label);
  return { group, body, head, nose, facing, aim, ring, mark, corpse, label, outline, p };
}

const droneRing = new THREE.Mesh(new THREE.TorusGeometry(0.24, 0.012, 6, 40), new THREE.MeshBasicMaterial({ color: 0xffffff, depthTest: false, transparent: true, opacity: 0.85 }));
droneRing.renderOrder = 21;
droneRing.visible = false;
scene.add(droneRing);

// makeDrone: a small disc in its owner's colour on two wheels, with a nose where its camera faces (+X)
function makeDrone(color) {
  const group = new THREE.Group();
  const mat = new THREE.MeshLambertMaterial({ color: new THREE.Color(color), clippingPlanes: clipPlanes });
  const dark = new THREE.MeshLambertMaterial({ color: 0x22262b, clippingPlanes: clipPlanes });
  const body = new THREE.Mesh(new THREE.CylinderGeometry(0.1, 0.1, 0.07, 16), mat);
  body.rotation.x = Math.PI / 2; // axis along z
  body.position.z = 0.02;
  for (const side of [-1, 1]) {
    const wheel = new THREE.Mesh(new THREE.CylinderGeometry(0.07, 0.07, 0.03, 16), dark);
    wheel.position.set(0, side * 0.12, 0.0);
    group.add(wheel);
  }
  const nose = new THREE.Mesh(new THREE.ConeGeometry(0.035, 0.09, 8), new THREE.MeshBasicMaterial({ color: 0xffffff, clippingPlanes: clipPlanes }));
  nose.rotation.z = -Math.PI / 2;
  nose.position.set(0.12, 0, 0.03);
  group.add(body, nose);
  return group;
}

// ---------- the drone camera ----------

// dronesOut: the round's drones out at time t (placed, not yet destroyed or picked up), in the order they came out
function dronesOut(t) {
  return S.gadgets.filter((g) => g.drone && t >= g.start && t <= g.end).sort((a, b) => a.start - b.start);
}

// firstDrone: the followed player's drone if one is out, else the first out (or the round's first)
function firstDrone() {
  const out = dronesOut(S.t);
  const all = S.gadgets.filter((g) => g.drone);
  return out.find((g) => g.owner === S.follow) || out[0] || all[0] || null;
}

function stepDrone(dir) {
  const list = dronesOut(S.t);
  const pool = list.length ? list : S.gadgets.filter((g) => g.drone).sort((a, b) => a.start - b.start);
  if (!pool.length) return;
  const i = pool.indexOf(view.drone);
  view.drone = pool[i < 0 ? (dir > 0 ? 0 : pool.length - 1) : (i + dir + pool.length) % pool.length];
  view.droneLook.yaw = 0; view.droneLook.pitch = 0;
  Object.assign(view.droneOrbit, { yaw: 0, pitch: 0.5 });
  view.camInit = false;
  if (view.camera !== "drone") setCamera("drone");
  else frame();
}

function setDroneMode(m) {
  view.droneMode = m;
  try { localStorage.setItem(DRONE_MODE_KEY, m); } catch (_) { /* private mode */ }
  for (const b of dronePanel.querySelectorAll("[data-dmode]")) b.setAttribute("aria-pressed", String(b.dataset.dmode === m));
  view.droneLook.yaw = 0; view.droneLook.pitch = 0;
  if (view.camera === "drone") setCamera("drone"); // the field of view, and a fresh start
}

function droneEye(g, t) {
  const p = V.gadgetPos(g, Math.min(Math.max(t, g.start), g.end));
  const pov = view.droneMode === "pov";
  const yaw = ((p.yaw ?? 0) * Math.PI) / 180 + (pov ? view.droneLook.yaw : 0);
  const pitch = pov ? view.droneLook.pitch : 0;
  return {
    pos: new THREE.Vector3(p.x, p.y, p.z + DRONE_EYE),
    dir: new THREE.Vector3(Math.cos(yaw) * Math.cos(pitch), Math.sin(yaw) * Math.cos(pitch), Math.sin(pitch)),
  };
}

// droneCam puts the camera on the chosen drone, looking where it faces
function droneCam(dt) {
  const g = view.drone;
  cutUniforms.uPeekOn.value = 0;
  if (view.camera !== "drone" || !g) return false;
  const sight = droneEye(g, S.t);
  view.droneSight = sight;
  let pos = sight.pos, target = sight.pos.clone().addScaledVector(sight.dir, 6);
  if (view.droneMode === "over") {
    // behind and above the drone at the user's swing, looking past it the way it faces. The camera goes through
    // furniture and walls freely: the peek leaves out whatever lies between it and the drone
    const O = view.droneOrbit;
    const yaw = Math.atan2(sight.dir.y, sight.dir.x) + O.yaw, dist = O.dist;
    const back = new THREE.Vector3(-Math.cos(yaw) * Math.cos(O.pitch), -Math.sin(yaw) * Math.cos(O.pitch), Math.sin(O.pitch));
    const pivot = sight.pos.clone();
    pos = pivot.clone().addScaledVector(back, dist);
    target = pivot.clone().addScaledVector(new THREE.Vector3(Math.cos(yaw), Math.sin(yaw), 0), Math.min(0.6, dist * 0.3)).setZ(pivot.z - dist * 0.12); // the drone a little over the middle, clear of the panel
  }
  if (!view.camInit) { view.camPos.copy(pos); view.camTarget.copy(target); view.camInit = true; }
  const k = 1 - Math.exp(-dt * 30);
  view.camPos.lerp(pos, k);
  view.camTarget.lerp(target, k);
  camera.position.copy(view.camPos);
  camera.up.set(0, 0, 1);
  camera.lookAt(view.camTarget);
  controls.target.copy(view.camTarget); // the free camera carries on from here
  if (view.droneMode === "over") {
    cutUniforms.uPeekOn.value = 1;
    cutUniforms.uPeekA.value.copy(view.camPos);
    cutUniforms.uPeekB.value.copy(sight.pos);
    cutUniforms.uPeekFloor.value = sight.pos.z - DRONE_EYE + 0.04;
  }
  return view.camPos.distanceToSquared(pos) > 1e-6 || view.camTarget.distanceToSquared(target) > 1e-6;
}

function updateDronePanel(seen) {
  if (dronePanel.hidden) return;
  const g = view.drone;
  const name = dronePanel.querySelector(".name"), when = dronePanel.querySelector(".when"), sees = dronePanel.querySelector(".sees");
  dronePanel.querySelector(".prep-btn").hidden = !(S.tMin < 0);
  for (const b of dronePanel.querySelectorAll("[data-dmode]")) b.setAttribute("aria-pressed", String(b.dataset.dmode === view.droneMode));
  if (!g) { name.textContent = "No drones in this round"; when.textContent = ""; sees.textContent = ""; return; }
  const out = dronesOut(S.t);
  const i = out.indexOf(g);
  const all = S.gadgets.filter((x) => x.drone);
  name.innerHTML = `<b>${i >= 0 ? `Drone ${i + 1} of ${out.length} out` : `Drone ${all.indexOf(g) + 1} of ${all.length}`}</b> · ` +
    `<span style="color:${V.colorOf(g.owner)}">${V.esc(g.owner ? V.nm(g.owner) : "unknown owner")}</span>${g.type !== "drone" ? ` <span class="m">(${V.esc(g.type)})</span>` : ""}`;
  const at = V.gadgetPos(g, Math.min(Math.max(S.t, g.start), g.end));
  const floor = (S.floors[V.floorOf(at.z + 0.3)] || {}).name;
  when.textContent = (floor ? `${floor} · ` : "") + (S.t < g.start ? `Not out yet: out at ${V.fmtT(g.start)}`
    : S.t > g.end ? `${g.removed ? "Gone" : "Last seen"} at ${V.fmtT(g.end)}: showing where it was then`
    : `Out since ${V.fmtT(g.start)}${g.end !== Infinity ? ` · ${g.removed ? "gone" : "last seen"} at ${V.fmtT(g.end)}` : ""}`);
  if (S.t < g.start || S.t > g.end) sees.textContent = "";
  else if (seen) sees.innerHTML = seen.length ? `In view: ${seen.map((n) => `<span style="color:${V.colorOf(n)}">${V.esc(V.nm(n))}</span>`).join(", ")}` : "No one in view";
}

// ghostMaterial: a see-through outline, strongest at the silhouette's edge, drawn over walls and floors
function ghostMaterial(color) {
  return new THREE.ShaderMaterial({
    uniforms: { color: { value: new THREE.Color(color) }, strength: { value: 1 } },
    vertexShader: `varying vec3 vN; varying vec3 vV;
      void main() { vec4 mv = modelViewMatrix * vec4(position, 1.0); vN = normalize(normalMatrix * normal); vV = normalize(-mv.xyz); gl_Position = projectionMatrix * mv; }`,
    fragmentShader: `uniform vec3 color; uniform float strength; varying vec3 vN; varying vec3 vV;
      void main() { float rim = 1.0 - abs(dot(normalize(vN), normalize(vV))); gl_FragColor = vec4(color, strength * (0.1 + 0.9 * pow(rim, 1.5))); }`,
    transparent: true, depthTest: false, depthWrite: false,
  });
}

function eyeHeight(stance) {
  return stance < -0.5 ? EYE.prone : stance < 0.5 ? EYE.crouch + (EYE.stand - EYE.crouch) * Math.max(0, stance) : EYE.stand;
}

function aimDir(s) {
  const yaw = (s.aimYaw * Math.PI) / 180, pitch = ((s.aimPitch || 0) * Math.PI) / 180;
  return new THREE.Vector3(Math.cos(yaw) * Math.cos(pitch), Math.sin(yaw) * Math.cos(pitch), Math.sin(pitch));
}

function updateFigure(fig, t, o, clipZ) {
  const p = fig.p;
  const s = V.sampleAt(p, t);
  const g = fig.group;
  if (!s || s.gone) { g.visible = false; fig.label.hidden = true; return null; }
  g.visible = true;
  const st = V.statusAt(p, t);
  const dead = s.dead || st.dead;
  const above = s.z > clipZ + 0.2; // on a floor that is cut away: only the outline shows
  const xray = view.xray && view.camera !== "drone"; // the drone camera shows only what it could see
  fig.outline.visible = xray && !dead;
  for (const part of [fig.body, fig.head]) part.children[0].visible = xray && !dead;
  fig.away = above || V.floorOf(s.z + 0.3) !== S.floor;
  g.position.set(s.x, s.y, s.z);
  const followed = S.follow === p.name;
  const prone = s.stance < -0.5 || st.downed;
  const h = dead ? 0 : prone ? 0.5 : eyeHeight(s.stance) + 0.2;
  fig.body.visible = fig.head.visible = fig.facing.visible = !dead;
  fig.corpse.visible = dead;
  fig.aim.visible = !dead && o.aim && !above && !(followed && view.camera === "eyes");
  if (dead) {
    fig.corpse.position.set(0, 0, 0.2);
    fig.corpse.rotation.set(0, 0, ((s.yaw || 0) * Math.PI) / 180 - Math.PI / 2);
  } else if (prone) {
    const yaw = ((s.yaw || 0) * Math.PI) / 180;
    fig.body.rotation.set(0, 0, yaw - Math.PI / 2); // the capsule's axis (y) along the facing
    fig.body.scale.set(1, 1, 1);
    fig.body.position.set(-Math.cos(yaw) * 0.2, -Math.sin(yaw) * 0.2, 0.3);
    fig.head.position.set(Math.cos(yaw) * 0.75, Math.sin(yaw) * 0.75, 0.35);
  } else {
    fig.body.rotation.set(Math.PI / 2, 0, 0);
    const H = Math.max(0.5, h - 0.25); // the body below the head; the capsule is 1.56 m tall unscaled
    fig.body.scale.set(1, H / 1.56, 1);
    fig.body.position.set(0, 0, H / 2);
    fig.head.position.set(0, 0, h - 0.05);
  }
  fig.facing.rotation.z = ((s.yaw || 0) * Math.PI) / 180;
  fig.facing.position.set(0, 0, Math.max(0.3, h - 0.45));
  fig.nose.position.set(0.38, 0, 0);
  fig.nose.visible = true; // chase() hides it, and fades the body, when its camera is pressed against this player
  if (fig.body.material.opacity !== 1) { fig.body.material.opacity = 1; fig.body.material.transparent = false; }
  fig.ring.visible = st.downed && !dead;
  fig.ring.position.set(0, 0, 0.05);
  const eye = new THREE.Vector3(0, 0, prone ? 0.35 : h - 0.12);
  if (fig.aim.visible) {
    const len = followed ? (view.aimHit ? view.aimHit.dist : 12) : 4; // the followed player's aim runs to what it meets
    const d = aimDir(s).multiplyScalar(len);
    const pos = fig.aim.geometry.attributes.position;
    pos.setXYZ(0, eye.x, eye.y, eye.z);
    pos.setXYZ(1, eye.x + d.x, eye.y + d.y, eye.z + d.z);
    pos.needsUpdate = true;
  }
  const scale = followed ? 1.2 : 1;
  fig.body.scale.x = scale;
  fig.body.scale.z = scale;
  return { s, st, dead, eye: eye.add(g.position), followed };
}

// ---------- per frame ----------

// levelClip: with a level, only the top-down camera cuts away the floors over the shown one. The free, follow
// and eyes cameras can be placed where other floors are not in the way, so they draw the whole building, ceilings
// and skylights included. Without a level the floor plans' walls are always cut at the shown floor.
function levelClip() {
  if (!view.model) return view.clipZ;
  return view.camera === "top" ? view.clipZ : 1e6;
}

function shownFloorClip() {
  const i = S.floor;
  const f = S.floors[i];
  if (!f) return 1e6;
  const base = view.floorZ[i] ?? 0;
  const next = view.floorZ[i + 1];
  // under the ceiling's beams and joists (a cut through them leaves dark stripes), over everyone's heads; without a
  // level, the floor plan's own walls are 2.4 to 3.2 m tall
  if (!view.model) return next !== undefined ? next - 0.15 : base + 3.2;
  return Math.min(next !== undefined ? next - 0.15 : Infinity, base + 2.35);
}

function applyFloors() {
  const showPlan = !view.model || $("planUnder").checked;
  view.floorMeshes.forEach((m, i) => {
    if (m.walls) m.walls.visible = !view.model && i <= S.floor;
    m.visible = showPlan && (view.model ? i === S.floor : i <= S.floor);
    m.material.opacity = i === S.floor ? (view.model ? 0.5 : 1) : 0.18;
    m.position.z = view.model ? -0.12 : 0; // under the level's own floor, not fighting it
  });
  // the replay's hole panels stand in for destruction only without a level; with one, the walls are cut open
  for (const h of view.holes) h.mesh.userData.noLevel = !view.model;
}

let lastFloor = -1;
function frame() {
  if (!view.on || !S.round || !view.ready) return;
  if (!view.built) buildRound();
  const t = S.t;
  const o = optsNow();
  const clipZ = shownFloorClip();
  view.clipZ = clipZ;
  clip.constant = clipZ;
  if (lastFloor !== S.floor) { lastFloor = S.floor; applyFloors(); }

  for (const h of view.holes) h.mesh.visible = !view.model && o.bullets !== false && t >= h.t;
  cutUniforms.uTime.value = t;
  for (const f of view.fortify) f.mesh.visible = o.fortify3d && t >= f.g.start && t <= f.g.end;

  let followInfo = null;
  for (const fig of view.players.values()) {
    const info = updateFigure(fig, t, o, clipZ);
    if (info && info.followed) followInfo = info;
  }
  view.followInfo = followInfo && !followInfo.dead ? followInfo : null;
  aimTarget(followInfo);

  // shots in the last SHOT_SECONDS, longer ones for the followed player
  const pos = view.shots.geometry.attributes.position, col = view.shots.geometry.attributes.color;
  let n = 0;
  if (o.shots) {
    const c = new THREE.Color();
    for (let i = firstAfter(S.shots, t - V.SHOT_SECONDS * 2); i < S.shots.length && S.shots[i].t <= t && n < view.shots.max; i++) {
      const q = S.shots[i];
      if (q.o.z > clipZ + 0.5) continue;
      c.set(V.colorOf(q.player));
      const r = q.r || 40;
      pos.setXYZ(2 * n, q.o.x, q.o.y, q.o.z);
      pos.setXYZ(2 * n + 1, q.o.x + q.d.x * r, q.o.y + q.d.y * r, q.o.z + q.d.z * r);
      col.setXYZ(2 * n, 1, 1, 0.85);
      col.setXYZ(2 * n + 1, c.r, c.g, c.b);
      n++;
    }
  }
  view.shots.geometry.setDrawRange(0, n * 2);
  pos.needsUpdate = col.needsUpdate = true;

  for (const fx of view.effects) {
    const dt = t - fx.e.t;
    const on = o.effects && dt >= 0 && dt < V.EFFECT_SECONDS && fx.e.pos.z <= clipZ + 1;
    fx.mesh.visible = on;
    if (on) {
      const k = dt / V.EFFECT_SECONDS;
      fx.mesh.scale.setScalar((fx.e.kind === "breach" ? 1.6 : 3) * (0.3 + k));
      fx.mesh.material.opacity = 0.55 * (1 - k);
    }
  }

  for (const d of view.drones) {
    const g = d.g;
    const through = view.camera === "drone" && view.drone === g && view.droneMode === "pov";
    const on = !through && t >= g.start && t <= g.end && (o.gadgets || view.camera === "drone");
    d.group.visible = on;
    if (!on) continue;
    const p = V.gadgetPos(g, t);
    d.group.position.set(p.x, p.y, p.z);
    d.group.rotation.z = ((p.yaw ?? 0) * Math.PI) / 180;
  }
  // the chosen drone, ringed so it is easy to find from over it
  const chosen = view.camera === "drone" && view.droneMode === "over" && view.drones.find((d) => d.g === view.drone);
  droneRing.visible = !!chosen && chosen.group.visible;
  if (droneRing.visible) droneRing.position.copy(chosen.group.position).setZ(chosen.group.position.z + 0.01);
  updateDronePanel(null);

  if (view.followName !== S.follow && view.camera !== "drone") { view.followName = S.follow; view.camInit = false; }
  dirty = true; // tick() draws it, and moves the follow camera
}

// aimTarget finds where the followed player's aim meets the level, and which player (if any) is in their sights
const hitMarker = new THREE.Mesh(new THREE.SphereGeometry(0.09, 12, 8), new THREE.MeshBasicMaterial({ color: 0xffffff, depthTest: false, transparent: true, opacity: 0.9 }));
hitMarker.renderOrder = 22;
hitMarker.visible = false;
scene.add(hitMarker);
function aimTarget(f) {
  for (const fig of view.players.values()) fig.mark.visible = false;
  if (!f || f.dead) { view.aimHit = null; hitMarker.visible = false; return; }
  const d = aimDir(f.s);
  const dist = rayLevel(f.eye, d, 80, "aim");
  view.aimHit = dist === null ? null : { dist, point: f.eye.clone().addScaledVector(d, dist) };
  hitMarker.visible = !!view.aimHit && optsNow().aim;
  if (view.aimHit) hitMarker.position.copy(view.aimHit.point);
  // a player within 0.6 m of the aim line, nearer than the wall it meets
  let best = null;
  const toward = new THREE.Vector3();
  for (const fig of view.players.values()) {
    if (fig.p.name === S.follow || !fig.group.visible || fig.corpse.visible) continue;
    toward.copy(fig.group.position).setZ(fig.group.position.z + 1.2).sub(f.eye);
    const along = toward.dot(d);
    if (along <= 0 || (view.aimHit && along > view.aimHit.dist + 0.5)) continue;
    const off = Math.sqrt(Math.max(0, toward.lengthSq() - along * along));
    if (off < 0.6 && (!best || along < best.along)) best = { fig, along };
  }
  if (best) { best.fig.mark.visible = true; best.fig.mark.position.set(0, 0, 0.08); }
  view.aimedAlong = best ? best.along : null;
}

// chase eases the follow and eyes cameras towards where they should be: behind the player's shoulder, looking
// along their aim at a point between them and what they aim at (follow), or at their eyes (eyes)
function chase(dt) {
  const f = view.followInfo;
  if (!f || (view.camera !== "follow" && view.camera !== "eyes")) return false;
  const d = aimDir(f.s);
  const pos = new THREE.Vector3(), target = new THREE.Vector3();
  if (view.camera === "eyes") {
    pos.copy(f.eye);
    target.copy(f.eye).addScaledVector(d, 10);
  } else {
    const C = view.chase;
    const yaw = Math.atan2(d.y, d.x) + C.yaw;
    const pitch = THREE.MathUtils.clamp(Math.asin(THREE.MathUtils.clamp(d.z, -1, 1)) * 0.8 + C.pitch, -1.35, 1.35);
    const back = new THREE.Vector3(Math.cos(yaw) * Math.cos(pitch), Math.sin(yaw) * Math.cos(pitch), Math.sin(pitch)).negate();
    const right = new THREE.Vector3(Math.sin(yaw), -Math.cos(yaw), 0);
    const pivot = f.eye.clone().addScaledVector(right, 0.35).add(new THREE.Vector3(0, 0, 0.3)); // over the right shoulder
    // aiming at someone: pull back so both are in view
    let dist = view.aimedAlong ? Math.max(C.dist, Math.min(14, view.aimedAlong * 0.45)) : C.dist;
    const wall = rayLevel(pivot, back, dist + 0.3, "cam"); // keep the camera on the player's side of walls
    if (wall !== null) dist = Math.max(0.5, wall - 0.25);
    pos.copy(pivot).addScaledVector(back, dist);
    const ahead = view.aimedAlong ?? (view.aimHit ? Math.min(view.aimHit.dist, 18) : 10);
    target.copy(f.eye).addScaledVector(d, Math.max(2.5, ahead * (view.aimedAlong ? 0.5 : 0.55)));
  }
  if (!view.camInit) { view.camPos.copy(pos); view.camTarget.copy(target); view.camInit = true; }
  const eyes = view.camera === "eyes";
  view.camPos.lerp(pos, 1 - Math.exp(-dt * (eyes ? 30 : 7)));
  view.camTarget.lerp(target, 1 - Math.exp(-dt * (eyes ? 30 : 9)));
  camera.position.copy(view.camPos);
  camera.lookAt(view.camTarget);
  // with the camera pressed up against the player (a tight room), see through them
  const fig = view.players.get(S.follow);
  if (fig) {
    const near = !eyes && camera.position.distanceTo(f.eye) < 1.5;
    fig.body.material.transparent = near;
    fig.body.material.opacity = near ? 0.25 : 1;
    fig.nose.visible = !near && !eyes;
  }
  return view.camPos.distanceToSquared(pos) > 1e-5 || view.camTarget.distanceToSquared(target) > 1e-5;
}

// focusStep glides the free camera to a double-clicked spot
function focusStep(dt) {
  const F = view.focus;
  if (!F) return false;
  const k = 1 - Math.exp(-dt * 8);
  camera.position.lerp(F.pos, k);
  lookAlong(F.target.clone().sub(camera.position));
  if (camera.position.distanceToSquared(F.pos) < 1e-4) view.focus = null;
  return true;
}

let lastTick = performance.now();
function tick(now) {
  requestAnimationFrame(tick);
  const dt = Math.min(0.1, Math.max(0, (now - lastTick) / 1000));
  lastTick = now;
  if (!view.on || !view.ready) return;
  let moving = fly(dt);
  moving = focusStep(dt) || moving;
  moving = chase(dt) || moving;
  moving = droneCam(dt) || moving;
  if (controls.enabled && controls.update()) moving = true;
  if (dirty || moving) {
    dirty = false;
    // inside the shown floor (follow, eyes, or flying through a room) the ceiling and skylights stay: only a camera
    // above the floor needs the levels over it cut away
    clip.constant = levelClip();
    renderer.render(scene, camera);
    updateDronePanel(placeLabels(optsNow()));
  }
}
requestAnimationFrame(tick);

function firstAfter(list, t) {
  let lo = 0, hi = list.length;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (list[mid].t < t) lo = mid + 1; else hi = mid; }
  return lo;
}

function optsNow() {
  const o = {};
  for (const id of ["aim", "names", "shots", "effects", "fortify", "bullets", "gadgets"]) { const el = $(id); o[id] = el ? el.checked : true; }
  o.fortify3d = true; // panels are the structure in 3D: always on
  o.bullets = true;
  return o;
}

const tmp = new THREE.Vector3();
function placeLabels(o) {
  const r = canvas.getBoundingClientRect();
  const drone = view.camera === "drone" && view.drone;
  const seen = drone ? [] : null;
  for (const fig of view.players.values()) {
    const show = (o.names || drone) && fig.group.visible && !(view.camera === "eyes" && S.follow === fig.p.name);
    if (!show) { fig.label.hidden = true; continue; }
    if (drone && !inSight(fig)) { fig.label.hidden = true; continue; }
    if (seen && !fig.corpse.visible) seen.push(fig.p.name);
    tmp.copy(fig.group.position);
    tmp.z += 2.1;
    tmp.project(camera);
    if (tmp.z > 1 || Math.abs(tmp.x) > 1.1 || Math.abs(tmp.y) > 1.1) { fig.label.hidden = true; continue; }
    if (drone && !o.names) { fig.label.hidden = true; continue; }
    fig.label.hidden = false;
    fig.label.style.transform = `translate(${((tmp.x + 1) / 2) * r.width}px, ${((1 - tmp.y) / 2) * r.height}px) translate(-50%, -100%)`;
    fig.label.classList.toggle("dead", fig.corpse.visible);
    fig.label.classList.toggle("followed", S.follow === fig.p.name);
    fig.label.classList.toggle("away", !!fig.away);
    fig.label.classList.toggle("aimed", fig.mark.visible);
    const fl = fig.away ? (S.floors[V.floorOf(fig.group.position.z + 0.3)] || {}).name || "" : "";
    if (fig.label.dataset.floor !== fl) { if (fl) fig.label.dataset.floor = fl; else delete fig.label.dataset.floor; }
  }
  return seen;
}

// inSight: the drone camera sees some of this player: their head or chest with nothing of the map model in between
const sightFrom = new THREE.Vector3(), sightTo = new THREE.Vector3(), sightDir = new THREE.Vector3();
function inSight(fig) {
  const D = view.droneSight;
  if (!D) return false;
  sightFrom.copy(D.pos);
  for (const part of [fig.head, fig.body, fig.corpse]) {
    if (!part.visible) continue;
    part.getWorldPosition(sightTo);
    sightDir.copy(sightTo).sub(sightFrom);
    const dist = sightDir.length();
    if (dist < 0.01) return true;
    sightDir.divideScalar(dist);
    if (sightDir.dot(D.dir) < Math.cos(((DRONE_FOV / 2 + 15) * Math.PI) / 180)) continue; // behind or beside the drone's camera
    const hit = rayLevel(sightFrom, sightDir, dist, null);
    if (hit === null || hit > dist - 0.3) return true;
  }
  return false;
}

function render() {
  dirty = true;
}

// ---------- picking: click a player to follow ----------

const ray = new THREE.Raycaster();
let downAt = null;
canvas.addEventListener("pointerdown", (e) => { downAt = { x: e.clientX, y: e.clientY, lx: e.clientX, ly: e.clientY }; });
canvas.addEventListener("pointermove", (e) => {
  if (downAt && e.buttons && view.camera === "orbit") { // look around, as in the game
    look.yaw -= (e.clientX - downAt.lx) * 0.004;
    look.pitch = THREE.MathUtils.clamp(look.pitch - (e.clientY - downAt.ly) * 0.004, -1.55, 1.55);
    downAt.lx = e.clientX; downAt.ly = e.clientY;
    view.focus = null;
    aimFree();
    return;
  }
  if (downAt && e.buttons && view.camera === "drone") {
    if (view.droneMode === "over") {
      view.droneOrbit.yaw -= (e.clientX - downAt.lx) * 0.006;
      view.droneOrbit.pitch = THREE.MathUtils.clamp(view.droneOrbit.pitch + (e.clientY - downAt.ly) * 0.005, -0.15, 1.45);
    } else {
      view.droneLook.yaw -= (e.clientX - downAt.lx) * 0.004;
      view.droneLook.pitch = THREE.MathUtils.clamp(view.droneLook.pitch - (e.clientY - downAt.ly) * 0.004, -1.2, 1.2);
    }
    downAt.lx = e.clientX; downAt.ly = e.clientY;
    dirty = true;
    return;
  }
  if (!downAt || !e.buttons || view.camera !== "follow") return;
  view.chase.yaw -= (e.clientX - downAt.lx) * 0.006;
  view.chase.pitch = THREE.MathUtils.clamp(view.chase.pitch + (e.clientY - downAt.ly) * 0.005, -1.2, 1.2);
  downAt.lx = e.clientX; downAt.ly = e.clientY;
});
canvas.addEventListener("wheel", (e) => {
  if (view.camera === "orbit") { // the camera down and up, as in the game
    e.preventDefault();
    camera.position.z -= Math.sign(e.deltaY) * (held.has("Alt") ? 0.1 : 0.4);
    view.focus = null;
    aimFree();
    return;
  }
  if (view.camera === "drone" && view.droneMode === "over") {
    e.preventDefault();
    view.droneOrbit.dist = THREE.MathUtils.clamp(view.droneOrbit.dist * Math.exp(e.deltaY * 0.0012), 0.5, 15);
    dirty = true;
    return;
  }
  if (view.camera !== "follow") return;
  e.preventDefault();
  view.chase.dist = THREE.MathUtils.clamp(view.chase.dist * Math.exp(e.deltaY * 0.0012), 1.2, 40);
}, { passive: false });
canvas.addEventListener("pointerup", (e) => {
  if (!downAt || Math.hypot(e.clientX - downAt.x, e.clientY - downAt.y) > 4) return;
  const r = canvas.getBoundingClientRect();
  ray.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), camera);
  let best = null;
  for (const fig of view.players.values()) {
    if (!fig.group.visible) continue;
    const c = fig.group.position.clone().add(new THREE.Vector3(0, 0, 0.9));
    const d = ray.ray.distanceToPoint(c);
    if (d < 0.9 && (!best || d < best.d)) best = { d, name: fig.p.name };
  }
  if (best) { S.follow = S.follow === best.name ? null : best.name; V.draw(); }
});
canvas.addEventListener("dblclick", (e) => {
  if (view.camera === "follow") { view.chase.yaw = 0; view.chase.pitch = 0; view.chase.dist = 4.5; return; }
  if (view.camera === "drone") { view.droneLook.yaw = 0; view.droneLook.pitch = 0; Object.assign(view.droneOrbit, { yaw: 0, pitch: 0.5, dist: 1.6 }); dirty = true; return; }
  if (view.camera === "eyes") return;
  const r = canvas.getBoundingClientRect();
  ray.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), camera);
  let dist = rayLevel(ray.ray.origin, ray.ray.direction, 1500, null);
  if (dist === null) { // no level: the shown floor's plane
    const z = view.floorZ[S.floor] ?? 0;
    const tz = (z - ray.ray.origin.z) / ray.ray.direction.z;
    dist = tz > 0 ? tz : null;
  }
  if (dist === null) { frameRound(); render(); return; }
  const target = ray.ray.origin.clone().addScaledVector(ray.ray.direction, dist);
  const offset = camera.position.clone().sub(target);
  offset.setLength(Math.min(offset.length(), 4)); // stop a few metres short, still looking at it
  view.focus = { target, pos: target.clone().add(offset) };
});

// ---------- the optional map model ----------

const DB = "r6dissect-models";
function db() {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, 1);
    req.onupgradeneeded = () => req.result.createObjectStore("models");
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}
async function storeModel(map, buf) {
  const d = await db();
  await new Promise((res, rej) => { const tx = d.transaction("models", "readwrite"); tx.objectStore("models").put(buf, map); tx.oncomplete = res; tx.onerror = () => rej(tx.error); });
}
async function storedModel(map) {
  const d = await db();
  return new Promise((res) => { const req = d.transaction("models").objectStore("models").get(map); req.onsuccess = () => res(req.result || null); req.onerror = () => res(null); });
}

async function loadModelFile(file) {
  if (!S.mapName) { V.state && setStatus3d("Open a round first, then its map model."); return; }
  const buf = await file.arrayBuffer();
  await parseModel(buf, file.name);
  try { await storeModel(S.mapName, buf); } catch (_) { /* storage full: still shown */ }
}

async function loadStoredModel(map) {
  try {
    const buf = await storedModel(map);
    if (buf && view.mapName === map) await parseModel(buf, "stored");
  } catch (_) { /* no IndexedDB */ }
}

// The desktop app sets window.R6V_LEVEL(mapName) -> Promise<ArrayBuffer|null>: the level it built from the user's
// own game install with r6-maps, or null when it has none for this map.
async function loadDesktopLevel(map) {
  try {
    const buf = await window.R6V_LEVEL(map);
    if (view.mapName !== map) return;
    if (buf && buf.byteLength) await parseModel(buf, map); else loadStoredModel(map);
  } catch (e) {
    setStatus3d(`Could not load the 3D map: ${e.message || e}`);
  }
}

function refreshLevel() {
  if (!S.mapName || !window.R6V_LEVEL) return;
  setModel(null);
  loadDesktopLevel(S.mapName);
}

function parseModel(buf, name) {
  return new Promise((resolve) => {
    new GLTFLoader().parse(buf, "", (gltf) => {
      const root = gltf.scene;
      const gen = (gltf.parser && gltf.parser.json && gltf.parser.json.asset && gltf.parser.json.asset.generator) || "";
      if (/heat3d/i.test(gen)) {
        // heat3d-r6-maps writes the replay's (x, y, z) as (x, z, y): swap back
        root.matrixAutoUpdate = false;
        root.matrix.set(1, 0, 0, 0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 1);
      } else {
        // r6-maps writes ordinary glTF (Y up): the replay's (x, y, z) as (x, z, -y)
        root.rotation.x = Math.PI / 2;
      }
      const mats = new Map(); // one material per part, flat shaded (the levels carry no normals)
      levelHasHatches = false;
      root.traverse((o) => { if (/breakablehatch/.test(`${o.name}`.toLowerCase().replace(/[^a-z]/g, ""))) levelHasHatches = true; });
      const hide = [];
      root.traverse((o) => {
        if (!o.isMesh) return;
        const part = partOf(o);
        if (part === "decor") { hide.push(o); return; } // paintings, posters, mirrors: they only hide the walls
        // Destructible floors are steel joists on an untextured plate; the boards over them, where players stand,
        // are made by the game like a soft wall's plaster. The plate's top lifted 8 cm stands for them (Kafe 3F:
        // plate 8.71 m, joist tops 8.75 m, feet 8.80 m). glTF is Y up, so up is +y here.
        if (part === "plate" && /ground/.test(o.name.toLowerCase())) o.geometry.translate(0, PLATE_LIFT, 0);
        if (!mats.has(part)) mats.set(part, levelMaterial(part));
        o.material = mats.get(part);
        if (part === "window") o.renderOrder = 5; // glass after the solid level
      });
      for (const o of hide) o.removeFromParent();
      const ex = (gltf.parser && gltf.parser.json && gltf.parser.json.asset && gltf.parser.json.asset.extras) || {};
      view.panels = (ex.r6maps && ex.r6maps.panels) || [];
      view.objects = new Set((ex.r6maps && ex.r6maps.objects) || []);
      view.inputs = (ex.r6maps && ex.r6maps.inputs) || {};
      root.updateMatrixWorld(true);
      markRaised(view.panels, buildGrid(root));
      const slabs = view.panels.filter(isSlab).slice(0, 128);
      slabs.forEach((pn, i) => { cutUniforms.uSlabs.value[2 * i].set(...pn.min, 0); cutUniforms.uSlabs.value[2 * i + 1].set(...pn.max, 0); });
      cutUniforms.uSlabCount.value = slabs.length;
      const level = new THREE.Group();
      level.add(root, panelSurfaces(view.panels));
      level.updateMatrixWorld(true);
      level.traverse((o) => { o.matrixAutoUpdate = false; });
      grid = buildGrid(level);
      view.levelFloorZ = levelFloors(grid);
      setModel({ name, scene: level });
      resolve();
    }, (err) => { setStatus3d(`Could not read the map model: ${err.message || err}`); resolve(); });
  });
}

// panelSurfaces draws the faces of soft walls and of breakable floors. The game makes their plaster and boards
// procedurally (that is what its destruction cuts), so the archives hold only the studs and joists inside: without
// these faces, walls look like bare frames and floors like dark stripes. Each panel is a box over its bounds, all in
// one mesh per kind, with the cut shader so the round's holes open in them.
const SURFACE_COLORS = { soft: 0xe5843f, hatch: 0xe3c34a, floor: 0x8a929c };
function panelSurfaces(panels) {
  const parts = { soft: [], hatch: [], floor: [] };
  for (const pn of panels) {
    const e = [0, 1, 2].map((k) => pn.max[k] - pn.min[k]);
    let kind = null, pad = [0.01, 0.01, 0.01];
    if (pn.shape === "wall" && Math.min(e[0], e[1]) >= 0.05 && e[2] >= 1.5) kind = "soft";
    else if (isSlab(pn) && e[2] >= 0.2) kind = isHatch(pn) ? "hatch" : "floor";
    if (!kind) continue;
    parts[kind].push({ min: pn.min.map((v, k) => v - pad[k]), max: pn.max.map((v, k) => v + pad[k]) });
  }
  const g = new THREE.Group();
  g.name = "panel surfaces";
  for (const [kind, boxes] of Object.entries(parts)) {
    if (!boxes.length) continue;
    const pos = new Float32Array(boxes.length * 24 * 3), idx = new Uint32Array(boxes.length * 36);
    const unit = new THREE.BoxGeometry(1, 1, 1), up = unit.attributes.position.array, ui = unit.index.array;
    boxes.forEach((b, n) => {
      for (let i = 0; i < 24; i++) for (let k = 0; k < 3; k++) pos[(n * 24 + i) * 3 + k] = b.min[k] + (up[i * 3 + k] + 0.5) * (b.max[k] - b.min[k]);
      for (let i = 0; i < 36; i++) idx[n * 36 + i] = ui[i] + n * 24;
    });
    unit.dispose();
    const geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.BufferAttribute(pos, 3));
    geo.setIndex(new THREE.BufferAttribute(idx, 1));
    geo.computeBoundingSphere();
    const mat = new THREE.MeshLambertMaterial({ color: SURFACE_COLORS[kind], side: THREE.DoubleSide, clippingPlanes: clipPlanes, flatShading: true });
    cutMaterial(mat, 0);
    const mesh = new THREE.Mesh(geo, mat);
    mesh.name = `surface ${kind}`;
    g.add(mesh);
  }
  return g;
}

// partOf names the part from the node's name (r6-maps, docs in its export.rs): soft walls, banisters, hatches,
// breakable floors, windows (glass), paintings and posters, other breakables (furniture, props), ground plates,
// ground (walkable), structure. Levels before r6-maps format 5 file hatches under breakable floors.
let levelHasHatches = false;
function partOf(o) {
  // three's glTF loader cleans node names: "breakable:floor ground #0,1" arrives as "breakablefloor_ground_#0,1"
  const n = `${o.name} ${o.parent ? o.parent.name : ""}`.toLowerCase().replace(/[^a-z ]/g, "");
  if (/breakablewall/.test(n)) return "soft";
  if (/breakablerailing/.test(n)) return "railing";
  if (/breakablehatch/.test(n)) return "hatch";
  if (/breakabledecor/.test(n) || /^decor/.test(n)) return "decor"; // posters on soft walls too (level format 10)
  if (/breakablestairs/.test(n)) return "ground"; // breakable stair treads are floor, not furniture
  if (/breakablefloor/.test(n)) return levelHasHatches ? "floor" : "hatch";
  if (/breakablewindow/.test(n)) return "window";
  if (/breakableobject/.test(n)) return "object";
  if (/^plateboards/.test(n)) return "boards"; // the boards r6-maps lays over a floor's joists (level format 8 lifted the whole plate; 9 lays boards only over the joists)
  if (/^plate/.test(n)) return "plate";
  if (/^ground/.test(n)) return "ground";
  if (/hatch/.test(n)) return "hatch";
  if (/soft|wall_d|frac/.test(n)) return "soft";
  if (/floor|ground|stair/.test(n)) return "ground";
  return "structure";
}

const PLATE_LIFT = 0.08;
// One colour, one meaning: destructible walls and banisters orange, hatches yellow, glass light blue, furniture
// and props light brown; reinforcements blue and barricades red (above). Everything else, breakable floors
// included, is grey.
const PART_COLORS = { soft: 0xe5843f, railing: 0xe5843f, hatch: 0xe3c34a, floor: 0x9aa2ac, window: 0xa9d4ee, object: 0xc4a47c, plate: 0x7d8691, boards: 0x9aa2ac, ground: 0x7a838e, structure: 0xa6aeb8 };

// levelMaterial: soft walls and hatches can be cut open by the round's holes and blasts; glass is see-through
function levelMaterial(part) {
  const color = PART_COLORS[part] ?? PART_COLORS.structure;
  if (part === "window") return new THREE.MeshLambertMaterial({ color, transparent: true, opacity: 0.25, depthWrite: false, side: THREE.DoubleSide, clippingPlanes: clipPlanes, flatShading: true });
  const m = new THREE.MeshLambertMaterial({ color, side: THREE.DoubleSide, clippingPlanes: clipPlanes, flatShading: true });
  if (part === "soft" || part === "hatch" || part === "floor") cutMaterial(m, 2); // studs and joists: only what breaks them
  if (part === "railing") cutMaterial(m, 0); // banisters break under every cut, bullets included
  if (part === "plate") cutMaterial(m, 3); // the boards of floors over joists
  if (part === "structure") cutMaterial(m, 5); // panelling and skirting on a soft wall: only inside damaged soft walls
  if (part === "boards") cutMaterial(m, 4); // the same, drawn wherever they are: r6-maps found the joists under them
  if (!m.onBeforeCompile || m.onBeforeCompile === THREE.Material.prototype.onBeforeCompile) cutMaterial(m, 9); // furniture, ground: only the drone camera's peek
  return m;
}

// ---------- destruction: the round's holes cut into soft walls and hatches ----------
//
// The replay's holes are discs of hits on a wall's plane (docs/format/destruction.md); blasts that can destroy
// soft walls open a sphere around them, and open a hatch they touch whole. All cuts sit in one float texture,
// sorted by when they open, and the soft-wall and hatch materials discard what falls inside an open cut.

const CUT_W = 1024;
const cutUniforms = {
  uCuts: { value: new THREE.DataTexture(new Float32Array(4), 1, 1, THREE.RGBAFormat, THREE.FloatType) },
  uCutCount: { value: 0 },
  uTime: { value: 0 },
  // the cuts are filed under the 4 m squares (across the ground) they reach, so a pixel tests only those near it
  uGridOrigin: { value: new THREE.Vector2() },
  uGridDim: { value: new THREE.Vector2() },
  uGridStart: { value: 0 },
  // plates are drawn only inside breakable floors and hatches (their boxes, min and max): elsewhere the game's
  // untextured plates are blockers it never draws, such as one over Villa's stairwell
  uSlabs: { value: Array.from({ length: 256 }, () => new THREE.Vector4()) },
  uSlabCount: { value: 0 },
  // the over-the-drone camera's peek: everything in a cone from the camera (uPeekA) to the drone (uPeekB) is
  // left out, so furniture and walls in between never hide it. uPeekOn 0 turns it off.
  uPeekOn: { value: 0 },
  uPeekA: { value: new THREE.Vector3() },
  uPeekB: { value: new THREE.Vector3() },
  uPeekFloor: { value: 0 }, // nothing at or below this height is left out: the floor under the drone stays
};
const GRID_CELL = 4;

function cutMaterial(mat, mode) {
  mat.onBeforeCompile = (sh) => {
    Object.assign(sh.uniforms, cutUniforms, { uCutMode: { value: mode } });
    sh.vertexShader = sh.vertexShader
      .replace("void main() {", "varying vec3 vCutWorld;\nvoid main() {")
      .replace("#include <project_vertex>", "#include <project_vertex>\n  vCutWorld = (modelMatrix * vec4(transformed, 1.0)).xyz;");
    sh.fragmentShader = sh.fragmentShader
      .replace("void main() {", `uniform highp sampler2D uCuts; uniform int uCutCount; uniform float uTime; uniform int uCutMode;
uniform vec2 uGridOrigin; uniform vec2 uGridDim; uniform int uGridStart; uniform vec4 uSlabs[256]; uniform int uSlabCount;
uniform float uPeekOn; uniform vec3 uPeekA; uniform vec3 uPeekB; uniform float uPeekFloor;
varying vec3 vCutWorld;
vec4 cutAt(int i) { return texelFetch(uCuts, ivec2(i % ${CUT_W}, i / ${CUT_W}), 0); }
// an integer hash of a cell, the same in cutHash (JavaScript) to the bit
float cutHash(vec2 c, uint k) {
  uint h = uint(int(c.x)) * 0x8da6b343u ^ uint(int(c.y)) * 0xd8163841u ^ k * 0xcb1ab31fu;
  h ^= h >> 16; h *= 0x7feb352du; h ^= h >> 15; h *= 0x846ca68bu; h ^= h >> 16;
  return float(h >> 8) / 16777216.0;
}
// a hole broken into chunks, as the game breaks walls: the wall's plane is split into cells around jittered seeds,
// on one grid per cell size anchored in the world, so holes that overlap take the same cells and merge cleanly. A
// cell falls out when its seed lies inside the hole's radius, which varies from cell to cell: ragged straight edges.
// chunkedJS is the same in JavaScript.
bool chunked(vec2 p, vec2 o, vec2 r, float s) {
  vec2 c = (p + o) / s, ic = floor(c), bq = vec2(0.0), bc = vec2(0.0);
  uint k = uint(s * 100.0 + 0.5) * 4u;
  float best = 1e9;
  for (int a = -1; a <= 1; a++) for (int e = -1; e <= 1; e++) {
    vec2 cc = ic + vec2(float(a), float(e));
    vec2 q = cc + 0.15 + 0.7 * vec2(cutHash(cc, k + 1u), cutHash(cc, k + 2u));
    float dd = dot(q - c, q - c);
    if (dd < best) { best = dd; bq = q; bc = cc; }
  }
  return length((bq * s - o) / r) < 0.72 + 0.4 * cutHash(bc, k + 3u);
}
void applyCuts() {
  if (uPeekOn > 0.5 && vCutWorld.z > uPeekFloor) { // the peek: a cone 0.8 m across at the camera, 0.6 m at the drone,
    // up to the drone; never the floor it is on
    vec3 ab = uPeekB - uPeekA;
    float len = length(ab), t = dot(vCutWorld - uPeekA, ab) / (len * len);
    if (t > -0.05 && t < 1.0) {
      float r = mix(0.4, 0.3, clamp(t, 0.0, 1.0));
      vec3 off = vCutWorld - uPeekA - ab * t;
      if (dot(off, off) < r * r) discard;
    }
  }
  if (uCutMode == 9) return; // parts no cut opens: only the peek
  if (uCutMode == 3) {
    bool under = false;
    for (int i = 0; i < 128; i++) {
      if (i >= uSlabCount) break;
      vec3 lo = uSlabs[2 * i].xyz - vec3(0.2, 0.2, 0.5), hi = uSlabs[2 * i + 1].xyz + vec3(0.2, 0.2, 0.5);
      if (all(greaterThanEqual(vCutWorld, lo)) && all(lessThanEqual(vCutWorld, hi))) { under = true; break; }
    }
    if (!under) discard;
  }
  if (uCutMode == 4) { // board floors leave out hatches and breakable floors, which draw their own boards
    for (int i = 0; i < 128; i++) {
      if (i >= uSlabCount) break;
      vec3 lo = uSlabs[2 * i].xyz - vec3(0.0, 0.0, 0.5), hi = uSlabs[2 * i + 1].xyz + vec3(0.0, 0.0, 0.5);
      if (all(greaterThanEqual(vCutWorld, lo)) && all(lessThanEqual(vCutWorld, hi))) discard;
    }
  }
  if (uCutCount == 0) return;
  vec2 g = floor((vCutWorld.xy - uGridOrigin) / ${GRID_CELL.toFixed(1)});
  if (g.x < 0.0 || g.y < 0.0 || g.x >= uGridDim.x || g.y >= uGridDim.y) return;
  vec4 cell = cutAt(uGridStart + int(g.y * uGridDim.x + g.x));
  int c0 = int(cell.x + 0.5), cn = int(cell.y + 0.5);
  if (uCutMode == 5) { // structure: only what lies on a damaged soft wall (its box, and 12 cm off each face)
    bool on = false;
    int w0 = int(cell.z + 0.5), wn = int(cell.w + 0.5);
    for (int k = 0; k < 64; k++) {
      if (k >= wn) break;
      vec4 a = cutAt(w0 + 2 * k), b = cutAt(w0 + 2 * k + 1);
      if (all(greaterThanEqual(vCutWorld, a.xyz)) && all(lessThanEqual(vCutWorld, b.xyz))) { on = true; break; }
    }
    if (!on) return;
  }
  for (int k = 0; k < 1024; k++) {
    if (k >= cn) break;
    int b = int(cutAt(c0 + k).x + 0.5) * 5;
    vec4 t0 = cutAt(b);
    if (uTime < t0.w) break; // each square's cuts are sorted by when they open
    vec3 d = vCutWorld - t0.xyz;
    vec4 t4 = cutAt(b + 4);
    if (dot(d, d) > t4.w * t4.w) continue; // out of the cut's reach
    vec4 t3 = cutAt(b + 3);
    int kf = int(t3.w + 0.5), kind = kf % 16, flags = kf / 16;
    // what a cut opens: wall and floor faces take every cut; studs and joists (mode 2) only breaking ones; a
    // reinforcement (mode 1) only hard breaches; floor boards over joists (mode 3) only cuts on a floor; structure on a
    // damaged soft wall (mode 5) the wall's own cuts
    if (uCutMode == 1 && (flags & 2) == 0) continue;
    if (uCutMode == 2 && (flags & 1) == 0) continue;
    if ((uCutMode == 3 || uCutMode == 4) && (flags & 4) == 0) continue;
    if (uCutMode == 5 && (flags & 6) != 0) continue; // structure: not floors' or reinforcements' cuts
    if ((uCutMode == 0 || uCutMode >= 3) && (flags & 8) != 0) continue;
    vec4 t1 = cutAt(b + 1);
    if (kind == 1) { if (dot(d, d) < t1.w * t1.w) discard; continue; }
    vec4 t2 = cutAt(b + 2);
    if (kind == 4) { // chunks: on the cut's plane (u, v), within its depth; a ball's section shrinks with depth
      float z = dot(d, t3.xyz);
      if (abs(z) > t2.w) continue;
      vec2 r = vec2(t1.w, t4.y > 0.0 ? t4.y : t1.w); // an ellipse when it has a second radius (along v)
      if (t4.z > 0.5) { float rr = 1.0 - z * z / (t1.w * t1.w); if (rr <= 0.0) continue; r *= sqrt(rr); }
      if (chunked(vec2(dot(d, t1.xyz), dot(d, t2.xyz)), vec2(dot(t0.xyz, t1.xyz), dot(t0.xyz, t2.xyz)), r, t4.x)) discard;
      continue;
    }
    if (kind == 2) { if (abs(dot(d, t1.xyz)) < t1.w && abs(dot(d, t2.xyz)) < t2.w && abs(dot(d, t3.xyz)) < t4.z) discard; continue; } // a box on (u, v, n)
    if (kind == 5) { // a mask: cells of t4.y metres over the box (u, v, n), one bit each, 24 to a float
      vec2 xy = vec2(dot(d, t1.xyz) + t1.w, dot(d, t2.xyz) + t2.w);
      if (abs(dot(d, t3.xyz)) >= t4.z || xy.x < 0.0 || xy.y < 0.0 || xy.x >= 2.0 * t1.w || xy.y >= 2.0 * t2.w) continue;
      int nx = int(2.0 * t1.w / t4.y + 0.5), bit = int(xy.y / t4.y) * nx + int(xy.x / t4.y);
      vec4 m = cutAt(int(t4.x + 0.5) + bit / 96);
      int w = (bit % 96) / 24;
      float f = w == 0 ? m.x : w == 1 ? m.y : w == 2 ? m.z : m.w;
      if (((int(f) >> (bit % 24)) & 1) == 1) discard; // f holds an integer below 2^24 exactly: adding 0.5 to 2^24 - 1 rounds up
      continue;
    }
    if (abs(dot(d, t3.xyz)) > t2.w) continue;
    float x = dot(d, t1.xyz), y = dot(d, t2.xyz);
    if (kind == 3) { if (pow(abs(x) / t1.w, t4.y) + pow(abs(y) / t4.x, t4.y) < 1.0) discard; continue; } // an opening
    if (x * x + y * y > t1.w * t1.w) continue;
    int s0 = int(t4.x + 0.5), n = int(t4.y + 0.5);
    for (int j = 0; j < 256; j++) { if (j >= n) break; vec4 c = cutAt(s0 + j); vec2 q = vec2(x, y) - c.xy; if (dot(q, q) < c.z * c.z) discard; }
  }
}
void main() {`)
      .replace("#include <clipping_planes_fragment>", "#include <clipping_planes_fragment>\n  applyCuts();");
  };
  mat.customProgramCacheKey = () => `cut${mode}`;
}

// Openings by gadget: width across the wall, and the shape's roundness (2 an ellipse, higher squarer). Grenades
// blow round holes, charges and tools square ones. Heights come from the parser's class of the opening.
const OPENING = {
  "Impact Grenade": [1.1, 2.5], "KS79 Lifeline": [1.1, 2.5], "Nitro Cell": [1.2, 2.5], "Frag Grenade": [0.8, 2],
  "Breach Charge": [1.15, 5], "Hard Breach Charge": [1.2, 5], "Exothermic Charge": [1.4, 6], "Breaching Round": [1.1, 4],
  "Breaching Hammer": [1.0, 3], "X-KAIROS": [1.2, 4], "S.E.L.M.A.": [1.1, 4], "RCE-Ratero": [1.0, 3],
};
const HARD = new Set(["Hard Breach Charge", "Exothermic Charge", "X-KAIROS", "S.E.L.M.A."]);
// a blast's sphere where no opening was recorded (a floor, a grenade in the open): radius in metres
const BLAST_RADIUS = { "Impact Grenade": 0.75, "KS79 Lifeline": 0.75, "Nitro Cell": 0.9, "Frag Grenade": 0.4, "Breach Charge": 0.9,
  "Hard Breach Charge": 0.9, "Exothermic Charge": 1.0, "Breaching Hammer": 0.6, "Claymore": 0.45, "Cluster Charge": 0.5, "Breaching Round": 0.7 };
const CUT_STUDS = 1, CUT_HARD = 2, CUT_SLAB = 4, CUT_FRAME = 8;
const HARD_BREACH_DROP = 0.45;
const CHUNK_EDGE = 0.2; // how far the game's chunks break past an ellipsoid input's edge // CUT_FRAME: a cut on a panel's frame, not its faces

// opening: a wall opening from the parser's class: [bottom, top] above the floor, and width
function openingOf(cls, h, width) {
  switch (cls) {
    case "walkable": return [-0.05, 1.95, width];
    case "crouchWalkable": return [-0.05, 1.2, width];
    case "vaultable": { const sill = Math.min(1.35, Math.max(0.3, h - 0.55)); return [sill, sill + 1.15, width]; }
    case "foot": return [-0.05, 0.55, Math.min(width, 0.75)];
    case "crouch": case "head": return [h - 0.3, h + 0.3, 0.6]; // a peek hole at its height
    default: return null;
  }
}

// The game's own cuts (r6-dissect `cuts`, decoded from the replay's RealBlast records), each sized by the input
// that made it (r6-maps `inputs`, read from the player's game files):
// - bullets and pellets break fragments around the hit: a disc of `fragments` times the cut's scale, along the shot;
// - box inputs cut a box of their half sizes on the cut's axes, moved by their offset; other inputs a sphere of
//   their radius; both times the scale;
// - inputs weaker than 100 only break glass and barricades, and cuts on furniture and glass are left out;
// - studs and joists break only under inputs of strength 1000 and more (shotguns, grenades, charges);
// - an object the replay marks collapsed opens whole: the panel it is, or the panel it lies in.
// Cuts of hard breaches (strength 1000000 and more) open reinforcements; a hard breach the replay has no cut for
// still opens by the rules.
// Plaster left between two shots' holes on a face, or between a hole and the panel's edge, falls when it is
// narrower than the input's largest chunk (pellets: 0.25 m), as a strip beside a charge's box does. On Kafe three
// shotgun shots 15 to 25 cm apart made one 1.8 m hole in game. Each such strip is cut as an ellipse of chunks
// across the gap, 0.8 times as tall as the two holes' overlap, so that it stays inside their round edges.
function bridges(cuts, shots) {
  const dot = (a, b) => a.x * b.x + a.y * b.y + a.z * b.z;
  // an ellipse of chunks on the face, centred at (cu, cv) with radii ru, rv along the face's axes
  const strip = (sh, t, cu, cv, ru, rv) => {
    const { u, v, n } = sh;
    const o = { x: u.x * cu + v.x * cv + n.x * sh.d, y: u.y * cu + v.y * cv + n.y * sh.d, z: u.z * cu + v.z * cv + n.z * sh.d };
    cuts.push({ t, o, u, v, n, r: ru, r2: rv, depth: sh.depth, kind: 4, flags: sh.flags & ~CUT_STUDS, cell: 0.04, discs: [] });
  };
  const put = (sh, t, k, ck, ro, rk, rw) => (k === 0 ? strip(sh, t, ck, ro, rk, rw) : strip(sh, t, ro, ck, rw, rk));
  for (let i = 0; i < shots.length; i++) {
    const a = shots[i];
    // to the panel's edges, along the face's two axes: centred on the edge, so the strip is cut to its end
    const ends = [a.u, a.v].map((ax) => {
      const w = [ax.x, ax.y, ax.z], lo = [0, 1, 2].reduce((acc, k) => acc + Math.min(w[k] * a.pn.min[k], w[k] * a.pn.max[k]), 0);
      return [lo, lo + [0, 1, 2].reduce((acc, k) => acc + Math.abs(w[k]) * (a.pn.max[k] - a.pn.min[k]), 0)];
    });
    for (let k = 0; k < 2; k++) {
      const o = 1 - k, mid = (a.lo[o] + a.hi[o]) / 2, rw = (a.hi[o] - a.lo[o]) * 0.4;
      const [pmin, pmax] = ends[k], reach = (a.hi[k] - a.lo[k]) * 0.3;
      if (a.lo[k] > pmin && a.lo[k] - pmin < a.piece) put(a, a.t, k, pmin, mid, a.lo[k] - pmin + reach, rw);
      if (a.hi[k] < pmax && pmax - a.hi[k] < a.piece) put(a, a.t, k, pmax, mid, pmax - a.hi[k] + reach, rw);
    }
    // to the other shots on the same face
    for (let j = 0; j < i; j++) {
      const b = shots[j];
      if (Math.abs(dot(a.n, b.n)) < 0.99 || Math.abs(a.d - b.d) > 0.05) continue;
      const piece = Math.max(a.piece, b.piece), t = Math.max(a.t, b.t), sh = a.t >= b.t ? a : b;
      for (let k = 0; k < 2; k++) {
        const [p, q] = a.lo[k] > b.hi[k] ? [b, a] : [a, b]; // p before q along this axis
        const gap = q.lo[k] - p.hi[k], o = 1 - k;
        const wlo = Math.max(p.lo[o], q.lo[o]), whi = Math.min(p.hi[o], q.hi[o]);
        if (gap <= 0 || gap >= piece || whi <= wlo) continue;
        const from = (p.lo[k] + p.hi[k]) / 2, to = (q.lo[k] + q.hi[k]) / 2; // between the two holes' middles
        put(sh, t, k, (from + to) / 2, (wlo + whi) / 2, (to - from) / 2, (whi - wlo) * 0.4);
      }
    }
  }
}

function recordCuts(cuts, r, low) {
  const X = { x: 1, y: 0, z: 0 }, Y = { x: 0, y: 1, z: 0 }, Z = { x: 0, y: 0, z: 1 };
  const byId = new Map(view.panels.map((pn) => [String(pn.entity), pn]));
  const inside = (pn, p, m) => p.x >= pn.min[0] - m && p.x <= pn.max[0] + m && p.y >= pn.min[1] - m && p.y <= pn.max[1] + m && p.z >= pn.min[2] - m && p.z <= pn.max[2] + m;
  const vol = (pn) => (pn.max[0] - pn.min[0] + 0.01) * (pn.max[1] - pn.min[1] + 0.01) * (pn.max[2] - pn.min[2] + 0.01);
  // the panel a cut or object is on: by its id, else the smallest panel around its position
  const panelOf = (id, p) => {
    if (byId.has(String(id))) return byId.get(String(id));
    if (view.objects.has(String(id))) return null;
    let best = null;
    for (const pn of view.panels) if (inside(pn, p, 0.12) && (!best || vol(pn) < vol(best))) best = pn;
    return best;
  };
  const isObject = (id) => view.objects.has(String(id));
  // the wall panel a box cut overlaps most
  const wallUnder = (o, axes, hs) => {
    const ext = [0, 1, 2].map((k) => axes.reduce((acc, a, i) => acc + Math.abs([a.x, a.y, a.z][k]) * hs[i], 0));
    const oc = [o.x, o.y, o.z];
    let best = null, bestV = 0;
    for (const pn of view.panels) {
      if (pn.shape !== "wall") continue;
      let v = 1;
      for (let k = 0; k < 3 && v > 0; k++) v *= Math.max(0, Math.min(pn.max[k], oc[k] + ext[k]) - Math.max(pn.min[k], oc[k] - ext[k]));
      if (v > bestV) { bestV = v; best = pn; }
    }
    return best;
  };
  const basis = (d) => {
    const n = Math.hypot(d.x, d.y, d.z) > 0.5 ? d : Z;
    const a = Math.abs(n.z) < 0.9 ? Z : X;
    let u = { x: a.y * n.z - a.z * n.y, y: a.z * n.x - a.x * n.z, z: a.x * n.y - a.y * n.x };
    const l = Math.hypot(u.x, u.y, u.z);
    u = { x: u.x / l, y: u.y / l, z: u.z / l };
    return { n, u, v: { x: n.y * u.z - n.z * u.y, y: n.z * u.x - n.x * u.z, z: n.x * u.y - n.y * u.x } };
  };
  // the normal of a panel: a wall's thin axis across the ground, up for floors
  const normalOf = (pn, slab, p) => {
    if (slab) return Z;
    if (!pn) { // the nearest wall within 1 m
      let best = 1;
      for (const w of view.panels) {
        if (w.shape !== "wall") continue;
        const out = Math.sqrt([0, 1, 2].reduce((a, k) => a + Math.max(w.min[k] - [p.x, p.y, p.z][k], 0, [p.x, p.y, p.z][k] - w.max[k]) ** 2, 0));
        if (out < best) { best = out; pn = w; }
      }
      if (!pn) return X;
    }
    return pn.max[0] - pn.min[0] < pn.max[1] - pn.min[1] ? X : Y;
  };
  const reinforced = []; // where the game cut reinforcements
  const dot = (a, b) => a.x * b.x + a.y * b.y + a.z * b.z;
  const shots = new Map(); // each shot's hole on each face: its extent on the face's plane, for bridges()
  // The game cuts a soft wall's plaster faces as objects of their own (the far face at half scale), and the panel
  // itself for its frame: a shotgun pellet's 0.4 m cut on the panel breaks studs only. On panels whose faces take
  // cuts, the panel's own cuts open only the frame. A face's cut still opens both faces: in game a shotgun's hole
  // goes through as wide as the near face's.
  const layered = new Set();
  for (const c of r.cuts) {
    if (c.on !== "map" || byId.has(String(c.object)) || isObject(c.object)) continue;
    const pn = panelOf(c.object, c.position);
    if (pn && pn.shape === "wall") layered.add(pn); // a hatch's or floor's own cuts are its boards
  }
  // The game picks a shotgun pellet's input by range: point-blank and near (to about 6 m, strength 1850) or far
  // (strength 150, smaller fragments). Strong hits (1000 and more: near pellets, slugs) break their chunk at once:
  // in a custom game one M590A1 shot from 4 to 5 m opened see-through holes in Clubhouse's gym, plank and shutter
  // walls. Weaker hits (far pellets, bullets) mark the face they hit (a dark mark, not through the wall); a chunk
  // of the face breaks out only once `minChunks` hits (4) have landed within 1.5 times the input's `fragments` of
  // each other on that object: five far ITA12S shots grouped on Bank stripped a 0.6 m patch of the near face, five
  // spread wider on Clubhouse left only marks, and a Bailiff 410 from 5 m on Kafe left marks. Each pellet's hit is
  // listed once per layer it reached; repeats 3 cm apart in one tick count once. openAt gives the time each weak
  // hit's chunk opens, or none.
  const STRONG = 1000, FACE = 0.05; // FACE: the depth of a cut that opens only the face it is on
  const openAt = new Map();
  {
    const byObj = new Map();
    for (const c of r.cuts) {
      const inp = view.inputs[c.source];
      if (!inp || !inp.fragments || !inp.minChunks || Math.max(...(inp.strength || [0])) >= STRONG) continue;
      const k = String(c.object);
      if (!byObj.has(k)) byObj.set(k, []);
      byObj.get(k).push(c);
    }
    const far = (a, b, m) => Math.hypot(a.x - b.x, a.y - b.y, a.z - b.z) > m;
    for (const list of byObj.values()) {
      list.sort((a, b) => a.time.time - b.time.time);
      const hits = [];
      for (const c of list) if (!hits.some((h) => h.time.tick === c.time.tick && !far(h.position, c.position, 0.03))) hits.push(c);
      for (const c of list) {
        const inp = view.inputs[c.source];
        const R = Math.max(inp.fragments * 1.5, inp.radius);
        const near = hits.filter((h) => !far(h.position, c.position, R)).map((h) => Math.max(h.time.time, c.time.time)).sort((a, b) => a - b);
        if (near.length >= inp.minChunks) openAt.set(c, near[inp.minChunks - 1]);
      }
    }
  }
  for (const c of r.cuts) {
    const onReinforcement = /reinforc/i.test(c.on || "");
    if ((c.on !== "map" && !onReinforcement) || isObject(c.object)) continue;
    const inp = view.inputs[c.source];
    if (!inp) continue;
    const strength = Math.max(...(inp.strength || [0]));
    if (strength < 100) continue;
    // reinforcements take cuts from bullets and impact grenades too (strength 100000 at most), but only hard
    // breaches (1000000 and more: Exothermic, Hard Breach) open them
    if (onReinforcement && strength < 1e6) continue;
    if (onReinforcement) reinforced.push(c.position);
    const pn = onReinforcement ? null : panelOf(c.object, c.position);
    if (pn && (pn.shape === "window" || pn.shape === "decor")) continue;
    const slab = pn ? isSlab(pn) : Math.abs(c.direction.z) > 0.8;
    if (slab && c.position.z <= low) continue; // the ground outside: nothing to break
    const s = c.scale || 1;
    const frame = !!pn && layered.has(pn) && byId.has(String(c.object)); // on a layered panel's frame
    const flags = onReinforcement ? CUT_HARD : (strength >= 1000 ? CUT_STUDS : 0) | (slab ? CUT_SLAB : 0) | (frame ? CUT_FRAME : 0);
    const t = c.time.time;
    // chunk size: two grids only, so that holes overlapping on a wall take the same cells and leave no slivers:
    // 4 cm chunks for bullet and pellet holes, 20 cm chunks for blasts (an impact grenade's 0.7 m hole in about 40)
    const cellOf = (R) => (R < 0.3 ? 0.04 : 0.2);
    const plane = basis(normalOf(pn, slab, c.position)); // the wall's or floor's plane, so all its holes share one grid
    if (inp.fragments) {
      const { n, u, v } = plane;
      const strong = strength >= STRONG || !inp.minChunks; // levels before minChunks: every hit opens
      const through = slab ? 0.6 : 0.32;
      if (!strong && !openAt.has(c)) { // a mark: a pinhole in the face it is on
        cuts.push({ t, o: c.position, u, v, n, r: inp.radius, depth: slab ? through : FACE, kind: 4, flags, cell: 0.04, discs: [] });
        continue;
      }
      const t2 = openAt.get(c) ?? t;
      const R = Math.max(inp.fragments * s, inp.radius);
      cuts.push({ t: t2, o: c.position, u, v, n, r: R, depth: strong || slab ? through : FACE, kind: 4, flags, cell: cellOf(R), discs: [] });
      if (pn && inp.pieces && !frame && strength >= 1000) { // shotguns: rifle sprays leave plaster between holes
        const key = `${c.source} ${c.time.tick} ${c.object}`, pu = dot(c.position, u), pv = dot(c.position, v);
        let sh = shots.get(key);
        if (!sh) shots.set(key, (sh = { t: t2, flags, u, v, n, pn, d: dot(c.position, n), depth: slab ? 0.6 : 0.32, piece: inp.pieces[1], lo: [pu, pv], hi: [pu, pv] }));
        sh.lo = [Math.min(sh.lo[0], pu - R), Math.min(sh.lo[1], pv - R)];
        sh.hi = [Math.max(sh.hi[0], pu + R), Math.max(sh.hi[1], pv + R)];
      }
    } else if (inp.box) {
      // a box of the input's half sizes on the cut's axes (the rows of its rotation), moved by the input's offset:
      // Exothermic's box (2.2 by 3.2 m) sits 0.5 m below the charge and goes 1.08 m into the wall
      const h = inp.box, off = inp.offset || [0, 0, 0], m = c.rotation;
      const [ax, ay, az] = m ? [0, 3, 6].map((i) => ({ x: m[i], y: m[i + 1], z: m[i + 2] })) : [X, Y, Z];
      const o = { x: c.position.x, y: c.position.y, z: c.position.z };
      for (const [k, a] of [[0, ax], [1, ay], [2, az]]) { o.x += off[k] * s * a.x; o.y += off[k] * s * a.y; o.z += off[k] * s * a.z; }
      const hs = h.map((v) => v * s);
      // a Hard Breach Charge on a wall opens lower than its inputs (an ellipsoid and six thin rods around the
      // charge): on Kafe one at 1.34 m left a hole from about 0.15 to 1.7 m in the reinforced kitchen wall (round 2,
      // seen in the game's replay viewer), centred 0.45 m below it
      if (!slab && (S.blasts || []).some((b) => b.gadget === "Hard Breach Charge" && Math.abs(b.t - t) < 0.5 &&
        Math.hypot(b.pos.x - c.position.x, b.pos.y - c.position.y, b.pos.z - c.position.z) < 0.5)) o.z -= HARD_BREACH_DROP;
      if (inp.radius >= Math.hypot(...h) - 0.01) {
        // an ellipsoid: its radius is the distance to the box's corner where a box input's is its largest half size
        // (Hard Breach, S.E.L.M.A., Ram's BU-GI). The game breaks its edge into chunks that reach past the
        // ellipsoid: a Hard Breach's 1 m ellipse made a 1.4 m hole on Kafe, a S.E.L.M.A.'s 1.6 by 0.54 m one about
        // 2 by 1 m. Drawn as its extents on the wall's or floor's plane, grown by the game's smallest chunk (0.2 m).
        const { n, u, v } = pn || slab ? plane : basis(az); // on a reinforcement: the charge's z, out of the wall
        const ext = (d) => Math.hypot(...[ax, ay, az].map((a, i) => hs[i] * (a.x * d.x + a.y * d.y + a.z * d.z)));
        cuts.push({ t, o, u, v, n, r: ext(u) + CHUNK_EDGE, r2: ext(v) + CHUNK_EDGE, depth: Math.max(ext(n), 0.32), kind: 4, flags, cell: 0.2, discs: [] });
        continue;
      }
      // a strip of the wall narrower than the input's largest chunk (Exothermic: 0.4 m) falls too: in game Thermite
      // opened a 2.3 by 3 m reinforced panel to its edges where its box left 17 cm at the side and 41 cm at the top
      const wall = wallUnder(o, [ax, ay, az], hs);
      const minPiece = inp.pieces ? inp.pieces[1] + 0.02 : 0;
      if (wall && minPiece > 0) {
        const pc = [0, 1, 2].map((k) => (wall.min[k] + wall.max[k]) / 2), ph = [0, 1, 2].map((k) => (wall.max[k] - wall.min[k]) / 2);
        const thin = [0, 1, 2].reduce((m, k) => (ph[k] < ph[m] ? k : m), 0);
        [ax, ay, az].forEach((a, i) => {
          const av = [a.x, a.y, a.z];
          if (Math.abs(av[thin]) > 0.5 || 2 * hs[i] < minPiece) return; // through the wall, or a box thinner than a chunk
          const pcA = av.reduce((acc, v, k) => acc + v * pc[k], 0), pr = av.reduce((acc, v, k) => acc + Math.abs(v) * ph[k], 0);
          const oc = a.x * o.x + a.y * o.y + a.z * o.z;
          let lo = oc - hs[i], hi = oc + hs[i];
          if (lo > pcA - pr && lo - (pcA - pr) < minPiece) lo = pcA - pr - 0.02;
          if (hi < pcA + pr && pcA + pr - hi < minPiece) hi = pcA + pr + 0.02;
          const shift = (lo + hi) / 2 - oc;
          o.x += a.x * shift; o.y += a.y * shift; o.z += a.z * shift;
          hs[i] = (hi - lo) / 2;
        });
      }
      cuts.push({ t, o, u: ax, v: ay, n: az, r: hs[0], depth: hs[1], kind: 2, half: hs[2], flags, discs: [] });
    } else if (inp.radius > 0) {
      // a ball, broken into chunks on the plane of the wall or floor it is on
      const { n, u, v } = plane;
      const R = inp.radius * s;
      cuts.push({ t, o: c.position, u, v, n, r: R, depth: R, kind: 4, ball: true, flags, cell: cellOf(R), discs: [] });
    }
  }
  bridges(cuts, [...shots.values()]);
  for (const ob of r.cutObjects || []) {
    if (!ob.collapsed || ob.on !== "map" || isObject(ob.object)) continue;
    const pn = panelOf(ob.object, ob.position);
    if (!pn || pn.shape === "window" || pn.shape === "decor") continue;
    const c = [0, 1, 2].map((k) => (pn.min[k] + pn.max[k]) / 2), h = [0, 1, 2].map((k) => (pn.max[k] - pn.min[k]) / 2 + 0.05);
    cuts.push({ t: ob.collapsed.time, o: { x: c[0], y: c[1], z: c[2] }, u: X, v: Y, n: Z, r: h[0], depth: h[1], kind: 2, half: h[2] + 0.1,
      flags: CUT_STUDS | CUT_SLAB, discs: [] });
  }
  // reinforcements: hard breaches by the rules
  for (const hl of r.holes || []) {
    if (!hl.gadget || !HARD.has(hl.gadget) || !hl.origin || !hl.normal || !hl.opened) continue;
    if (reinforced.some((p) => Math.hypot(p.x - hl.origin.x, p.y - hl.origin.y, p.z - hl.origin.z) < 2)) continue; // the game's cut is drawn
    const geo = hl.geometry || {}, [width, round] = OPENING[hl.gadget] || [1.0, 3];
    const h = geo.chargeHeight ?? 1.0, op = openingOf(geo.fits || geo.class, h, width);
    if (!op) continue;
    const u = hl.u || { x: -hl.normal.y, y: hl.normal.x, z: 0 };
    cuts.push({ t: hl.opened.time, o: { x: hl.origin.x, y: hl.origin.y, z: hl.origin.z - h + (op[0] + op[1]) / 2 }, u, v: Z, n: hl.normal,
      r: op[2] / 2, depth: 0.4, kind: 3, b: (op[1] - op[0]) / 2, p: round, flags: CUT_HARD | CUT_STUDS, discs: [] });
  }
}

// cutHash and chunkedJS: the shader's cutHash and chunked(), to the bit
function cutHash(x, y, k) {
  let h = (Math.imul(x, 0x8da6b343) ^ Math.imul(y, 0xd8163841) ^ Math.imul(k, 0xcb1ab31f)) >>> 0;
  h = (h ^ (h >>> 16)) >>> 0; h = Math.imul(h, 0x7feb352d) >>> 0; h = (h ^ (h >>> 15)) >>> 0; h = Math.imul(h, 0x846ca68b) >>> 0; h = (h ^ (h >>> 16)) >>> 0;
  return (h >>> 8) / 16777216;
}
function chunkedJS(px, py, ox, oy, rx, ry, s) {
  const cx = (px + ox) / s, cy = (py + oy) / s, ix = Math.floor(cx), iy = Math.floor(cy), k = Math.round(s * 100) * 4;
  let best = Infinity, bx = 0, by = 0, qx = 0, qy = 0;
  for (let a = -1; a <= 1; a++) for (let e = -1; e <= 1; e++) {
    const x = ix + a, y = iy + e;
    const sx = x + 0.15 + 0.7 * cutHash(x, y, k + 1), sy = y + 0.15 + 0.7 * cutHash(x, y, k + 2);
    const dd = (sx - cx) ** 2 + (sy - cy) ** 2;
    if (dd < best) { best = dd; bx = x; by = y; qx = sx; qy = sy; }
  }
  return Math.hypot((qx * s - ox) / rx, (qy * s - oy) / ry) < 0.72 + 0.4 * cutHash(bx, by, k + 3);
}

// opensAt says whether cut c, once open, removes the point p, as the shader does.
function opensAt(c, p) {
  const d = { x: p.x - c.o.x, y: p.y - c.o.y, z: p.z - c.o.z };
  const dot = (a, b) => a.x * b.x + a.y * b.y + a.z * b.z;
  if (dot(d, d) > c.reach * c.reach) return false;
  if (c.kind === 1) return dot(d, d) < c.r * c.r;
  if (c.kind === 2) return Math.abs(dot(d, c.u)) < c.r && Math.abs(dot(d, c.v)) < c.depth && Math.abs(dot(d, c.n)) < c.half;
  const z = dot(d, c.n), x = dot(d, c.u), y = dot(d, c.v);
  if (c.kind !== 5 && Math.abs(z) > c.depth) return false;
  if (c.kind === 4) {
    let ru = c.r, rv = c.r2 || c.r;
    if (c.ball) { const rr = 1 - (z * z) / (c.r * c.r); if (rr <= 0) return false; ru *= Math.sqrt(rr); rv *= Math.sqrt(rr); }
    if (x * x / (ru * ru) + y * y / (rv * rv) > 1.12 * 1.12 * 1.0001) return false;
    return chunkedJS(x, y, dot(c.o, c.u), dot(c.o, c.v), ru, rv, c.cell);
  }
  if (c.kind === 5) {
    const gx = x + c.r, gy = y + c.depth;
    if (Math.abs(z) >= c.half || gx < 0 || gy < 0 || gx >= 2 * c.r || gy >= 2 * c.depth) return false;
    const nx = Math.round((2 * c.r) / c.cell), bit = Math.floor(gy / c.cell) * nx + Math.floor(gx / c.cell);
    return c.bits[bit] === 1;
  }
  if (c.kind === 3) return (Math.abs(x) / c.r) ** c.p + (Math.abs(y) / c.b) ** c.p < 1;
  if (x * x + y * y > c.r * c.r) return false;
  return c.discs.some((q) => (x - q[0]) ** 2 + (y - q[1]) ** 2 < q[2] * q[2]);
}

const cutReach = (c) => c.kind === 2 || c.kind === 5 ? Math.hypot(c.r, c.depth, c.half) : c.kind === 1 ? c.r : c.kind === 3 ? Math.hypot(c.r, c.b, c.depth)
  : c.kind === 4 ? Math.hypot(Math.max(c.r, c.r2 || 0) * 1.15, c.depth) : Math.hypot(c.r, c.depth);

// Pieces of a soft wall left with nothing holding them fall: in game no plaster hangs in the air between shotgun
// holes. Each damaged wall panel is laid out in 2 cm cells on its middle plane; a cell is open once a cut that goes
// through the wall opens it (cuts that open one face only stop short of the middle plane). What still stands holds only through necks at least
// ISLAND_NECK wide back to the panel's edges (the floor, the ceiling and the frame at the sides): narrower necks
// break, like the strips narrower than a chunk that bridges() opens. What no longer holds falls when the cut that
// freed it opens, drawn as a mask (kind 5) through the wall of the cells that fell and of those the cuts opened.
const ISLAND_CELL = 0.02, ISLAND_NECK = 0.15;
let damagedWalls = []; // the soft walls a cut went through, for structure on them (mode 5): {min, max}
function dropIslands(cuts) {
  damagedWalls = [];
  const strong = cuts.filter((c) => !(c.flags & CUT_FRAME) && !(c.flags & CUT_SLAB) && !(c.flags & CUT_HARD && !(c.flags & CUT_STUDS)));
  if (!strong.length) return;
  for (const c of strong) c.reach = cutReach(c);
  const g = ISLAND_CELL, e = Math.max(1, Math.round((ISLAND_NECK / g - 1) / 2)); // erosion radius, in cells
  const added = [];
  for (const pn of view.panels) {
    if (pn.shape !== "wall") continue;
    const k = pn.max[0] - pn.min[0] < pn.max[1] - pn.min[1] ? 0 : 1, a = 1 - k; // k: through the wall, a: along it
    const lo = [pn.min[a], pn.min[2]], hi = [pn.max[a], pn.max[2]];
    const mid = (pn.min[k] + pn.max[k]) / 2, half = (pn.max[k] - pn.min[k]) / 2;
    if (hi[0] - lo[0] < 0.3 || hi[1] - lo[1] < 0.5 || half > 0.3) continue;
    const near = strong.filter((c) => {
      const o = [c.o.x, c.o.y, c.o.z];
      return [0, 1, 2].every((q) => o[q] > pn.min[q] - c.reach && o[q] < pn.max[q] + c.reach);
    });
    if (!near.length) continue;
    const nx = Math.ceil((hi[0] - lo[0]) / g), nz = Math.ceil((hi[1] - lo[1]) / g);
    const at = (i, j) => { const p = [0, 0, 0]; p[a] = lo[0] + (i + 0.5) * g; p[2] = lo[1] + (j + 0.5) * g; p[k] = mid; return { x: p[0], y: p[1], z: p[2] }; };
    const openT = new Float64Array(nx * nz).fill(Infinity); // when each cell opens (Infinity: never)
    for (let j = 0; j < nz; j++) for (let i = 0; i < nx; i++) {
      const p = at(i, j);
      for (const c of near) if (c.t < openT[j * nx + i] && opensAt(c, p)) openT[j * nx + i] = c.t;
    }
    const times = [...new Set([...openT].filter(Number.isFinite))].sort((x, y) => x - y);
    if (!times.length) continue;
    // panelling and skirting stand up to 12 cm off the wall's faces
    damagedWalls.push({ min: pn.min.map((v, q) => v - (q === k ? 0.12 : 0.005)), max: pn.max.map((v, q) => v + (q === k ? 0.12 : 0.005)) });
    const fallen = new Uint8Array(nx * nz);
    const inside = (i, j) => i >= 0 && j >= 0 && i < nx && j < nz;
    const edge = (i, j) => i < e || j < e || i >= nx - e || j >= nz - e;
    for (const T of times) {
      const closed = (i, j) => inside(i, j) && openT[j * nx + i] > T && !fallen[j * nx + i];
      // solid: closed, with every cell within e closed too (cells past the panel's edges hold)
      const solid = new Uint8Array(nx * nz);
      for (let j = 0; j < nz; j++) for (let i = 0; i < nx; i++) {
        if (!closed(i, j)) continue;
        let ok = true;
        for (let dj = -e; dj <= e && ok; dj++) for (let di = -e; di <= e && ok; di++) if (inside(i + di, j + dj) && !closed(i + di, j + dj)) ok = false;
        solid[j * nx + i] = ok ? 1 : 0;
      }
      // held: solid cells joined to the panel's edges, then every closed cell within e of them
      const held = new Uint8Array(nx * nz), stack = [];
      for (let j = 0; j < nz; j++) for (let i = 0; i < nx; i++) if (edge(i, j) && solid[j * nx + i]) { held[j * nx + i] = 1; stack.push(j * nx + i); }
      while (stack.length) {
        const q = stack.pop(), i = q % nx, j = (q - i) / nx;
        for (const [di, dj] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
          const ii = i + di, jj = j + dj, w = jj * nx + ii;
          if (!inside(ii, jj) || held[w] || !solid[w]) continue;
          held[w] = 1; stack.push(w);
        }
      }
      const keep = new Uint8Array(nx * nz); // a thin rim along the panel's edge holds on the edge itself
      for (let j = 0; j < nz; j++) for (let i = 0; i < nx; i++) {
        if (!closed(i, j)) continue;
        let ok = edge(i, j);
        for (let dj = -e; dj <= e && !ok; dj++) for (let di = -e; di <= e && !ok; di++) if (inside(i + di, j + dj) && held[(j + dj) * nx + i + di]) ok = true;
        keep[j * nx + i] = ok ? 1 : 0;
      }
      // the mask: what falls now, and every cell a cut through the wall opened now. Masking the open cells too clears
      // the slivers the chunks of a hole's edge leave against the 2 cm squares of what fell (specks inside holes)
      const now = (q) => (openT[q] === T) || (openT[q] > T && !fallen[q] && !keep[q]);
      let i0 = nx, i1 = -1, j0 = nz, j1 = -1;
      for (let j = 0; j < nz; j++) for (let i = 0; i < nx; i++) {
        if (!now(j * nx + i)) continue;
        i0 = Math.min(i0, i); i1 = Math.max(i1, i); j0 = Math.min(j0, j); j1 = Math.max(j1, j);
      }
      if (i1 < 0) continue;
      const mx = i1 - i0 + 1, mz = j1 - j0 + 1, bits = new Uint8Array(mx * mz);
      for (let j = j0; j <= j1; j++) for (let i = i0; i <= i1; i++) {
        const q = j * nx + i;
        if (!now(q)) continue;
        bits[(j - j0) * mx + i - i0] = 1;
        if (openT[q] > T) fallen[q] = 1;
      }
      const axis = (q) => ({ x: q === 0 ? 1 : 0, y: q === 1 ? 1 : 0, z: q === 2 ? 1 : 0 }), p = [0, 0, 0];
      p[a] = lo[0] + ((i0 + i1 + 1) * g) / 2; p[2] = lo[1] + ((j0 + j1 + 1) * g) / 2; p[k] = mid;
      const packed = [];
      for (let w = 0; w < bits.length; w += 96) {
        const t = [0, 0, 0, 0];
        for (let c = 0; c < 96 && w + c < bits.length; c++) if (bits[w + c]) t[(c / 24) | 0] += 2 ** (c % 24);
        packed.push(t);
      }
      added.push({ t: T, o: { x: p[0], y: p[1], z: p[2] }, u: axis(a), v: axis(2), n: axis(k), r: (mx * g) / 2, depth: (mz * g) / 2,
        kind: 5, half: half + 0.06, cell: g, flags: CUT_STUDS, bits, discs: packed });
    }
  }
  for (const c of added) cuts.push(c);
}

function buildCuts() {
  const cuts = []; // {t, o, u, v, n, r, depth, kind, flags, discs, half, b, p}
  const r = S.round;
  // the lowest ground players stood on: floor hits within 1 m of it are on the ground, which does not break
  const zs = [];
  for (const p of S.players) for (let k = 0; k < p.samples.length; k += 10) zs.push(p.samples[k].z);
  zs.sort((a, b) => a - b);
  const low = (zs.length ? zs[Math.floor(zs.length * 0.02)] : 0) + 1;
  const X = { x: 1, y: 0, z: 0 }, Y = { x: 0, y: 1, z: 0 }, Z = { x: 0, y: 0, z: 1 };
  if (view.model && r && (r.cuts || []).length && Object.keys(view.inputs).length) {
    recordCuts(cuts, r, low);
  } else if (view.model && r) {
    const opened = []; // blasts that have an opening, by time and place
    for (const hl of r.holes || []) {
      if (!hl.origin || !hl.normal || !hl.opened) continue;
      const slab = hl.surface === "floor" || hl.surface === "ceiling";
      const geo = hl.geometry || {};
      if (hl.gadget) {
        const [width, round] = OPENING[hl.gadget] || [1.0, 3];
        const flags = (geo.studsBroken !== false ? CUT_STUDS : 0) | (HARD.has(hl.gadget) ? CUT_HARD : 0);
        if (slab) {
          if (hl.origin.z > low) cuts.push({ t: hl.opened.time, o: hl.origin, u: X, v: Y, n: Z, r: width * 0.7, depth: 0.6, kind: 1, flags: CUT_SLAB | (flags & CUT_HARD), discs: [] });
        } else {
          const h = geo.chargeHeight ?? 1.0;
          const op = openingOf(geo.fits || geo.class, h, width);
          if (!op) continue;
          const floor = hl.origin.z - h, mid = floor + (op[0] + op[1]) / 2;
          const u = hl.u || { x: -hl.normal.y, y: hl.normal.x, z: 0 };
          cuts.push({ t: hl.opened.time, o: { x: hl.origin.x, y: hl.origin.y, z: mid }, u, v: Z, n: hl.normal, r: op[2] / 2, depth: 0.4, kind: 3,
            b: (op[1] - op[0]) / 2, p: round, flags, discs: [] });
        }
        opened.push({ t: hl.opened.time, o: hl.origin });
        continue;
      }
      if (!hl.u || !hl.v || !(hl.discs || []).length) continue;
      if (slab && hl.origin.z <= low) continue; // the ground outside: nothing to break
      const discs = hl.discs.slice(0, 256);
      const R = discs.reduce((a, d) => Math.max(a, Math.hypot(d[0], d[1]) + d[2]), 0);
      const flags = (geo.studsBroken ? CUT_STUDS : 0) | (slab ? CUT_SLAB : 0);
      cuts.push({ t: hl.opened.time, o: hl.origin, u: hl.u, v: hl.v, n: hl.normal, r: R, depth: slab ? 0.6 : 0.32, kind: 0, flags, discs });
    }
    for (const b of S.blasts || []) {
      const hard = b.destroys === "hard";
      const slab = b.surface === "floor" || b.surface === "ceiling";
      const done = opened.some((o) => Math.abs(o.t - b.t) < 0.2 && Math.hypot(o.o.x - b.pos.x, o.o.y - b.pos.y, o.o.z - b.pos.z) < 0.6);
      if (!done && !(slab && b.pos.z <= low)) {
        const flags = (slab ? CUT_SLAB : CUT_STUDS) | (hard ? CUT_HARD : 0);
        cuts.push({ t: b.t, o: b.pos, u: X, v: Y, n: Z, r: BLAST_RADIUS[b.gadget] ?? 0.6, depth: 0, kind: 1, flags, discs: [] });
      }
      // a blast on or under a hatch opens all of it, unless a reinforcement lay on it and the blast is soft
      for (const pn of view.panels) {
        if (!isHatch(pn)) continue;
        const p = [b.pos.x, b.pos.y, b.pos.z];
        const out = [0, 1, 2].reduce((a, k) => a + Math.max(pn.min[k] - p[k], 0, p[k] - pn.max[k]) ** 2, 0);
        if (out > 0.7 * 0.7) continue;
        const covered = view.fortify.some(({ g }) => g.type === "hatch reinforcement" && g.start <= b.t && g.end > b.t &&
          g.pos.x >= pn.min[0] - 0.3 && g.pos.x <= pn.max[0] + 0.3 && g.pos.y >= pn.min[1] - 0.3 && g.pos.y <= pn.max[1] + 0.3);
        if (covered && !hard) continue;
        const c = [0, 1, 2].map((k) => (pn.min[k] + pn.max[k]) / 2), h = [0, 1, 2].map((k) => (pn.max[k] - pn.min[k]) / 2 + 0.05);
        cuts.push({ t: b.t, o: { x: c[0], y: c[1], z: c[2] }, u: X, v: Y, n: Z, r: h[0], depth: h[1], kind: 2, half: h[2] + 0.1,
          flags: CUT_STUDS | CUT_SLAB | (hard ? CUT_HARD : 0), discs: [] });
      }
    }
  }
  damagedWalls = [];
  if (view.model && r) dropIslands(cuts);
  cuts.sort((a, b) => a.t - b.t);
  const list = cuts.slice(0, 4096);
  const nDiscs = list.reduce((a, c) => a + c.discs.length, 0);
  // how far each cut reaches from its origin, and the squares that covers
  for (const c of list) c.reach = cutReach(c);
  let lo = [Infinity, Infinity], hi = [-Infinity, -Infinity];
  for (const c of list) { lo = [Math.min(lo[0], c.o.x - c.reach), Math.min(lo[1], c.o.y - c.reach)]; hi = [Math.max(hi[0], c.o.x + c.reach), Math.max(hi[1], c.o.y + c.reach)]; }
  const dim = list.length ? [0, 1].map((k) => Math.min(256, Math.max(1, Math.ceil((hi[k] - lo[k]) / GRID_CELL)))) : [1, 1];
  const cells = Array.from({ length: dim[0] * dim[1] }, () => []);
  list.forEach((c, i) => {
    const a = [0, 1].map((k) => Math.max(0, Math.floor(([c.o.x, c.o.y][k] - c.reach - lo[k]) / GRID_CELL)));
    const z = [0, 1].map((k) => Math.min(dim[k] - 1, Math.floor(([c.o.x, c.o.y][k] + c.reach - lo[k]) / GRID_CELL)));
    for (let y = a[1]; y <= z[1]; y++) for (let x = a[0]; x <= z[0]; x++) cells[y * dim[0] + x].push(i); // in time order
  });
  const wallCells = cells.map(() => []);
  for (const w of damagedWalls) {
    const a = [0, 1].map((k) => Math.max(0, Math.floor((w.min[k] - lo[k]) / GRID_CELL)));
    const z = [0, 1].map((k) => Math.min(dim[k] - 1, Math.floor((w.max[k] - lo[k]) / GRID_CELL)));
    for (let y = a[1]; y <= z[1]; y++) for (let x = a[0]; x <= z[0]; x++) wallCells[y * dim[0] + x].push(w);
  }
  const gridStart = list.length * 5 + nDiscs, listStart = gridStart + cells.length;
  const wallStart = listStart + cells.reduce((a, l) => a + l.length, 0);
  const texels = wallStart + wallCells.reduce((a, l) => a + 2 * Math.min(l.length, 64), 0);
  const h = Math.max(1, Math.ceil(texels / CUT_W));
  const data = new Float32Array(CUT_W * h * 4);
  let disc = list.length * 5;
  list.forEach((c, i) => {
    const b = i * 20;
    data.set([c.o.x, c.o.y, c.o.z, c.t], b);
    data.set([c.u.x, c.u.y, c.u.z, c.r], b + 4);
    data.set([c.v.x, c.v.y, c.v.z, c.depth], b + 8);
    data.set([c.n.x, c.n.y, c.n.z, c.kind + 16 * (c.flags || 0)], b + 12);
    data.set(c.kind === 3 ? [c.b, c.p, 0, c.reach] : c.kind === 4 ? [c.cell, c.r2 || 0, c.ball ? 1 : 0, c.reach]
      : [disc, c.kind === 5 ? c.cell : c.discs.length, c.half || 0, c.reach], b + 16);
    for (const d of c.discs) { data.set([d[0], d[1], d[2], d[3] ?? 0], disc * 4); disc++; }
  });
  let at = listStart, wat = wallStart;
  cells.forEach((l, j) => {
    const ws = wallCells[j].slice(0, 64);
    data.set([at, l.length, wat, ws.length], (gridStart + j) * 4);
    for (const i of l) { data[at * 4] = i; at++; }
    for (const w of ws) { data.set([...w.min, 0], wat * 4); data.set([...w.max, 0], (wat + 1) * 4); wat += 2; }
  });
  cutUniforms.uGridOrigin.value.set(list.length ? lo[0] : 0, list.length ? lo[1] : 0);
  cutUniforms.uGridDim.value.set(dim[0], dim[1]);
  cutUniforms.uGridStart.value = gridStart;
  cutUniforms.uCuts.value.dispose();
  const tex = new THREE.DataTexture(data, CUT_W, h, THREE.RGBAFormat, THREE.FloatType);
  tex.needsUpdate = true;
  cutUniforms.uCuts.value = tex;
  cutUniforms.uCutCount.value = list.length;
  render();
}
function setModel(m) {
  clear(mapGroup);
  if (!m) { grid = null; view.panels = []; view.objects = new Set(); view.inputs = {}; }
  view.model = m;
  let plan = "0";
  try { plan = localStorage.getItem("r6dissect.viewer.plan") || "0"; } catch (_) { /* private mode */ }
  $("planUnder").checked = !m || plan === "1";
  if (m) mapGroup.add(m.scene);
  bar.querySelector(".plan-chk").hidden = !view.on || !m;
  applyFloors();
  fitFortify();
  buildCuts();
  render();
}

// ---------- rays against the level ----------
//
// The level has millions of triangles: a ray tested against all of them would take tens of milliseconds. buildGrid
// files each triangle under the 3 m cells its bounds touch; rayLevel walks only the cells along the ray.

const CELL = 3;
let grid = null;
function buildGrid(root) {
  const meshes = [];
  root.traverse((o) => { if (o.isMesh && o.geometry.index) meshes.push(o); });
  const parts = meshes.map((o) => {
    const g = o.geometry, src = g.attributes.position.array, m = o.matrixWorld.elements;
    const pos = new Float32Array(src.length);
    for (let i = 0; i < src.length; i += 3) {
      const x = src[i], y = src[i + 1], z = src[i + 2];
      pos[i] = m[0] * x + m[4] * y + m[8] * z + m[12];
      pos[i + 1] = m[1] * x + m[5] * y + m[9] * z + m[13];
      pos[i + 2] = m[2] * x + m[6] * y + m[10] * z + m[14];
    }
    return { pos, idx: g.index.array };
  });
  const key = (ix, iy, iz) => ((ix + 1024) * 2048 + (iy + 1024)) * 256 + (iz + 128);
  const counts = new Map();
  const each = (fn) => parts.forEach((pt, pi) => {
    const { pos, idx } = pt;
    for (let t = 0; t < idx.length; t += 3) {
      const a = idx[t] * 3, b = idx[t + 1] * 3, c = idx[t + 2] * 3;
      const x0 = Math.floor(Math.min(pos[a], pos[b], pos[c]) / CELL), x1 = Math.floor(Math.max(pos[a], pos[b], pos[c]) / CELL);
      const y0 = Math.floor(Math.min(pos[a + 1], pos[b + 1], pos[c + 1]) / CELL), y1 = Math.floor(Math.max(pos[a + 1], pos[b + 1], pos[c + 1]) / CELL);
      const z0 = Math.floor(Math.min(pos[a + 2], pos[b + 2], pos[c + 2]) / CELL), z1 = Math.floor(Math.max(pos[a + 2], pos[b + 2], pos[c + 2]) / CELL);
      if ((x1 - x0 + 1) * (y1 - y0 + 1) * (z1 - z0 + 1) > 4096) continue; // a huge sky or terrain sheet: skip
      for (let ix = x0; ix <= x1; ix++) for (let iy = y0; iy <= y1; iy++) for (let iz = z0; iz <= z1; iz++) fn(key(ix, iy, iz), pi, t);
    }
  });
  each((k) => counts.set(k, (counts.get(k) || 0) + 1));
  const start = new Map();
  let n = 0;
  for (const [k, c] of counts) { start.set(k, n); n += c; }
  const fill = new Map(start);
  const refs = new Uint32Array(n * 2);
  each((k, pi, t) => { const at = fill.get(k); refs[at * 2] = pi; refs[at * 2 + 1] = t; fill.set(k, at + 1); });
  return { parts, start, counts, refs, key };
}

// rayLevel: distance along a unit ray to the first level triangle below the cut (null: none within far).
// Calls with a `cache` name are reused for 60 ms, which is plenty for camera and aim checks during playback.
const rayCache = new Map();
function rayLevel(o, d, far, cache) {
  if (!grid) return null;
  const now = performance.now();
  if (cache) {
    const c = rayCache.get(cache);
    if (c && now - c.at < 60 && c.o.distanceToSquared(o) < 0.01 && c.d.dot(d) > 0.9995) return c.dist;
  }
  const dist = walkGrid(o, d, far);
  if (cache) rayCache.set(cache, { at: now, o: o.clone(), d: d.clone(), dist });
  return dist;
}

function walkGrid(o, d, far, g = grid, clip = levelClip()) {
  const { parts, start, counts, refs, key } = g;
  const cut = clip + 0.05;
  let ix = Math.floor(o.x / CELL), iy = Math.floor(o.y / CELL), iz = Math.floor(o.z / CELL);
  const step = [Math.sign(d.x), Math.sign(d.y), Math.sign(d.z)];
  const next = (p, i, s, dd) => (dd === 0 ? Infinity : (((i + (s > 0 ? 1 : 0)) * CELL) - p) / dd);
  let tx = next(o.x, ix, step[0], d.x), ty = next(o.y, iy, step[1], d.y), tz = next(o.z, iz, step[2], d.z);
  const dx = d.x ? Math.abs(CELL / d.x) : Infinity, dy = d.y ? Math.abs(CELL / d.y) : Infinity, dz = d.z ? Math.abs(CELL / d.z) : Infinity;
  let best = Infinity, tCell = 0;
  const seen = new Set();
  for (let guard = 0; guard < 2000 && tCell <= far; guard++) {
    const k = key(ix, iy, iz);
    const at = start.get(k);
    if (at !== undefined) {
      const end = at + counts.get(k);
      for (let r = at; r < end; r++) {
        const pi = refs[r * 2], t = refs[r * 2 + 1];
        const id = pi * 16777216 + t;
        if (seen.has(id)) continue;
        seen.add(id);
        const hit = triangleHit(parts[pi], t, o, d);
        if (hit > 0 && hit < best && o.z + d.z * hit <= cut) best = hit;
      }
    }
    const tNext = Math.min(tx, ty, tz);
    if (best <= tNext) break; // nothing in a later cell can be nearer
    tCell = tNext;
    if (tx === tNext) { ix += step[0]; tx += dx; } else if (ty === tNext) { iy += step[1]; ty += dy; } else { iz += step[2]; tz += dz; }
  }
  return best <= far ? best : null;
}

// Möller–Trumbore: distance along the ray to a triangle, or -1
function triangleHit(part, t, o, d) {
  const p = part.pos, idx = part.idx;
  const a = idx[t] * 3, b = idx[t + 1] * 3, c = idx[t + 2] * 3;
  const e1x = p[b] - p[a], e1y = p[b + 1] - p[a + 1], e1z = p[b + 2] - p[a + 2];
  const e2x = p[c] - p[a], e2y = p[c + 1] - p[a + 1], e2z = p[c + 2] - p[a + 2];
  const px = d.y * e2z - d.z * e2y, py = d.z * e2x - d.x * e2z, pz = d.x * e2y - d.y * e2x;
  const det = e1x * px + e1y * py + e1z * pz;
  if (det > -1e-9 && det < 1e-9) return -1;
  const inv = 1 / det;
  const sx = o.x - p[a], sy = o.y - p[a + 1], sz = o.z - p[a + 2];
  const u = (sx * px + sy * py + sz * pz) * inv;
  if (u < 0 || u > 1) return -1;
  const qx = sy * e1z - sz * e1y, qy = sz * e1x - sx * e1z, qz = sx * e1y - sy * e1x;
  const v = (d.x * qx + d.y * qy + d.z * qz) * inv;
  if (v < 0 || u + v > 1) return -1;
  return (e2x * qx + e2y * qy + e2z * qz) * inv;
}

function setStatus3d(text) { const el = $("status"); if (el) el.textContent = text; }

// ---------- start ----------

// The desktop app hands over a model it built: R6V3D.loadModel(arrayBuffer, name).
async function loadModel(buf, name = "model") {
  await parseModel(buf, name);
  if (S.mapName) try { await storeModel(S.mapName, buf); } catch (_) { /* storage full: still shown */ }
}

window.R6V3D = { cuts: cutUniforms, frame, round, setMode, setCamera, view, camera, controls, render, renderer, loadModel, refreshLevel, rayLevel };
setCamera("orbit");
let saved = "2d";
try { saved = localStorage.getItem(MODE_KEY) || "2d"; } catch (_) { /* private mode */ }
if (saved === "3d") setMode(true);
// a round that finished loading before this module ran (viewer.js calls R6V3D.round() only if it exists)
if (S.round && S.players.length && !view.ready) round();
