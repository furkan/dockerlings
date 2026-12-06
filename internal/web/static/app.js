"use strict";

// Dockerlings web UI. Plain JS, no build step: the Go binary embeds this file.

const POLL_DOCKER_MS = 2000;
const POLL_FILES_MS = 3000;

const state = {
  course: null,        // /api/course
  id: null,            // selected exercise id
  exercise: null,      // /api/exercises/{id}
  tab: "prompt",
  scope: "exercise",   // live view: "exercise" or "all"
  checkFor: null,      // exercise the check panel belongs to
  checking: false,
  dockerKey: "",       // last rendered snapshot, to skip identical re-renders
};

// ── Helpers ─────────────────────────────────────────────────

const $ = (id) => document.getElementById(id);

// h builds an element. Strings become text nodes, so nothing is parsed as
// HTML except the trusted icon constants passed as {svg}.
function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v == null) continue;
    if (k === "class") el.className = v;
    else if (k === "svg") el.innerHTML = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat()) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

async function api(path, opts = {}) {
  const res = await fetch(path, opts);
  if (!res.ok) {
    let msg = res.statusText;
    try { msg = (await res.json()).error || msg; } catch { /* not JSON */ }
    throw new Error(msg);
  }
  return res.json();
}

const stripAnsi = (s) => s.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, "");

function ago(iso) {
  if (!iso) return "";
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 60) return `${Math.floor(s)}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

let toastTimer;
function toast(msg) {
  const t = $("toast");
  t.textContent = msg;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 3200);
}

async function copy(text, done) {
  try {
    await navigator.clipboard.writeText(text);
    toast(done);
  } catch {
    $("copy-text").value = text;
    $("copy-dialog").showModal();
    $("copy-text").select();
  }
}

// ── Icons ───────────────────────────────────────────────────

const I = {
  done: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="7.5"/><path class="tick" d="M6.8 10.9 4.3 8.4l1-1 1.5 1.5 3.9-3.9 1 1z"/></svg>',
  current: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6.3" fill="none" stroke="currentColor" stroke-width="1.6"/><circle cx="8" cy="8" r="3"/></svg>',
  open: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6.3" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>',
  lock: '<svg viewBox="0 0 16 16"><path d="M5 7V5.2a3 3 0 0 1 6 0V7h.6c.5 0 .9.4.9.9v5.2c0 .5-.4.9-.9.9H4.4a.9.9 0 0 1-.9-.9V7.9c0-.5.4-.9.9-.9zm1.4 0h3.2V5.2a1.6 1.6 0 0 0-3.2 0z"/></svg>',
  check: '<svg viewBox="0 0 16 16"><path d="M6.2 11.9 2.6 8.3l1.2-1.2 2.4 2.4 6-6 1.2 1.2z"/></svg>',
  cross: '<svg viewBox="0 0 16 16"><path d="m4.1 3 3.9 3.9L11.9 3 13 4.1 9.1 8l3.9 3.9-1.1 1.1L8 9.1 4.1 13 3 11.9 6.9 8 3 4.1z"/></svg>',
  dot: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="2.2"/></svg>',
  host: '<svg viewBox="0 0 16 16"><path d="M2 3h12a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H9.5v1.5H11V15H5v-1.5h1.5V12H2a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zm.5 1.5v6h11v-6z"/></svg>',
  net: '<svg viewBox="0 0 16 16"><path d="M8 1a2 2 0 0 1 .8 3.8v2.4h4.4c.4 0 .8.4.8.8v2.2a2 2 0 1 1-1.6 0V8.8H8.8v1.4a2 2 0 1 1-1.6 0V8.8H3.6v1.4a2 2 0 1 1-1.6 0V8c0-.4.4-.8.8-.8h4.4V4.8A2 2 0 0 1 8 1z"/></svg>',
  vol: '<svg viewBox="0 0 16 16"><path d="M8 1.5c3.3 0 5.5 1 5.5 2.3v8.4c0 1.3-2.2 2.3-5.5 2.3s-5.5-1-5.5-2.3V3.8C2.5 2.5 4.7 1.5 8 1.5zm0 1.5C5.4 3 4 3.6 4 3.8s1.4.8 4 .8 4-.6 4-.8S10.6 3 8 3z"/></svg>',
  bind: '<svg viewBox="0 0 16 16"><path d="M1.5 3.5a1 1 0 0 1 1-1h3.6l1.5 1.5h5.9a1 1 0 0 1 1 1v7.5a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1z"/></svg>',
  arrow: '<svg viewBox="0 0 16 16"><path d="M9.3 3.3 14 8l-4.7 4.7-1.1-1.1 2.8-2.8H2V7.2h9L8.2 4.4z"/></svg>',
  boxes: '<svg viewBox="0 0 48 48"><rect x="5" y="24" width="17" height="17" rx="3" fill="none" stroke="currentColor" stroke-width="2.5"/><rect x="26" y="24" width="17" height="17" rx="3" fill="none" stroke="currentColor" stroke-width="2.5"/><rect x="15.5" y="5" width="17" height="17" rx="3" fill="none" stroke="currentColor" stroke-width="2.5" stroke-dasharray="4 3"/></svg>',
};

// ── Course and sidebar ──────────────────────────────────────

async function loadCourse() {
  state.course = await api("/api/course");
  renderSidebar();
  renderProgress();
}

function renderProgress() {
  const { done, total } = state.course;
  $("progress").hidden = false;
  $("progress-fill").style.width = `${(100 * done) / total}%`;
  $("progress-text").textContent = `${done} of ${total} done`;
}

function renderSidebar() {
  const list = $("exercise-list");
  list.replaceChildren(...state.course.exercises.map((ex) => {
    const isCurrent = ex.id === state.course.current;
    const kind = ex.state === "done" ? "done" : isCurrent ? "current" : ex.state === "locked" ? "locked" : "open";
    const label = { done: "done", current: "current exercise", locked: "locked", open: "available" }[kind];
    return h("li", { class: ex.state },
      h("a", { href: `#${ex.id}`, "aria-current": ex.id === state.id ? "page" : false, title: `${ex.title} (${label})` },
        h("span", { class: `mark ${kind}`, svg: I[kind], "aria-label": label }),
        h("span", { class: "ex-id" }, ex.id),
        h("span", { class: "ex-title" }, ex.title)));
  }));
}

// On a phone the list is a horizontal strip: scroll it to the selection
// without moving the page.
function revealInStrip() {
  const list = $("exercise-list");
  const a = list.querySelector('[aria-current="page"]');
  if (a && list.scrollWidth > list.clientWidth) {
    list.scrollLeft = a.parentElement.offsetLeft - (list.clientWidth - a.offsetWidth) / 2;
  }
}

// ── Exercise ────────────────────────────────────────────────

async function select(id) {
  const ex = state.course.exercises.find((e) => e.id === id);
  if (!ex) return select(state.course.current || state.course.exercises[0].id);
  state.id = id;
  state.dockerKey = "";
  renderSidebar();
  revealInStrip();
  $("check").hidden = state.checkFor !== id;

  state.exercise = await api(`/api/exercises/${id}`);
  renderHead();
  $("panel-prompt").innerHTML = state.exercise.prompt_html; // rendered from the repo's markdown, raw HTML escaped
  $("panel-hint").replaceChildren();
  showTab("prompt");
  pollDocker();
  document.title = `${id} · ${ex.title} · Dockerlings`;
}

function renderHead() {
  const ex = state.exercise;
  const index = state.course.exercises.findIndex((e) => e.id === ex.id) + 1;
  $("ex-eyebrow").textContent = `${ex.id} · exercise ${index} of ${state.course.total} · ${ex.track} track`;
  $("ex-title").textContent = ex.title;
  const pill = $("ex-state");
  pill.className = `pill ${ex.state}`;
  pill.textContent = { done: "Done", available: "Ready", locked: `Locked · finish ${ex.depends_on} first` }[ex.state];
  $("ex-dir-text").textContent = ex.dir;
  const btn = $("btn-check");
  btn.disabled = state.checking || ex.state === "locked";
  btn.title = ex.state === "locked" ? `Finish ${ex.depends_on} first` : "Run the check (c)";
}

function showTab(tab) {
  state.tab = tab;
  for (const b of document.querySelectorAll(".tab")) b.setAttribute("aria-selected", String(b.dataset.tab === tab));
  for (const t of ["prompt", "files", "hint"]) $(`panel-${t}`).hidden = t !== tab;
  if (tab === "hint") loadHint();
  if (tab === "files") loadFiles();
}

async function loadHint() {
  if ($("panel-hint").childElementCount) return;
  const { hint_html } = await api(`/api/exercises/${state.id}/hint`);
  $("panel-hint").innerHTML = hint_html;
}

let filesKey = "";
async function loadFiles() {
  const id = state.id;
  const data = await api(`/api/exercises/${id}/files`);
  if (id !== state.id) return;
  const key = JSON.stringify(data);
  if (key === filesKey && $("panel-files").childElementCount) return;
  filesKey = key;
  $("panel-files").replaceChildren(
    h("p", { class: "files-note" }, `What's in ${data.dir} right now. Edit the files in your own editor; this view follows along.`),
    ...(data.files.length ? data.files.map((f) =>
      h("div", { class: "file" },
        h("div", { class: "file-name" }, f.path, f.lang && h("span", { class: "lang" }, f.lang)),
        f.note ? h("div", { class: "note" }, f.note) : h("pre", {}, h("code", {}, f.content || " "))))
      : [h("div", { class: "empty" }, h("span", { svg: I.boxes }), h("p", {}, "This exercise starts with an empty directory."))]),
  );
}

// ── Check ───────────────────────────────────────────────────

async function runCheck() {
  if (state.checking || !state.exercise || state.exercise.state === "locked") return;
  const id = state.id;
  state.checking = true;
  state.checkFor = id;
  renderHead();
  startCheckPanel(id);

  let result = null;
  try {
    const res = await fetch(`/api/exercises/${id}/check`, { method: "POST", headers: { "X-Dockerlings": "1" } });
    if (!res.ok) {
      let msg = res.statusText;
      try { msg = (await res.json()).error || msg; } catch { /* not JSON */ }
      throw new Error(msg);
    }
    await readEvents(res.body, (event, data) => {
      if (event === "output") appendOutput(data.text);
      else if (event === "event") addStep(data);
      else if (event === "result") result = data;
      else if (event === "error") throw new Error(data.error);
    });
    if (!result) throw new Error("The connection closed before the check finished.");
    finishCheck(result);
  } catch (err) {
    finishCheck({ passed: false, error: err.message });
  } finally {
    state.checking = false;
    await loadCourse();
    if (state.id === id) {
      state.exercise.state = state.course.exercises.find((e) => e.id === id).state;
    }
    renderHead();
    pollDocker();
  }
}

// readEvents parses a text/event-stream body.
async function readEvents(body, onEvent) {
  const reader = body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += value;
    let i;
    while ((i = buf.indexOf("\n\n")) >= 0) {
      const block = buf.slice(0, i);
      buf = buf.slice(i + 2);
      let event = "message", data = "";
      for (const line of block.split("\n")) {
        if (line.startsWith("event: ")) event = line.slice(7);
        else if (line.startsWith("data: ")) data += line.slice(6);
      }
      onEvent(event, JSON.parse(data));
    }
  }
}

function startCheckPanel(id) {
  const ex = state.course.exercises.find((e) => e.id === id);
  const panel = $("check");
  panel.hidden = false;
  panel.className = "check running";
  $("check-icon").innerHTML = '<span class="spinner"></span>';
  $("check-title").textContent = `Checking ${id}…`;
  $("check-sub").textContent = ex.title;
  $("steps").replaceChildren();
  $("output").textContent = "";
  $("output-wrap").open = false;
  $("failure").hidden = true;
  $("btn-next").hidden = true;
}

// settleRunningStep ends the step in progress: done, or the one that failed.
function settleRunningStep(failed = false) {
  const running = $("steps").querySelector("li.running");
  if (!running) return;
  running.classList.remove("running");
  running.classList.add(failed ? "failed" : "done");
  running.firstChild.innerHTML = failed ? I.cross : I.dot;
}

function addStep(ev) {
  settleRunningStep(ev.type === "fail");
  if (ev.type === "fail") return; // the message is in the failure box
  const li = h("li", { class: ev.type === "pass" ? "pass" : "info running" },
    h("span", { class: "si" }), h("span", {}, ev.message));
  li.firstChild.innerHTML = ev.type === "pass" ? I.check : '<span class="spinner"></span>';
  $("steps").append(li);
}

function appendOutput(text) {
  const pre = $("output");
  const atBottom = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
  pre.append(stripAnsi(text));
  if (atBottom) pre.scrollTop = pre.scrollHeight;
}

function finishCheck(r) {
  settleRunningStep();
  const panel = $("check");
  if (r.passed) {
    panel.className = "check passed";
    $("check-icon").innerHTML = I.check;
    $("check-title").textContent = "Passed!";
    $("check-sub").textContent = `${state.checkFor} is done.`;
    const next = $("btn-next");
    next.hidden = false;
    if (r.next) {
      next.textContent = `Next: ${r.next} · ${r.next_title} →`;
      next.onclick = () => { location.hash = r.next; };
    } else {
      next.textContent = "That was the last exercise. Nice work! 🎉";
      next.onclick = null;
    }
    return;
  }
  panel.className = "check failed";
  $("check-icon").innerHTML = I.cross;
  $("failure").hidden = false;
  if (r.error) {
    $("check-title").textContent = "The check couldn't run";
    $("check-sub").textContent = "This is a problem with running the check, not with your solution.";
    $("failure-msg").textContent = r.error;
    $("failure-hint").textContent = "";
    return;
  }
  $("check-title").textContent = "Not yet";
  $("check-sub").textContent = "Here's what the check found.";
  $("failure-msg").textContent = r.failure.message;
  $("failure-hint").textContent = r.failure.hint || "";
  // A command failed without the checker explaining it: the output has the error.
  if (r.failure.message.startsWith("The check stopped")) $("output-wrap").open = true;
}

// ── Assistant ───────────────────────────────────────────────

async function askAssistant() {
  try {
    const { text } = await api(`/api/exercises/${state.id}/assistant`);
    await copy(text, "Copied. Paste it into Claude Code, Codex or any chat assistant.");
  } catch (err) {
    toast(`Couldn't build the message: ${err.message}`);
  }
}

// ── Live Docker view ────────────────────────────────────────

let dockerInflight = false;
async function pollDocker() {
  if (dockerInflight || !state.id) return;
  dockerInflight = true;
  try {
    const snap = await api(`/api/docker?exercise=${encodeURIComponent(state.id)}`);
    $("docker-status").className = `docker-status ${snap.error ? "bad" : "ok"}`;
    $("docker-status").title = snap.error ? `Docker is not reachable: ${snap.error}` : "Docker is running";
    document.querySelector(".live").classList.toggle("stale", !!snap.error);
    // Re-render only on a change (re-rendering resets hover and text
    // selection), or every 30s so "up 3m" stays current.
    const key = `${state.id} ${state.scope} ${Math.floor(Date.now() / 30000)} ${JSON.stringify(snap)}`;
    if (key === state.dockerKey) return;
    state.dockerKey = key;
    renderLive(snap);
  } catch (err) {
    $("docker-status").className = "docker-status bad";
    document.querySelector(".live").classList.add("stale");
  } finally {
    dockerInflight = false;
  }
}

function renderLive(snap) {
  const body = $("live-body");
  if (snap.error) {
    body.replaceChildren(h("div", { class: "live-error" },
      h("b", {}, "Docker isn't reachable. "),
      "Start Docker Desktop or the Docker service; this view updates by itself.",
      h("div", { class: "more" }, h("code", {}, snap.error))));
    return;
  }

  const all = state.scope === "all";
  const containers = snap.containers.filter((c) => all || c.relevant);
  const shownNames = new Set(containers.map((c) => c.name));
  const usedNets = new Set(containers.flatMap((c) => c.networks));
  const usedVols = new Set(containers.flatMap((c) => c.mounts.filter((m) => m.type === "volume").map((m) => m.name)));
  const networks = snap.networks.filter((n) => usedNets.has(n.name) || (all ? !n.builtin : n.relevant));
  const volumes = snap.volumes.filter((v) => usedVols.has(v.name) || (!v.anonymous && (all || v.relevant)));

  if (!all && !containers.length && !networks.length && !volumes.length) {
    const others = snap.containers.length;
    body.replaceChildren(h("div", { class: "empty" },
      h("span", { svg: I.boxes }),
      h("p", {}, `Nothing from ${state.id} exists yet.`),
      h("p", { class: "small" }, "The containers, networks and volumes this exercise uses appear here as soon as you create them."),
      others ? h("p", { class: "small" }, `${others} other container${others === 1 ? "" : "s"} on this machine: see Everything.`) : null));
    return;
  }

  const parts = [h("div", { class: "section-label" }, "Your machine"), renderHost(containers)];

  // Each container sits in one network box: its first custom network, else
  // the first it has. Containers in several networks say so.
  const rank = (n) => (n.relevant ? 0 : 1) + (n.builtin ? 2 : 0);
  const netOrder = [...networks].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  const byNet = new Map(netOrder.map((n) => [n.name, []]));
  const loose = [];
  for (const c of containers) {
    const home = netOrder.find((n) => c.networks.includes(n.name));
    (home ? byNet.get(home.name) : loose).push(c);
  }
  if (netOrder.length || loose.length) parts.push(h("div", { class: "section-label" }, "Networks and containers"));
  for (const n of netOrder) {
    const list = byNet.get(n.name);
    const label = n.name === "bridge" ? "default bridge" : n.name;
    parts.push(h("div", { class: `net${n.relevant && all ? " relevant" : ""}` },
      h("div", { class: "net-label" }, h("span", { svg: I.net }), "network ", h("b", {}, label),
        h("span", { class: "driver" }, n.driver)),
      list.length ? list.map((c) => renderContainer(c, n.name, all)) : h("div", { class: "net-empty" }, "No containers attached yet.")));
  }
  for (const c of loose) parts.push(renderContainer(c, null, all));

  if (volumes.length) {
    parts.push(h("div", { class: "section-label" }, "Volumes"));
    parts.push(h("div", { class: "vols" }, volumes.map((v) => {
      const users = containers.filter((c) => c.mounts.some((m) => m.name === v.name)).map((c) => c.name);
      return h("div", { class: `vol${v.relevant && all ? " relevant" : ""}` },
        h("span", { class: "vol-icon", svg: I.vol }), h("b", {}, v.anonymous ? `${v.name.slice(0, 12)}… (anonymous)` : v.name),
        h("span", {}, users.length ? `used by ${users.join(", ")}` : "not used by a container"));
    })));
  }
  if (!all) {
    const others = snap.containers.filter((c) => !shownNames.has(c.name)).length;
    if (others) parts.push(h("div", { class: "more" }, `${others} more container${others === 1 ? "" : "s"} on this machine under Everything.`));
  }
  body.replaceChildren(...parts);
}

function renderHost(containers) {
  const ports = containers.flatMap((c) => c.ports.map((p) => ({ ...p, c })));
  return h("div", { class: "host" },
    h("div", { class: "host-title" }, h("span", { svg: I.host }), "localhost"),
    ports.length
      ? h("div", { class: "host-ports" }, ports.map((p) => {
          const local = ["", "0.0.0.0", "::", "127.0.0.1", "::1"].includes(p.host_ip) && p.proto === "tcp";
          const addr = `localhost:${p.host_port}`;
          return h("div", { class: "host-port" },
            local && p.c.state === "running"
              ? h("a", { href: `http://${addr}`, target: "_blank", rel: "noopener" }, addr)
              : h("span", {}, addr),
            h("span", { class: "arr", svg: I.arrow }), `${p.c.name}:${p.container_port}${p.proto === "tcp" ? "" : "/" + p.proto}`);
        }))
      : h("div", { class: "host-empty" }, "No ports published to your machine."));
}

function renderContainer(c, inNet, all) {
  const bad = c.state === "exited" && c.exit_code !== 0;
  let status = c.state;
  if (c.state === "running") status = `up ${ago(c.started_at)}${c.health ? ` · ${c.health}` : ""}`;
  else if (c.state === "exited") status = `exited (${c.exit_code}) ${ago(c.finished_at)} ago`;

  const chips = [];
  for (const p of c.ports) chips.push(h("span", { class: "chip port" }, `${p.host_port} → ${p.container_port}`));
  for (const e of c.exposed) chips.push(h("span", { class: "chip muted", title: "EXPOSEd in the image but not published with -p" }, `${e} not published`));
  for (const m of c.mounts) {
    if (m.type === "volume") chips.push(h("span", { class: "chip vol", title: `volume ${m.name}` }, h("span", { svg: I.vol }), `${m.name.length > 24 ? m.name.slice(0, 12) + "…" : m.name} → ${m.destination}${m.rw ? "" : " (ro)"}`));
    else if (m.type === "bind") chips.push(h("span", { class: "chip bind", title: `bind mount ${m.source}` }, h("span", { svg: I.bind }), `${shortPath(m.source)} → ${m.destination}${m.rw ? "" : " (ro)"}`));
    else chips.push(h("span", { class: "chip" }, `${m.type} → ${m.destination}`));
  }
  const also = c.networks.filter((n) => n !== inNet);
  if (also.length) chips.push(h("span", { class: "chip muted" }, `also on ${also.join(", ")}`));
  if (c.project) chips.push(h("span", { class: "chip", title: "Docker Compose project / service" }, `compose ${c.project}/${c.service}`));

  return h("div", { class: `ctr${c.relevant && all ? " relevant" : ""}` },
    h("div", { class: "ctr-top" },
      h("span", { class: `sdot ${c.state}${bad ? " bad" : ""}` }),
      h("span", { class: "ctr-name", title: c.name }, c.name),
      h("span", { class: `ctr-status${bad ? " bad" : ""}` }, status)),
    h("div", { class: "ctr-image" }, c.image),
    chips.length ? h("div", { class: "chips" }, chips) : null);
}

function shortPath(p) {
  const parts = p.split(/[\\/]/).filter(Boolean);
  return parts.length > 2 ? `…/${parts.slice(-2).join("/")}` : p;
}

// ── Wiring ──────────────────────────────────────────────────

function route() {
  const id = decodeURIComponent(location.hash.slice(1));
  select(id || state.course.current || state.course.exercises[0].id).catch((err) => toast(err.message));
}

function wire() {
  $("btn-check").addEventListener("click", runCheck);
  $("btn-assistant").addEventListener("click", askAssistant);
  $("btn-assistant-2").addEventListener("click", askAssistant);
  $("btn-show-hint").addEventListener("click", () => { showTab("hint"); $("panel-hint").scrollIntoView({ behavior: "smooth" }); });
  $("check-close").addEventListener("click", () => { if (!state.checking) { $("check").hidden = true; state.checkFor = null; } });
  $("ex-dir").addEventListener("click", () => copy(`cd ${state.exercise.dir}`, `Copied: cd ${state.exercise.dir}`));
  for (const b of document.querySelectorAll(".tab")) b.addEventListener("click", () => showTab(b.dataset.tab));
  for (const b of document.querySelectorAll(".segmented button")) {
    b.addEventListener("click", () => {
      state.scope = b.dataset.scope;
      for (const o of document.querySelectorAll(".segmented button")) o.setAttribute("aria-pressed", String(o === b));
      pollDocker();
    });
  }
  document.addEventListener("keydown", (e) => {
    if (e.metaKey || e.ctrlKey || e.altKey || e.target.closest("input, textarea, dialog")) return;
    if (e.key === "c") runCheck();
    else if (e.key === "h") showTab("hint");
  });
  window.addEventListener("hashchange", route);
  window.addEventListener("focus", () => loadCourse().then(() => state.exercise && renderHead()).catch(() => {}));
  setInterval(() => { if (!document.hidden) pollDocker(); }, POLL_DOCKER_MS);
  setInterval(() => { if (!document.hidden && state.tab === "files") loadFiles().catch(() => {}); }, POLL_FILES_MS);
}

(async () => {
  wire();
  try {
    await loadCourse();
    route();
  } catch (err) {
    $("ex-title").textContent = "Couldn't load the exercises";
    $("panel-prompt").textContent = err.message;
  }
})();
