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
const CAMERAS = ["orbit", "follow", "eyes", "top"];
const CAMERA_LABELS = { orbit: "Free", follow: "Follow", eyes: "Eyes", top: "Top" };
const EYE = { stand: 1.62, crouch: 1.05, prone: 0.35 };
const FORTIFY_SIZE = { // metres: width, height, thickness (docs/format/entities.md: anchors)
  reinforcement: [1.15, 2.5, 0.4], // thicker than the panel so it shows on both faces of the wall
  "hatch reinforcement": [1.2, 1.2, 0.3],
  barricade: [1.2, 2.2, 0.04],
  "hatch cover": [1.2, 1.2, 0.04],
};
const COLORS = { reinforcement: 0x5d8fc4, barricade: 0xb98a52, hole: 0x111111, floorHole: 0x000000 };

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

const camera = new THREE.PerspectiveCamera(55, 1, 0.05, 2000);
camera.up.set(0, 0, 1);
const controls = new OrbitControls(camera, canvas);
controls.enableDamping = false;
controls.screenSpacePanning = true;
controls.addEventListener("change", () => { if (view.camera !== "eyes") render(); });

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
};

// ---------- the mode switch and toolbar ----------

const bar = document.createElement("div");
bar.className = "view3d-bar";
bar.innerHTML = `<div class="seg" role="group" aria-label="View">
    <button class="btn" data-mode="2d" aria-pressed="true">2D</button><button class="btn" data-mode="3d" aria-pressed="false">3D</button>
  </div>
  <div class="seg cams" role="group" aria-label="Camera" hidden>${CAMERAS.map((c) => `<button class="btn" data-cam="${c}" title="${camTitle(c)}">${CAMERA_LABELS[c]}</button>`).join("")}</div>
  <label class="btn model-btn" hidden title="A map model you built from your own game files (docs/3d.md). It stays in this browser.">Map model…<input id="modelFile" type="file" accept=".glb" hidden></label>
  <label class="chk plan-chk" hidden><input id="planUnder" type="checkbox" checked> Floor plan</label>`;
stage.appendChild(bar);

function camTitle(c) {
  return { orbit: "Drag to orbit, right-drag to pan, wheel to zoom (V cycles cameras)", follow: "Stay with the followed player (click a player)", eyes: "The followed player's position and aim", top: "Straight down" }[c];
}

bar.addEventListener("click", (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  if (b.dataset.mode) setMode(b.dataset.mode === "3d");
  if (b.dataset.cam) setCamera(b.dataset.cam);
});
$("modelFile").addEventListener("change", (e) => { const f = e.target.files[0]; if (f) loadModelFile(f); e.target.value = ""; });
$("planUnder").addEventListener("change", () => { applyFloors(); render(); });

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
  view.camera = c;
  for (const b of bar.querySelectorAll("[data-cam]")) b.setAttribute("aria-pressed", String(b.dataset.cam === c));
  controls.enabled = c !== "eyes";
  controls.enableRotate = c !== "top";
  if (c === "top") {
    const t = controls.target;
    camera.position.set(t.x, t.y - 0.01, t.z + Math.max(25, camera.position.distanceTo(t)));
  }
  if (c === "follow") view.lastFollow = null;
  frame();
  V.draw();
}

window.addEventListener("keydown", (e) => {
  if (!view.on || e.target.closest("input, select, textarea")) return;
  if (e.code === "KeyV") setCamera(CAMERAS[(CAMERAS.indexOf(view.camera) + 1) % CAMERAS.length]);
});

function resize() {
  const r = stage.getBoundingClientRect();
  renderer.setPixelRatio(window.devicePixelRatio || 1);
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
      if (x.material) for (const m of [].concat(x.material)) { if (m.map) m.map.dispose(); m.dispose(); }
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
  const r = S.round;

  // floor heights: the low end of where players stand on each floor
  view.floorZ = S.floors.map((f, i) => {
    const zs = [];
    for (const p of S.players) for (let k = 0; k < p.samples.length; k += 5) { const q = p.samples[k]; if (V.floorOf(q.z) === i) zs.push(q.z); }
    zs.sort((a, b) => a - b);
    if (zs.length > 20) return zs[Math.floor(zs.length * 0.05)];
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
    const mat = new THREE.MeshBasicMaterial({ color: floorish ? COLORS.floorHole : COLORS.hole, side: THREE.DoubleSide, transparent: true, opacity: 0.7, clippingPlanes: clipPlanes, polygonOffset: true, polygonOffsetFactor: -2 });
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
  const mesh = new THREE.Mesh(geo, mat);
  mesh.quaternion.copy(q);
  mesh.position.set(g.pos.x, g.pos.y, g.pos.z);
  mesh.visible = false;
  roundGroup.add(mesh);
  view.fortify.push({ mesh, g });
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
  controls.update();
  view.framed = true;
}

// ---------- figures ----------

function makeFigure(p) {
  const color = new THREE.Color(p.color);
  const group = new THREE.Group();
  const bodyMat = new THREE.MeshLambertMaterial({ color });
  const body = new THREE.Mesh(new THREE.CapsuleGeometry(0.28, 1, 4, 10), bodyMat);
  body.rotation.x = Math.PI / 2; // capsule axis along z
  const head = new THREE.Mesh(new THREE.SphereGeometry(0.17, 12, 10), bodyMat);
  const nose = new THREE.Mesh(new THREE.ConeGeometry(0.12, 0.35, 10), new THREE.MeshBasicMaterial({ color: 0xffffff }));
  nose.rotation.z = -Math.PI / 2; // points along +x
  const aimGeo = new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(), new THREE.Vector3(1, 0, 0)]);
  const aim = new THREE.Line(aimGeo, new THREE.LineBasicMaterial({ color, transparent: true, opacity: 0.85 }));
  const ring = new THREE.Mesh(new THREE.TorusGeometry(0.5, 0.05, 6, 24), new THREE.MeshBasicMaterial({ color }));
  ring.visible = false;
  const ghostMat = new THREE.MeshLambertMaterial({ color: 0x5b636e, transparent: true, opacity: 0.6 });
  const corpse = new THREE.Mesh(new THREE.CapsuleGeometry(0.25, 1, 4, 8), ghostMat);
  corpse.rotation.z = Math.PI / 2;
  corpse.visible = false;
  const facing = new THREE.Group(); // turns with yaw
  facing.add(nose);
  group.add(body, head, facing, aim, ring, corpse);
  const label = document.createElement("div");
  label.className = "lbl3d";
  label.textContent = p.name;
  label.style.borderColor = p.color;
  labels.appendChild(label);
  return { group, body, head, nose, facing, aim, ring, corpse, label, p };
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
  if (!s || s.gone || s.z > clipZ + 0.2) { g.visible = false; fig.label.hidden = true; return null; }
  g.visible = true;
  const st = V.statusAt(p, t);
  const dead = s.dead || st.dead;
  g.position.set(s.x, s.y, s.z);
  const followed = S.follow === p.name;
  const prone = s.stance < -0.5 || st.downed;
  const h = dead ? 0 : prone ? 0.5 : eyeHeight(s.stance) + 0.2;
  fig.body.visible = fig.head.visible = fig.facing.visible = !dead;
  fig.corpse.visible = dead;
  fig.aim.visible = !dead && o.aim && !(followed && view.camera === "eyes");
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
  fig.ring.visible = st.downed && !dead;
  fig.ring.position.set(0, 0, 0.05);
  const eye = new THREE.Vector3(0, 0, prone ? 0.35 : h - 0.12);
  if (fig.aim.visible) {
    const d = aimDir(s).multiplyScalar(followed ? 12 : 4);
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

function shownFloorClip() {
  const i = S.floor;
  const f = S.floors[i];
  if (!f) return 1e6;
  const base = view.floorZ[i] ?? 0;
  const next = view.floorZ[i + 1];
  const hi = f.z[1];
  let top = next !== undefined ? next - 0.15 : base + 3.2;
  if (hi !== null && hi !== undefined) top = Math.min(top, Math.max(hi, base + 2.2) + 0.4);
  return i === S.floors.length - 1 && next === undefined ? base + 3.2 : top;
}

function applyFloors() {
  const showPlan = !view.model || $("planUnder").checked;
  view.floorMeshes.forEach((m, i) => {
    if (m.walls) m.walls.visible = !view.model && i <= S.floor;
    m.visible = showPlan && i <= S.floor;
    m.material.opacity = i === S.floor ? (view.model ? 0.55 : 1) : 0.18;
  });
}

let lastFloor = -1;
function frame() {
  if (!view.on || !S.round || !view.ready) return;
  if (!view.built) buildRound();
  const t = S.t;
  const o = optsNow();
  const clipZ = shownFloorClip();
  clip.constant = clipZ;
  if (lastFloor !== S.floor) { lastFloor = S.floor; applyFloors(); }

  for (const h of view.holes) h.mesh.visible = o.bullets !== false && t >= h.t;
  for (const f of view.fortify) f.mesh.visible = o.fortify3d && t >= f.g.start && t <= f.g.end;

  let followInfo = null;
  for (const fig of view.players.values()) {
    const info = updateFigure(fig, t, o, clipZ);
    if (info && info.followed) followInfo = info;
  }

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

  // cameras
  if (view.camera === "follow" && followInfo) {
    const now = new THREE.Vector3(followInfo.s.x, followInfo.s.y, followInfo.s.z + 1);
    if (view.lastFollow && view.lastFollowName === S.follow) camera.position.add(now.clone().sub(view.lastFollow));
    else camera.position.copy(now).add(new THREE.Vector3(-6, -6, 7));
    controls.target.copy(now);
    view.lastFollow = now; view.lastFollowName = S.follow;
    controls.update();
  } else if (view.camera === "eyes" && followInfo) {
    camera.position.copy(followInfo.eye);
    const d = aimDir(followInfo.s);
    camera.lookAt(followInfo.eye.clone().add(d));
    controls.target.copy(followInfo.eye.clone().add(d.multiplyScalar(2)));
  }

  render();
  placeLabels(o);
}

function firstAfter(list, t) {
  let lo = 0, hi = list.length;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (list[mid].t < t) lo = mid + 1; else hi = mid; }
  return lo;
}

function optsNow() {
  const o = {};
  for (const id of ["aim", "names", "shots", "effects", "fortify", "bullets"]) { const el = $(id); o[id] = el ? el.checked : true; }
  o.fortify3d = true; // panels are the structure in 3D: always on
  o.bullets = true;
  return o;
}

const tmp = new THREE.Vector3();
function placeLabels(o) {
  const r = canvas.getBoundingClientRect();
  for (const fig of view.players.values()) {
    const show = o.names && fig.group.visible && !(view.camera === "eyes" && S.follow === fig.p.name);
    if (!show) { fig.label.hidden = true; continue; }
    tmp.copy(fig.group.position);
    tmp.z += 2.1;
    tmp.project(camera);
    if (tmp.z > 1 || Math.abs(tmp.x) > 1.1 || Math.abs(tmp.y) > 1.1) { fig.label.hidden = true; continue; }
    fig.label.hidden = false;
    fig.label.style.transform = `translate(${((tmp.x + 1) / 2) * r.width}px, ${((1 - tmp.y) / 2) * r.height}px) translate(-50%, -100%)`;
    fig.label.classList.toggle("dead", fig.corpse.visible);
    fig.label.classList.toggle("followed", S.follow === fig.p.name);
  }
}

function render() {
  if (view.on) renderer.render(scene, camera);
}

// ---------- picking: click a player to follow ----------

const ray = new THREE.Raycaster();
let downAt = null;
canvas.addEventListener("pointerdown", (e) => { downAt = { x: e.clientX, y: e.clientY }; });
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
canvas.addEventListener("dblclick", () => { frameRound(); render(); });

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
      root.traverse((o) => {
        if (!o.isMesh) return;
        o.material = new THREE.MeshLambertMaterial({ color: partColor(o), side: THREE.DoubleSide, clippingPlanes: clipPlanes, transparent: false });
      });
      setModel({ name, scene: root });
      resolve();
    }, (err) => { setStatus3d(`Could not read the map model: ${err.message || err}`); resolve(); });
  });
}

// partColor tells structure apart by the part's name (r6-maps: docs in its export.rs): breakable walls (soft walls),
// breakable floors (hatches), other breakables (barricades, glass, furniture), ground, structure.
function partColor(o) {
  const n = `${o.name} ${o.parent ? o.parent.name : ""}`.toLowerCase();
  if (/breakable:wall/.test(n)) return 0xd8a066;
  if (/breakable:floor/.test(n)) return 0xe0c040;
  if (/breakable:object/.test(n)) return 0xa77b4f;
  if (/^plate|plate/.test(n)) return 0x4a5058;
  if (/^ground|ground:/.test(n)) return 0x6f7782;
  if (/^structure|structure:/.test(n) && !/breakable/.test(n)) return 0x9aa3ad;
  if (/hatch/.test(n)) return 0xd9b44a;
  if (/soft|break|destruct|wall_d|frac/.test(n)) return 0xc9a27a;
  if (/barric|window|door/.test(n)) return 0xa77b4f;
  if (/floor|ground|stair/.test(n)) return 0x6f7782;
  return 0x9aa3ad;
}

function setModel(m) {
  clear(mapGroup);
  view.model = m;
  if (m) mapGroup.add(m.scene);
  bar.querySelector(".plan-chk").hidden = !view.on || !m;
  applyFloors();
  render();
}

function setStatus3d(text) { const el = $("status"); if (el) el.textContent = text; }

// ---------- start ----------

// The desktop app hands over a model it built: R6V3D.loadModel(arrayBuffer, name).
async function loadModel(buf, name = "model") {
  await parseModel(buf, name);
  if (S.mapName) try { await storeModel(S.mapName, buf); } catch (_) { /* storage full: still shown */ }
}

window.R6V3D = { frame, round, setMode, view, camera, controls, render, loadModel, refreshLevel };
setCamera("orbit");
let saved = "2d";
try { saved = localStorage.getItem(MODE_KEY) || "2d"; } catch (_) { /* private mode */ }
if (saved === "3d") setMode(true);
