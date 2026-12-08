"use strict";

// Dockerlings web UI. Plain JS, no build step: the Go binary embeds this file.
//
// Layout: a top bar (exercise switcher, progress, actions) over a one-line
// check status; the exercise on the left, the learner's Docker on the right.
// Under 60rem it is one column and Docker folds into a line.
//
// URL state: #<exercise>[/files|/hint], and ?docker=all for the scope.

const POLL_DOCKER_MS = 2000;
const POLL_FILES_MS = 3000;
const narrow = window.matchMedia("(max-width: 60rem)");

const state = {
  course: null,       // /api/course
  id: null,           // selected exercise id
  exercise: null,     // /api/exercises/{id}
  tab: "prompt",
  scope: new URLSearchParams(location.search).get("docker") === "all" ? "all" : "exercise",
  running: null,      // id of the exercise being checked, if any
  checks: {},         // id -> { phase, steps, output, result, error } for this session
  detailsOpen: false,
  dockerKey: "",
  filesKey: "",
  files: null,        // the last /files listing
  editing: null,      // { path, version, original, isNew, conflict, saving, el } while a file is open
};

// ── Helpers ─────────────────────────────────────────────────

const $ = (id) => document.getElementById(id);

// h builds an element. Strings become text nodes, so nothing is parsed as
// HTML except the icon constants passed as {svg}.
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
    if (c == null || c === false || c === "") continue;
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
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
const tag = (kind, text, extra = "") => h("span", { class: `tag tag--${kind} ${extra}`.trim() }, text);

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

const I = {
  check: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.2 11.9 2.6 8.3l1.2-1.2 2.4 2.4 6-6 1.2 1.2z"/></svg>',
  cross: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="m4.1 3 3.9 3.9L11.9 3 13 4.1 9.1 8l3.9 3.9-1.1 1.1L8 9.1 4.1 13 3 11.9 6.9 8 3 4.1z"/></svg>',
};

const exIndex = (id) => state.course.exercises.findIndex((e) => e.id === id);
const exNumber = (id) => exIndex(id) + 1;
const exById = (id) => state.course.exercises.find((e) => e.id === id);

// ── Course, bar and switcher ────────────────────────────────

async function loadCourse() {
  state.course = await api("/api/course");
  const { done, total } = state.course;
  $("progress").textContent = `${done} of ${total} done`;
}

function renderSwitch() {
  const ex = exById(state.id);
  $("switch-n").textContent = exNumber(state.id);
  $("switch-title").textContent = ex.title;
}

let pickerActive = 0;
let pickerItems = [];

function openPicker() {
  const picker = $("picker");
  picker.hidden = false;
  // Line the list up under the switch, inside the bar.
  const bar = $("switch").closest(".bar");
  const left = Math.min($("switch").offsetLeft, bar.clientWidth - picker.offsetWidth - 16);
  picker.style.left = `${Math.max(16, left)}px`;
  $("switch").setAttribute("aria-expanded", "true");
  $("picker-filter").value = "";
  renderPicker(true);
  $("picker-filter").focus();
}

function closePicker(focusSwitch) {
  if ($("picker").hidden) return;
  $("picker").hidden = true;
  $("switch").setAttribute("aria-expanded", "false");
  if (focusSwitch) $("switch").focus();
}

function renderPicker(reset) {
  const q = $("picker-filter").value.trim().toLowerCase();
  pickerItems = state.course.exercises.filter((ex, i) =>
    !q || ex.title.toLowerCase().includes(q) || ex.id.includes(q) || String(i + 1) === q);
  if (reset) pickerActive = Math.max(0, pickerItems.findIndex((e) => e.id === state.id));
  pickerActive = Math.min(pickerActive, Math.max(0, pickerItems.length - 1));

  const list = $("picker-list");
  if (!pickerItems.length) {
    list.replaceChildren(h("li", { class: "picker-empty", role: "presentation" }, "No exercise matches."));
    $("picker-filter").removeAttribute("aria-activedescendant");
    return;
  }
  list.replaceChildren(...pickerItems.map((ex, i) => {
    const st = ex.state === "done" ? "Done" : ex.id === state.course.current ? "Up next" : ex.state === "locked" ? "Locked" : "";
    return h("li", {
      id: `opt-${ex.id}`, role: "option", class: `${ex.state}${i === pickerActive ? " active" : ""}`,
      "aria-selected": String(ex.id === state.id),
      onclick: () => { closePicker(false); location.hash = ex.id; },
    }, h("span", { class: "n" }, exNumber(ex.id)), h("span", {}, ex.title), h("span", { class: "st" }, st));
  }));
  const active = pickerItems[pickerActive];
  $("picker-filter").setAttribute("aria-activedescendant", `opt-${active.id}`);
  $(`opt-${active.id}`).scrollIntoView({ block: "nearest" });
}

function pickerKey(e) {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    const step = e.key === "ArrowDown" ? 1 : -1;
    pickerActive = (pickerActive + step + pickerItems.length) % Math.max(1, pickerItems.length);
    renderPicker(false);
  } else if (e.key === "Enter") {
    e.preventDefault();
    const ex = pickerItems[pickerActive];
    if (ex) { closePicker(false); location.hash = ex.id; }
  } else if (e.key === "Escape") {
    e.preventDefault();
    closePicker(true);
  }
}

// ── Exercise ────────────────────────────────────────────────

async function select(id, tab) {
  if (!exById(id)) id = state.course.current || state.course.exercises[0].id;
  if (state.exercise && id !== state.exercise.id && !leaveEditor()) {
    writeURL(); // stay, and put the address back
    return;
  }
  // Load unless this exercise is already the one shown. Comparing with
  // state.id is not enough: it changes before the fetch, which can fail.
  if (state.exercise?.id !== id) {
    state.id = id;
    state.dockerKey = "";
    state.filesKey = "";
    // Loading, not the last exercise's containers, until the poll answers.
    $("docker-sum").textContent = "";
    $("docker-body").replaceChildren(h("div", { class: "skel", "aria-label": "Loading your containers" }, h("i"), h("i"), h("i")));
    state.detailsOpen = false;
    renderSwitch();
    renderBusy();
    const ex = await api(`/api/exercises/${id}`);
    if (state.id !== id) return; // another selection won
    state.exercise = ex;
    $("dir-text").textContent = ex.dir;
    $("title").textContent = ex.title;
    $("panel-prompt").innerHTML = ex.prompt_html; // the repo's own markdown, raw HTML escaped by the server
    $("panel-hint").replaceChildren();
    document.title = `${exNumber(id)}. ${ex.title}, Dockerlings`;
    pollDocker();
  }
  showTab(tab || "prompt");
  renderStatus();
}

function showTab(tab) {
  state.tab = tab;
  for (const b of document.querySelectorAll(".tab")) b.setAttribute("aria-selected", String(b.dataset.tab === tab));
  for (const t of ["prompt", "files", "hint"]) $(`panel-${t}`).hidden = t !== tab;
  writeURL();
  if (tab === "hint") loadHint().catch((err) => toast(err.message));
  if (tab === "files") loadFiles().catch((err) => toast(err.message));
}

function writeURL() {
  const hash = `#${state.id}${state.tab === "prompt" ? "" : "/" + state.tab}`;
  const search = state.scope === "all" ? "?docker=all" : "";
  history.replaceState(null, "", `${location.pathname}${search}${hash}`);
}

async function loadHint() {
  if ($("panel-hint").childElementCount) return;
  const id = state.id;
  const { hint_html } = await api(`/api/exercises/${id}/hint`);
  if (id === state.id) $("panel-hint").innerHTML = hint_html;
}

async function loadFiles() {
  const id = state.id;
  const data = await api(`/api/exercises/${id}/files`);
  if (id !== state.id) return;
  state.files = data;
  const ed = state.editing;
  if (ed) {
    // Never redraw under the learner's typing; only say if the file moved on disk.
    const now = data.files.find((f) => f.path === ed.path);
    if (!ed.conflict && (ed.isNew ? !!now : !now || now.version !== ed.version)) showConflict();
    return;
  }
  const key = JSON.stringify(data);
  if (key === state.filesKey) return;
  state.filesKey = key;
  renderFiles(data);
}

function renderFiles(data) {
  const parts = [h("p", { class: "files-note" }, `What is in ${data.dir} right now. Edit it here or in your own editor; this follows along.`)];
  if (!data.files.length) parts.push(h("p", { class: "files-note" }, "This exercise starts with an empty directory."));
  for (const f of data.files) parts.push(fileBlock(f));
  if (data.creatable.length) {
    parts.push(h("div", { class: "create" }, "This exercise asks for ",
      data.creatable.map((name) => h("button", { class: "btn", type: "button", onclick: () => openEditor({ path: name, content: "", version: "" }, true) }, `Create ${name}`))));
  }
  $("panel-files").replaceChildren(...parts);
}

function fileBlock(f) {
  return h("div", { class: "file", "data-path": f.path },
    h("div", { class: "file-name" }, h("code", {}, f.path), f.lang && h("span", { class: "lang" }, f.lang),
      f.editable && h("button", { class: "btn btn--text btn--edit", type: "button", "aria-label": `Edit ${f.path}`, onclick: () => openEditor(f, false) }, "Edit")),
    f.note ? h("p", { class: "note" }, f.note) : h("pre", {}, h("code", {}, f.content || " ")));
}

// ── Editing a file ──────────────────────────────────────────

const saveKeys = /Mac|iPhone|iPad/.test(navigator.platform) ? "\u2318\u00a0S" : "Ctrl+S";
const isDirty = () => !!state.editing && state.editing.el.text.value !== state.editing.original;

// leaveEditor closes the editor before something replaces it, asking first if
// there are unsaved changes. It reports whether it is fine to go on.
function leaveEditor() {
  if (!state.editing) return true;
  if (isDirty() && !window.confirm(`Discard your changes to ${state.editing.path}?`)) return false;
  state.editing = null;
  state.filesKey = "";
  return true;
}

function openEditor(f, isNew) {
  if (!leaveEditor()) return;
  renderFiles(state.files); // a clean list, then the editor where the file is
  const panel = $("panel-files");
  let block = [...panel.querySelectorAll(".file")].find((b) => b.dataset.path === f.path);
  if (!block) { // a new file: put it above the create buttons
    block = h("div", { class: "file", "data-path": f.path },
      h("div", { class: "file-name" }, h("code", {}, f.path), h("span", { class: "lang" }, "new file")));
    panel.insertBefore(block, panel.querySelector(".create"));
  }
  block.querySelector(".btn--edit")?.remove();
  block.querySelector("pre, .note")?.remove();

  const lines = (f.content || "").split("\n").length;
  const text = h("textarea", {
    class: "editor-text", spellcheck: "false", autocapitalize: "off", autocomplete: "off",
    rows: String(Math.min(30, Math.max(6, lines + 2))), "aria-label": `Contents of ${f.path}`,
  });
  text.value = f.content || "";
  const save = h("button", { class: "btn", type: "button", onclick: saveEditor }, "Save ", h("kbd", {}, saveKeys));
  const cancel = h("button", { class: "btn btn--text", type: "button", onclick: () => { if (leaveEditor()) loadFiles().catch(() => {}); } }, "Cancel");
  const note = h("p", { class: "editor-note", role: "status" });
  block.append(h("div", { class: "editor" }, text, h("div", { class: "editor-bar" }, save, cancel, note)));
  text.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      saveEditor();
    } else if (e.key === "Escape") {
      e.preventDefault();
      if (leaveEditor()) loadFiles().catch(() => {});
    }
  });

  // original is what the box holds, not f.content: a text box turns CRLF into
  // LF, so a Windows file would otherwise look edited as soon as it opens.
  state.editing = { path: f.path, version: f.version || "", original: text.value, isNew, conflict: false, saving: false, el: { text, save, note } };
  text.focus();
}

function showConflict() {
  const ed = state.editing;
  ed.conflict = true;
  ed.el.note.className = "editor-note warn";
  ed.el.note.replaceChildren(
    "This file changed on disk after you opened it, so Save won’t overwrite it. Copy your changes, then ",
    h("button", { class: "btn btn--text", type: "button", onclick: reloadEditor }, "reload it"), ".");
}

// reloadEditor reopens the file as it is on disk now, dropping the edits.
async function reloadEditor() {
  const path = state.editing.path;
  state.editing = null;
  state.filesKey = "";
  await loadFiles();
  const f = state.files.files.find((x) => x.path === path);
  if (f && f.editable) openEditor(f, false);
}

async function saveEditor() {
  const ed = state.editing;
  if (!ed || ed.saving) return;
  const id = state.id;
  ed.saving = true;
  ed.el.save.disabled = true;
  ed.el.note.className = "editor-note";
  ed.el.note.textContent = "Saving…";
  try {
    const res = await fetch(`/api/exercises/${id}/files`, {
      method: "POST",
      headers: { "X-Dockerlings": "1", "Content-Type": "application/json" },
      body: JSON.stringify({ path: ed.path, content: ed.el.text.value, version: ed.version }),
    });
    const out = await res.json().catch(() => ({}));
    if (res.status === 409) {
      ed.saving = false;
      ed.el.save.disabled = false;
      showConflict();
      return;
    }
    if (!res.ok) throw new Error(out.error || res.statusText);
    state.editing = null;
    state.filesKey = "";
    await loadFiles();
    toast(`Saved ${ed.path}. Press c to check it.`);
  } catch (err) {
    ed.saving = false;
    ed.el.save.disabled = false;
    ed.el.note.className = "editor-note warn";
    ed.el.note.textContent = `Not saved: ${err.message}`;
  }
}

// ── The status line ─────────────────────────────────────────

function renderBusy() {
  const btn = $("btn-check");
  const ex = state.exercise;
  const locked = ex && ex.id === state.id && ex.state === "locked";
  btn.disabled = !!state.running || locked;
  btn.setAttribute("aria-busy", String(state.running === state.id));
  btn.title = locked ? `Finish ${ex.depends_on} first` : state.running ? "A check is running" : "Check your solution (c)";
}

function renderStatus() {
  renderBusy();
  const ex = state.exercise;
  if (!ex || ex.id !== state.id) return;
  const c = state.checks[ex.id];
  const status = $("status");
  const lead = $("status-lead");
  const msg = $("status-msg");
  const details = $("status-details");
  const go = $("status-go");
  let leadNode = null;
  let parts = [];
  let goTo = null;
  let goLabel = "";

  status.classList.toggle("failed", !!c && (c.phase === "failed" || c.phase === "error"));
  if (c && c.phase === "running") {
    leadNode = h("span", { class: "spin keep-motion", "aria-hidden": "true" });
    const infos = c.steps.filter((s) => s.type === "info");
    const current = infos[infos.length - 1];
    parts = [infos.length ? `Checking, step ${infos.length}: ` : "Checking ", current && h("span", { class: "quiet" }, current.message)];
  } else if (c && c.phase === "failed") {
    leadNode = tag("out", "Not yet", "tag--loud");
    parts = [`${c.result.failure.message} `, c.result.failure.hint && h("span", { class: "quiet" }, c.result.failure.hint)];
  } else if (c && c.phase === "error") {
    leadNode = tag("out", "Couldn’t run", "tag--loud");
    parts = [`${c.error} `, h("span", { class: "quiet" }, "This is the check itself, not your solution.")];
  } else if (c && c.phase === "passed") {
    leadNode = tag("in", "Passed");
    const next = c.result.next;
    if (next) {
      parts = [`${ex.id} is done. Next is ${c.result.next_title}.`];
      goTo = next;
      goLabel = `Go to ${exNumber(next)}`;
    } else {
      parts = ["That was the last exercise. Well done."];
    }
  } else if (state.running) {
    // Another exercise is being checked, so c does nothing here yet.
    const other = exById(state.running);
    leadNode = h("span", { class: "spin keep-motion", "aria-hidden": "true" });
    parts = [`Checking ${other.title}. `, h("span", { class: "quiet" }, "One check runs at a time.")];
    goTo = other.id;
    goLabel = `Go to ${exNumber(other.id)}`;
  } else if (ex.state === "locked") {
    leadNode = tag("out", "Locked");
    parts = [`Finish ${exById(ex.depends_on).title} first.`];
    goTo = ex.depends_on;
    goLabel = `Go to ${exNumber(ex.depends_on)}`;
  } else if (ex.state === "done") {
    leadNode = tag("in", "Done");
    parts = ["Check it again any time."];
  } else {
    parts = ["Not checked yet. Press ", h("kbd", {}, "c"), " when you are ready."];
  }

  lead.replaceChildren(...(leadNode ? [leadNode] : []));
  msg.replaceChildren(...parts.filter(Boolean));
  details.hidden = !c;
  details.setAttribute("aria-expanded", String(state.detailsOpen && !!c));
  details.textContent = state.detailsOpen ? "Hide details" : "Details";
  go.hidden = !goTo;
  go.textContent = goLabel;
  go.onclick = goTo ? () => { location.hash = goTo; } : null;
  renderDetails();
}

function renderDetails() {
  const c = state.checks[state.id];
  const panel = $("details");
  panel.hidden = !(c && state.detailsOpen);
  if (panel.hidden) return;

  let n = 0;
  const steps = c.steps.map((s, i) => {
    const last = i === c.steps.length - 1;
    if (s.type === "info") {
      n++;
      // The step that was running when the check failed is the one that broke.
      const failedHere = c.phase !== "running" && c.phase !== "passed" && last;
      const running = c.phase === "running" && last;
      return h("li", { class: failedHere ? "failed" : running ? "running" : "" },
        h("span", { class: "mk", svg: failedHere ? I.cross : null }, failedHere ? null : String(n)), h("span", {}, s.message));
    }
    if (s.type === "fail") return h("li", { class: "fail" }, h("span", { class: "mk", svg: I.cross }), h("span", {}, s.message));
    return h("li", { class: "pass" }, h("span", { class: "mk", svg: I.check }), h("span", {}, s.message));
  });
  $("steps").replaceChildren(...steps);
  $("details-actions").hidden = !(c.phase === "failed" || c.phase === "error");
  setOutput(c.output);
}

// setOutput shows the check output and keeps following new lines while the
// reader is at the bottom. It measures before writing: after, the content has
// grown and the reader no longer looks to be at the bottom.
function setOutput(text) {
  const pre = $("output");
  const atBottom = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
  pre.textContent = stripAnsi(text);
  if (atBottom) pre.scrollTop = pre.scrollHeight;
}

// ── Check ───────────────────────────────────────────────────

async function runCheck() {
  const ex = state.exercise;
  // ex.id !== state.id: another exercise is still loading, and the switcher
  // already names it; checking ex would check the wrong one.
  if (state.running || !ex || ex.id !== state.id || ex.state === "locked") return;
  if (isDirty()) {
    toast(`Save ${state.editing.path} first: the check reads the files on disk.`);
    return;
  }
  const id = ex.id;
  const c = { phase: "running", steps: [], output: "", result: null, error: "" };
  state.checks[id] = c;
  state.running = id;
  renderStatus();

  const update = () => { if (state.id === id) renderStatus(); };
  let outputQueued = false;
  try {
    const res = await fetch(`/api/exercises/${id}/check`, { method: "POST", headers: { "X-Dockerlings": "1" } });
    if (!res.ok) {
      let msg = res.statusText;
      try { msg = (await res.json()).error || msg; } catch { /* not JSON */ }
      throw new Error(msg);
    }
    await readEvents(res.body, (event, data) => {
      if (event === "output") {
        c.output += data.text;
        // Coalesce output into one repaint a frame: docker build is chatty.
        if (!outputQueued && state.detailsOpen && state.id === id) {
          outputQueued = true;
          requestAnimationFrame(() => {
            outputQueued = false;
            setOutput(c.output);
          });
        }
      } else if (event === "event") {
        c.steps.push(data);
        update();
      } else if (event === "result") {
        c.result = data;
      } else if (event === "error") {
        throw new Error(data.error);
      }
    });
    if (!c.result) throw new Error("The connection closed before the check finished.");
    c.phase = c.result.passed ? "passed" : "failed";
    // A command broke without the checker explaining it: the output says why.
    if (!c.result.passed && c.result.failure.message.startsWith("The check stopped") && state.id === id) state.detailsOpen = true;
  } catch (err) {
    c.phase = "error";
    c.error = err.message;
  } finally {
    state.running = null;
    await loadCourse().catch(() => {});
    // Refresh whichever exercise is shown: a pass unlocks the next one.
    if (state.exercise) state.exercise.state = exById(state.exercise.id).state;
    renderStatus();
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
      let event = "message";
      let data = "";
      for (const line of block.split("\n")) {
        if (line.startsWith("event: ")) event = line.slice(7);
        else if (line.startsWith("data: ")) data += line.slice(6);
      }
      onEvent(event, JSON.parse(data));
    }
  }
}

// ── Assistant ───────────────────────────────────────────────

async function askAssistant() {
  if (!state.id) return;
  try {
    const { text } = await api(`/api/exercises/${state.id}/assistant`);
    await copy(text, "Copied. Paste it into Claude Code, Codex or any chat assistant.");
  } catch (err) {
    toast(`Couldn’t build the message: ${err.message}`);
  }
}

// ── Your Docker ─────────────────────────────────────────────

let dockerInflight = false;
let dockerAgain = false; // a poll was asked for while one was in flight
async function pollDocker() {
  if (!state.id) return;
  if (dockerInflight) {
    dockerAgain = true; // its answer may be for the exercise we just left
    return;
  }
  dockerInflight = true;
  const id = state.id;
  try {
    const snap = await api(`/api/docker?exercise=${encodeURIComponent(id)}`);
    if (id !== state.id) return;
    // Re-render on a change only (a re-render resets hover and selection),
    // and every 30s so "Up 3m" stays true.
    const key = `${id} ${state.scope} ${Math.floor(Date.now() / 30000)} ${JSON.stringify(snap)}`;
    if (key === state.dockerKey) return;
    state.dockerKey = key;
    renderDocker(snap);
  } catch (err) {
    // Docker errors come inside a normal answer (snap.error); this is the
    // dockerlings server itself not answering.
    state.dockerKey = ""; // redraw as soon as it answers again
    $("docker-sum").textContent = "";
    $("docker-body").replaceChildren(h("div", { class: "unreach" },
      h("b", {}, "dockerlings serve isn’t answering."),
      h("p", {}, "Is it still running in your terminal? This updates by itself once it is."),
      h("code", {}, err.message)));
  } finally {
    dockerInflight = false;
    if (dockerAgain) {
      dockerAgain = false;
      pollDocker();
    }
  }
}

function renderDocker(snap) {
  const body = $("docker-body");
  const sum = $("docker-sum");
  if (snap.error) {
    sum.textContent = "not answering";
    body.replaceChildren(h("div", { class: "unreach" },
      h("b", {}, "Docker isn’t answering."),
      h("p", {}, "Start Docker Desktop or the Docker service. This updates by itself."),
      h("code", {}, snap.error)));
    return;
  }

  const all = state.scope === "all";
  const containers = snap.containers.filter((c) => all || c.relevant);
  const usedNets = new Set(containers.flatMap((c) => c.networks));
  const mounted = new Set(containers.flatMap((c) => c.mounts.filter((m) => m.type === "volume").map((m) => m.name)));
  const networks = snap.networks.filter((n) => usedNets.has(n.name) || (all ? !n.builtin : n.relevant));
  const volumes = snap.volumes.filter((v) => mounted.has(v.name) || (!v.anonymous && (all || v.relevant)));
  const others = snap.containers.length - containers.length;

  const customNets = networks.filter((n) => !n.builtin).length;
  sum.textContent = [plural(containers.length, "container"), customNets && plural(customNets, "network"), volumes.length && plural(volumes.length, "volume")].filter(Boolean).join(", ");

  if (!all && !containers.length && !networks.length && !volumes.length) {
    body.replaceChildren(h("div", { class: "empty" },
      h("b", {}, `Nothing from ${state.id} exists yet.`),
      h("p", {}, "The containers, networks and volumes this exercise uses appear here as you create them."),
      others ? h("p", {}, `${plural(others, "other container")} on this machine are under Everything.`) : null));
    return;
  }

  // Each container sits under one network: its first custom one, else the
  // first it has. The others are named on its row.
  const rank = (n) => (n.relevant ? 0 : 1) + (n.builtin ? 2 : 0);
  const order = [...networks].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  const groups = new Map(order.map((n) => [n.name, []]));
  const loose = [];
  for (const c of containers) {
    const home = order.find((n) => c.networks.includes(n.name));
    (home ? groups.get(home.name) : loose).push(c);
  }

  const rows = [];
  for (const n of order) {
    const label = n.name === "bridge" ? "the default bridge" : n.name;
    rows.push(h("tr", { class: "group" }, h("td", { colspan: "3" }, "network ", h("b", {}, label))));
    const list = groups.get(n.name);
    if (!list.length) rows.push(h("tr", { class: "none" }, h("td", { colspan: "3" }, "No containers attached yet.")));
    for (const c of list) rows.push(containerRow(c, n.name, all));
  }
  if (loose.length) {
    rows.push(h("tr", { class: "group" }, h("td", { colspan: "3" }, "no network")));
    for (const c of loose) rows.push(containerRow(c, null, all));
  }

  const parts = [];
  if (rows.length) {
    parts.push(h("table", { class: "dt" },
      h("thead", {}, h("tr", {}, h("th", { scope: "col" }, "Container"), h("th", { scope: "col" }, "State"), h("th", { scope: "col" }, "Ports"))),
      h("tbody", {}, rows)));
  }
  if (volumes.length) {
    parts.push(h("table", { class: "dt" },
      h("thead", {}, h("tr", {}, h("th", { scope: "col" }, "Volume"), h("th", { scope: "col" }, "Used by"))),
      h("tbody", {}, volumes.map((v) => {
        const users = containers.filter((c) => c.mounts.some((m) => m.name === v.name)).map((c) => c.name);
        return h("tr", {},
          h("td", { class: "name" }, v.anonymous ? `${v.name.slice(0, 12)}…` : v.name,
            v.relevant && all && h("span", { class: "mine-mark" }, " (this exercise)"),
            v.anonymous && h("span", { class: "sub" }, "anonymous")),
          h("td", {}, users.length ? users.join(", ") : "No container yet"));
      }))));
  }
  if (!all && others) parts.push(h("p", { class: "docker-foot" }, `${plural(others, "more container")} on this machine under Everything.`));
  body.replaceChildren(...parts);
}

function containerRow(c, inNet, all) {
  let st;
  if (c.state === "running") st = tag("in", `Up ${ago(c.started_at)}`);
  else if (c.state === "exited") st = tag("out", `Exited ${c.exit_code}`, c.exit_code ? "tag--loud" : "");
  else st = tag("neutral", c.state.charAt(0).toUpperCase() + c.state.slice(1));
  if (c.state === "exited" && c.finished_at) st.title = `Exited ${ago(c.finished_at)} ago with code ${c.exit_code}`;

  const ports = [];
  for (const p of c.ports) {
    const local = ["", "0.0.0.0", "::", "127.0.0.1", "::1"].includes(p.host_ip) && p.proto === "tcp" && c.state === "running";
    const addr = `localhost:${p.host_port}`;
    ports.push(h("span", { class: "port" },
      local ? h("a", { href: `http://${addr}`, target: "_blank", rel: "noopener" }, addr) : addr,
      h("span", { class: "sub" }, `to ${p.container_port}${p.proto === "tcp" ? "" : "/" + p.proto}`)));
  }
  for (const e of c.exposed) ports.push(h("span", { class: "sub", title: "EXPOSE in the image, no -p when it ran" }, `${e.replace("/tcp", "")} not published`));

  const notes = [];
  notes.push(c.image);
  if (c.health) notes.push(c.health);
  for (const m of c.mounts) {
    const ro = m.rw ? "" : ", read-only";
    if (m.type === "volume") notes.push(`volume ${m.name.length > 24 ? m.name.slice(0, 12) + "…" : m.name} at ${m.destination}${ro}`);
    else if (m.type === "bind") notes.push(`folder ${shortPath(m.source)} at ${m.destination}${ro}`);
    else notes.push(`${m.type} at ${m.destination}`);
  }
  const also = c.networks.filter((n) => n !== inNet);
  if (also.length) notes.push(`also on ${also.join(", ")}`);
  if (c.project) notes.push(`compose ${c.project}, service ${c.service}`);

  return h("tr", {},
    h("td", { class: "name" }, c.name, c.relevant && all && h("span", { class: "mine-mark" }, " (this exercise)"),
      notes.map((n) => h("span", { class: "sub" }, n))),
    h("td", {}, st),
    h("td", {}, ports.length ? ports : h("span", { class: "sub" }, "none")));
}

function shortPath(p) {
  const parts = p.split(/[\\/]/).filter(Boolean);
  return parts.length > 2 ? `…/${parts.slice(-2).join("/")}` : p;
}

function setScope(scope) {
  state.scope = scope;
  for (const b of document.querySelectorAll(".scope button")) b.setAttribute("aria-pressed", String(b.dataset.scope === scope));
  writeURL();
  state.dockerKey = "";
  pollDocker();
}

// ── Wiring ──────────────────────────────────────────────────

function route() {
  // Exercise ids are plain ASCII, so the hash needs no decoding (and a stray
  // % would make decodeURIComponent throw).
  const [id, tab] = location.hash.slice(1).split("/");
  select(id, ["files", "hint"].includes(tab) ? tab : "prompt").catch((err) => toast(err.message));
}

function step(delta) {
  const i = exIndex(state.id) + delta;
  if (i >= 0 && i < state.course.exercises.length) location.hash = state.course.exercises[i].id;
}

// The sticky header's height feeds the Docker pane's offset and scroll padding.
function trackHeader() {
  const set = () => document.documentElement.style.setProperty("--top-h", `${$("top").offsetHeight}px`);
  new ResizeObserver(set).observe($("top"));
  set();
}

// Wide: Docker is always open. Narrow: it folds into its summary line.
function fitDocker() {
  $("docker-fold").open = !narrow.matches;
}

function wire() {
  $("btn-check").addEventListener("click", runCheck);
  $("btn-assistant").addEventListener("click", askAssistant);
  $("btn-assistant-2").addEventListener("click", askAssistant);
  $("btn-show-hint").addEventListener("click", () => { showTab("hint"); $("panel-hint").scrollIntoView({ block: "start" }); });
  $("status-details").addEventListener("click", () => { state.detailsOpen = !state.detailsOpen; renderStatus(); });
  $("dir").addEventListener("click", () => copy(`cd ${state.exercise.dir}`, `Copied: cd ${state.exercise.dir}`));
  for (const b of document.querySelectorAll(".tab")) b.addEventListener("click", () => showTab(b.dataset.tab));
  for (const b of document.querySelectorAll(".scope button")) b.addEventListener("click", () => setScope(b.dataset.scope));

  $("switch").addEventListener("click", () => ($("picker").hidden ? openPicker() : closePicker(true)));
  $("picker-filter").addEventListener("input", () => { pickerActive = 0; renderPicker(false); });
  $("picker-filter").addEventListener("keydown", pickerKey);
  document.addEventListener("pointerdown", (e) => { if (!e.target.closest(".switcher")) closePicker(false); });

  $("docker-fold").querySelector("summary").addEventListener("click", (e) => { if (!narrow.matches) e.preventDefault(); });
  narrow.addEventListener("change", fitDocker);

  document.addEventListener("keydown", (e) => {
    if (e.metaKey || e.ctrlKey || e.altKey || e.target.closest("input, textarea, dialog, [contenteditable]")) return;
    if (!state.course) return;
    if (e.key === "c") runCheck();
    else if (e.key === "h") showTab(state.tab === "hint" ? "prompt" : "hint");
    else if (e.key === "j") step(1);
    else if (e.key === "k") step(-1);
    else if (e.key === "/") { e.preventDefault(); openPicker(); }
    else if (e.key === "Escape") closePicker(true);
  });
  window.addEventListener("hashchange", route);
  window.addEventListener("beforeunload", (e) => { if (isDirty()) e.preventDefault(); });
  window.addEventListener("focus", () => loadCourse().then(() => {
    if (state.exercise && !state.running) { state.exercise.state = exById(state.exercise.id).state; renderStatus(); }
  }).catch(() => {}));
  setInterval(() => { if (!document.hidden) pollDocker(); }, POLL_DOCKER_MS);
  setInterval(() => { if (!document.hidden && state.tab === "files") loadFiles().catch(() => {}); }, POLL_FILES_MS);
}

(async () => {
  wire();
  trackHeader();
  fitDocker();
  for (const b of document.querySelectorAll(".scope button")) b.setAttribute("aria-pressed", String(b.dataset.scope === state.scope));
  try {
    await loadCourse();
    route();
  } catch (err) {
    $("title").textContent = "Couldn’t load the exercises";
    $("panel-prompt").textContent = `${err.message}. Is dockerlings serve still running?`;
  }
})();
