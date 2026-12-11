"use strict";
// Invariant · Live. Everything drawn here comes from /api/state.json and
// /api/graph/<model>.json, which the server reads from GitHub, CI's
// receipts and TLC, and /api/live.json, which it reads from the watcher's
// work directory. Nothing is typed by hand.
(() => {
  // The page's own version, from its script's URL. Graph URLs carry it, so
  // a new dashboard never draws a graph the browser kept from an old one.
  const VERSION = new URL(document.currentScript?.src || location.href).searchParams.get("v") || "";
  const $ = (s, el = document) => el.querySelector(s);
  const REDUCED = matchMedia("(prefers-reduced-motion: reduce)").matches;
  // SMIL takes no notice of that preference, so the header's mark is stilled
  // by hand.
  if (REDUCED) document.querySelectorAll(".brand svg animate, .brand svg animateTransform").forEach((a) => a.remove());
  const nf = new Intl.NumberFormat("en-US");

  // The canvas can't read CSS variables, so the theme's colors are read
  // from them whenever the theme changes.
  const V = {};
  const EDGE_HUES = {
    dark: ["111,168,255", "150,140,255", "230,237,243", "120,200,235", "190,160,255", "160,190,220", "250,210,160"],
    light: ["47,111,235", "111,76,210", "14,17,22", "20,130,170", "140,90,200", "70,90,120", "190,120,40"],
  };
  function readTheme() {
    const cs = getComputedStyle(document.documentElement);
    for (const k of ["ink", "accent", "bug", "glow"]) V[k] = cs.getPropertyValue(`--${k}-rgb`).trim();
    V.light = document.documentElement.dataset.theme === "light";
    V.edges = V.light ? EDGE_HUES.light : EDGE_HUES.dark;
  }
  readTheme();
  const rgba = (k, a) => `rgba(${V[k]},${a})`;

  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
  const langName = { go: "Go", typescript: "TypeScript", python: "Python" };
  // An issue in Invariant's own repository is #5; one elsewhere is
  // copythis-ad#1.
  const short = (repo) => (repo || "").split("/").pop();
  const ref = (repo, n) => (repo && state && repo !== state.repo ? short(repo) : "") + "#" + n;
  // amendsRef names what an amendment replaces: the issue that ratified it,
  // or a decision, such as D-0027, for a project ratified by hand.
  const amendsRef = (repo, amends) => (/^#\d+$/.test(String(amends)) ? ref(repo, Number(String(amends).slice(1))) : String(amends));
  const issueKey = (is) => `${is.repo || ""}#${is.number}`;

  // ---------- time ----------
  const T = (ts) => (ts ? new Date(ts).getTime() : 0);
  function ago(ts) {
    const s = Math.max(0, (Date.now() - T(ts)) / 1000);
    if (s < 10) return "just now";
    if (s < 60) return `${Math.floor(s)}s ago`;
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    const d = Math.floor(s / 86400);
    return d === 1 ? "yesterday" : `${d} days ago`;
  }
  function dur(sec) {
    sec = Math.max(0, Math.round(sec));
    if (sec < 60) return `${sec}s`;
    const m = Math.floor(sec / 60), s = sec % 60;
    if (m < 60) return s ? `${m}m ${s}s` : `${m}m`;
    const h = Math.floor(m / 60), mm = m % 60;
    if (h < 48) return mm ? `${h}h ${mm}m` : `${h}h`;
    const d = Math.floor(h / 24), hh = h % 24;
    return hh ? `${d}d ${hh}h` : `${d}d`;
  }
  // How far round something with this period is, in degrees, by the page's
  // own clock. A graphic drawn again starts from there, so it carries on
  // from where it was in place of jumping back to its start (#845).
  const turned = (seconds) => (((performance.now() / 1000) % seconds) / seconds) * 360;
  const stamp = (ts) => new Date(ts).toLocaleString([], { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
  const clockOf = (ts) => new Date(ts).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  // fillTimes writes every relative time under root.
  function fillTimes(root = document) {
    root.querySelectorAll("[data-ago]").forEach((el) => (el.textContent = ago(el.dataset.ago)));
    root.querySelectorAll("[data-since]").forEach((el) => (el.textContent = dur((Date.now() - T(el.dataset.since)) / 1000)));
  }
  function tick() {
    fillTimes();
    if (state) {
      const u = $("#updated");
      // A read that failed says so until one succeeds.
      if (!u.classList.contains("lost")) {
        u.textContent = `updated ${ago(state.generatedAt)}` + (state.stale?.length ? " · some sources stale" : "");
        u.title = u.textContent;
      }
      u.classList.toggle("stale", !!state.stale?.length);
    }
    liveTick();
  }

  // ---------- nothing animates out of sight ----------
  // The page's graphics animate all the time, and most of the page is out
  // of sight at any moment. A section that's scrolled away rests: its SVG
  // animations pause and its CSS animations stop, and they carry on from
  // where they were when it comes back (#855). Idle, the page cost a fifth
  // of the main thread wherever it was scrolled to.
  const resting = new Set();
  function rest(el, away) {
    el.classList.toggle("resting", away);
    if (away) resting.add(el); else resting.delete(el);
    for (const svg of el.querySelectorAll("svg")) {
      if (away) svg.pauseAnimations?.(); else svg.unpauseAnimations?.();
    }
  }
  // What's drawn again in a resting section rests too.
  function restAgain() {
    for (const el of resting) {
      for (const svg of el.querySelectorAll("svg")) if (svg.animationsPaused && !svg.animationsPaused()) svg.pauseAnimations();
    }
  }
  if ("IntersectionObserver" in window) {
    const sight = new IntersectionObserver((entries) => { for (const e of entries) rest(e.target, !e.isIntersecting); }, { rootMargin: "160px 0px" });
    for (const el of document.querySelectorAll("main > section")) sight.observe(el);
  }

  // ---------- the loop ----------
  let state = null;
  const seen = {};
  function changed(key, value) {
    const js = JSON.stringify(value);
    if (seen[key] === js) return false;
    seen[key] = js;
    return true;
  }
  // /act reads the snapshot again as soon as GitHub takes a post (#175), and
  // the newest read is the one drawn, and the one that reads again later.
  // The snapshot changes once per refresh and is read several times in
  // between, so a read names the snapshot it has, and the server answers 304
  // with no body when that's still the one (#854).
  let reads = 0, again = 0, stateTag = "";
  let liveAnswered = () => {};
  const liveFirst = new Promise((resolve) => { liveAnswered = resolve; });
  async function load() {
    const read = ++reads;
    clearTimeout(again);
    let wait = 15000;
    try {
      const r = await fetch("/api/state.json", { cache: "no-store", headers: stateTag ? { "If-None-Match": stateTag } : {} });
      if (r.status === 503) wait = 3000;
      else if (r.status === 304) {
        // Nothing changed, so nothing is drawn again.
        if (read === reads) $("#updated").classList.remove("lost");
      } else if (!r.ok) throw new Error(`HTTP ${r.status}`);
      else {
        const s = await r.json();
        // The first draw waits for the running steps too, a moment at most,
        // so their cards don't arrive later and push the page down (#855).
        if (!state) await Promise.race([liveFirst, new Promise((resolve) => setTimeout(resolve, 1500))]);
        if (read !== reads) return;
        state = s;
        stateTag = r.headers.get("ETag") || "";
        $("#updated").classList.remove("lost");
        if (ACT) untaken.refresh();
        render(state);
      }
    } catch (e) {
      const u = $("#updated");
      u.classList.add("lost");
      u.textContent = u.title = "can't reach the server; retrying";
    }
    // A hidden page reads nothing until it's shown again.
    if (read === reads && !document.hidden) again = setTimeout(load, wait);
  }

  function render(s) {
    // The first draw shows what waited for it (#867).
    document.querySelector("main").classList.remove("opening");
    settleScope(s);
    renderTop(s);
    if (changed("scope", [scope, s.totals, (s.repos || []).map((r) => [r.name, r.totals, r.factory.running]), s.issues.filter((i) => i.open).map((i) => i.repo)])) renderScope(s);
    if (changed("inbox", [scope, s.issues.filter((i) => i.open).map((i) => [i.repo, i.number, i.title, i.waiting, i.acted]), [...acts]])) renderInbox(s);
    if (ACT && changed("untaken", [scope, state?.repo])) untaken.paint();
    // The fleet is keyed on what it draws, never on a watcher's heartbeat or
    // lease, which change every minute (#845).
    if (changed("fleet", [scope, (s.repos || []).map((r) => [r.name, r.short, r.totals, r.factory?.running, r.factory?.doing, r.factory?.steps, r.factory?.waiting, r.factory?.slotWaits, r.gate?.status]), s.projects.map((p) => [p.repo, p.dir, p.name, p.states, p.passed, p.receiptMissing, p.language, p.model]), s.issues.map((i) => [i.repo, i.number, i.stage, i.open, i.project, i.title, i.waiting?.kind, i.waiting?.failure, i.byHand, i.plan, i.doing, i.waits])])) renderFleet(s);
    // The headline counts what needs a person, which a post from /act
    // changes at once without changing anything else it draws (#175).
    if (changed("now", [scope, s.now, s.nowBy, s.factory, s.main, s.receipts?.id, s.repos, s.issues.filter((i) => i.open && i.waiting).map((i) => [i.repo, i.number])])) renderNow(s);
    if (changed("orbit", [scope, s.issues.map((i) => [i.repo, i.number, i.stage, i.open, i.title, i.waiting?.kind, i.waiting?.failure, i.byHand, i.plan]), s.factory.running, s.totals.merged])) orbit.update(s);
    if (changed("assurance", [scope, (s.repos || []).map((r) => [r.name, r.short, r.totals])])) renderAssurance(s);
    if (changed("numbers", [scope, tilesOf(s)])) renderNumbers(s);
    if (changed("models", [scope, s.projects.map((p) => [p.repo, p.model, p.graph, p.states, p.receiptMissing])])) renderTabs(s);
    if (changed("lanes", [scope, lanesAll, s.issues])) renderLanes(s.issues.filter((i) => inScope(i.repo)));
    if (changed("projects", [scope, pview, s.projects, (s.repos || []).map((r) => r.receipts?.sha)])) renderProjects(s);
    // The road and who builds what describe Invariant itself, so another
    // repository's view leaves them out (#773).
    const own = scope === "all" || scope === s.repo;
    $("#road").closest("section").hidden = !own;
    $("#who").closest("section").hidden = !own;
    if (changed("road", s.slices)) renderRoad(s.slices);
    if (changed("who", [s.who, s.decisions.status])) renderWho(s);
    const d = decisionsOf(s);
    if (changed("decisions", [scope, d])) renderDecisions(d, own ? "" : shortOf(s, scope));
    if (changed("dgraph", [scope, d.graph || null])) dgraph.update(d.graph, own ? "" : scope);
    if (changed("activity", [scope, s.activity])) renderActivity(s.activity.filter((e) => inScope(e.repo)));
    if (live) renderLive();
    tick();
    restAgain();
  }

  // ---------- top and now ----------
  function renderTop(s) {
    const f = $("#factory");
    f.classList.toggle("on", !!s.factory.running);
    // Written only when it changes: made again at every draw, its dot's
    // glow started over each time (#886).
    put(f, `<i></i>${s.factory.running ? "Factory on" : "Factory off"}`);
    f.title = s.factory.running && s.factory.started ? `Watching ${s.repo} since ${stamp(s.factory.started)}` : "The watcher isn't running. It runs when @gitdek starts it.";
  }

  function renderNow(s) {
    const n = (scope !== "all" && s.nowBy?.[scope]) || s.now, h = $("#headline");
    // Find the issue numbers first, then escape the rest. Escaping first
    // turns an apostrophe into &#39;, whose #39 would look like an issue.
    const html = n.headline.split(/(#\d+)/).map((part) => (/^#\d+$/.test(part) ? `<span class="n">${part}</span>` : esc(part))).join("");
    // Compared with what was last written here. What the browser gives
    // back spells an apostrophe its own way, so a headline that held one
    // never matched, and came in again at every draw (#886).
    if (h.dataset.html !== html) {
      h.dataset.html = html;
      h.innerHTML = html;
      h.classList.remove("swap");
      void h.offsetWidth;
      h.classList.add("swap");
    }
    const working = n.waitingOn === "factory" || n.waitingOn === "ci";
    h.classList.toggle("working", working && !REDUCED);
    // Another repository's view is named in the title too (#773).
    const other = scope === "all" || scope === s.repo ? "" : shortOf(s, scope);
    document.title = other ? `${n.headline} · ${other} · Invariant` : `${n.headline} · Invariant`;

    const d = $("#detail");
    // The issue merged last, by when it closed: the snapshot lists issues in
    // another order.
    const lastMerged = s.issues.filter((i) => i.stage === "merged" && i.closed && inScope(i.repo))
      .reduce((last, i) => (!last || Date.parse(i.closed) > Date.parse(last.closed) ? i : last), null);
    if (n.stage === "idle" && lastMerged) {
      const when = lastMerged.closed ? `, <span data-ago="${esc(lastMerged.closed)}"></span>` : "";
      d.innerHTML = `Last merged <b>${esc(ref(lastMerged.repo, lastMerged.pr))}</b> for ${esc(ref(lastMerged.repo, lastMerged.number))}, <q>${esc(lastMerged.title)}</q>${when}.`;
    } else {
      d.innerHTML = n.detail ? `<q>${esc(n.detail)}</q>` : "";
    }

    const chips = [];
    // What waits on a person is counted here and shown in Needs you (D-0098).
    // The count is what's new. What has waited more than two days is counted
    // apart, as Needs you shows it apart.
    const waiting = s.issues.filter((i) => i.open && i.waiting && inScope(i.repo));
    const needs = waiting.filter((i) => !stalled(i)).length, old = waiting.length - needs;
    // What has waited more than two days is said in words no one takes for
    // a step that stalled, beside the steps the chips count (#948).
    const oldText = !old ? "" : needs ? `${old} more for over two days` : `${old === 1 ? "1 issue has" : `${old} issues have`} needed you for over two days`;
    const needsText = (needs === 1 ? "1 issue needs you" : needs ? `${needs} issues need you` : "") + (needs && old ? " · " : "") + oldText;
    const needsChip = waiting.length ? `<a class="chip people" href="#inbox"><i></i>${needsText}</a>` : "";
    if (n.stage === "idle") {
      chips.push(s.factory.running ? `<span class="chip factory pulse"><i></i>Watching for issues</span>` : `<span class="chip"><i></i>The watcher is off</span>`);
      if (needsChip) chips.push(needsChip);
      const t = totalsOf(s);
      // A merge without a green gate is a failure, and is drawn as one.
      chips.push(t.badMerges
        ? `<a class="chip breaks" href="#numbers"><i></i>${t.badMerges} of ${t.merged} merges had no green gate</a>`
        : `<span class="chip holds"><i></i>0 bad merges in ${t.merged}</span>`);
    } else {
      // With several steps running, the chip counts them, and no one step's
      // checks are shown (D-0113). A step whose Codex run waits for its turn
      // isn't running yet, and is counted apart (#948), as is one that waits
      // for an agent slot, when its watcher says so (#958). The snapshot
      // leaves out a count of none, which counts as none.
      const running = n.running || 0, turns = n.waiting || 0, slots = n.slotWaits || 0;
      const many = running + turns + slots > 1;
      const apart = [turns ? `${turns} waiting ${turns === 1 ? "its" : "their"} turn` : "", slots ? `${slots} waiting for a slot` : ""].filter(Boolean);
      const w = apart.length ? [n.running ? "factory pulse" : "factory", [n.running ? `${n.running} running` : "", ...apart].filter(Boolean).join(", ")]
        : many ? ["factory pulse", `${n.running} steps running`]
        : { people: ["people", "Waiting on a person"], ci: ["ci pulse", "CI's gate is running"], factory: ["factory pulse", "The factory is working"] }[n.waitingOn] || ["", n.stage];
      chips.push(`<span class="chip ${w[0]}"><i></i>${w[1]}</span>`);
      if (n.since) chips.push(`<span class="chip">for&nbsp;<span data-since="${esc(n.since)}"></span></span>`);
      // The step's checks as they run: TLC checking a draft, or the gate
      // checking the code.
      const owner = !many && (s.repos || []).find((r) => r.name === (n.repo || s.repo))?.factory;
      const fw = owner && owner.issue === n.issue ? owner : {};
      for (const r of fw.runs || []) {
        const what = fw.runsKind === "check" ? "TLC check" : "gate run";
        chips.push(`<span class="chip ${r.passed ? "holds" : "bug"} runchip"><i></i>${what} ${r.run} ${r.passed ? "passed" : "failed"}</span>`);
      }
    }
    if (n.stage !== "idle" && needsChip) chips.push(needsChip);
    $("#nowmeta").innerHTML = chips.join("");

    // A gate run that didn't pass: failed, or never started at all, as when
    // the account's Actions minutes run out. Only a gate that ran can fail.
    const gateNot = (g) => g.notStarted
      ? `<span class="muted" title="GitHub never gave the job a runner">○ gate didn't start</span>`
      : `<span class="bad">✕ gate ${esc(g.conclusion === "failure" ? "failed" : g.conclusion.replaceAll("_", " "))}</span>`;
    // A run that changed only docs skips the gate, so it passed nothing.
    const gateSkipped = `<span class="muted" title="Only docs changed, so the gate had nothing to check">○ gate skipped: only docs changed</span>`;
    const rows = [], mine = inScope(s.repo);
    if (s.main && mine) {
      const m = s.main;
      let gate = `<span class="muted">no gate run yet</span>`;
      if (m.gate) {
        const g = m.gate;
        if (g.status !== "completed") gate = `<span class="run">● gate running</span> for <span data-since="${esc(g.started)}"></span>`;
        else if (g.skipped) gate = gateSkipped;
        else if (g.conclusion === "success") gate = `<span class="ok">✓ gate passed</span> in ${dur((T(g.updated) - T(g.started)) / 1000)}`;
        else gate = gateNot(g);
      }
      rows.push(`<div ${tag(s.repo)}><span class="k">Main</span><span><code>${esc(m.sha.slice(0, 7))}</code> ${esc(m.title)} · @${esc(m.by)} · <span data-ago="${esc(m.at)}"></span></span></div>`);
      rows.push(`<div ${tag(s.repo)}><span class="k">CI</span><span>${gate}</span></div>`);
    }
    // A time the page wasn't given is left out, never counted from year one.
    const receiptsWhen = T(s.receipts?.updated) > 0 ? `, <span data-ago="${esc(s.receipts.updated)}"></span>` : "";
    if (s.receipts && mine) rows.push(`<div ${tag(s.repo)}><span class="k">Receipts</span><span>from CI's gate on <code>${esc(s.receipts.sha.slice(0, 7))}</code>${receiptsWhen}</span></div>`);
    // The lease: which one watcher may act, and until when it must renew.
    const lease = (l) => T(l.until) > Date.now()
      ? `<code>${esc(l.holder)}</code> holds it until ${esc(clockOf(l.until))}`
      : `<span class="muted">ran out at ${esc(clockOf(l.until))}, free for the next watcher</span>`;
    const primary = (s.repos || []).find((r) => r.primary);
    if (primary?.lease && mine) rows.push(`<div ${tag(s.repo)}><span class="k">Lease</span><span>${lease(primary.lease)}</span></div>`);
    for (const r of s.repos || []) {
      if (r.primary || !inScope(r.name)) continue;
      let gate = `<span class="muted">no gate run yet</span>`;
      if (r.gate) {
        const g = r.gate;
        if (g.status !== "completed") gate = `<span class="run">● gate running</span>`;
        else if (g.skipped) gate = gateSkipped;
        else if (g.conclusion === "success") gate = `<span class="ok">✓ gate passed</span> on <code>${esc(g.sha.slice(0, 7))}</code>`;
        else gate = gateNot(g);
      }
      const f = r.factory?.running ? "factory on" : "factory off";
      const held = r.lease && T(r.lease.until) > Date.now() ? " · lease held" : "";
      rows.push(`<div class="${quiet(r.name)}" ${tag(r.name)}><span class="k">${esc(r.short)}</span><span>${gate} · ${f}${held} · ${esc(established(r.totals))}</span></div>`);
    }
    $("#mainline").innerHTML = rows.join("");
  }

  // ---------- the pipeline orbit ----------
  const STATIONS = [
    { key: "queued", name: "Issue", sub: "opened", color: "ink2" },
    { key: "asking", name: "Ask", sub: "people decide", color: "people" },
    { key: "ratifying", name: "Ratify", sub: "people sign", color: "people" },
    { key: "building", name: "Build", sub: "factory", color: "ink" },
    { key: "gate", name: "Gate", sub: "CI checks", color: "ci" },
    { key: "merged", name: "Merge", sub: "gate passed", color: "accent" },
  ];
  const ORBIT_R = 160;
  // An issue that needs a person after a failure is drawn where it stopped,
  // in the color of a failure: at Issue when no draft checked out, at Build
  // when the factory's own run failed or made no pull request, and at the
  // Gate when its pull request did.
  // toneOf is the color an open issue is drawn in: a failure's where it
  // needs a person after one, or the factory has stopped on it, and people's
  // where it asks them. A plan's issue waits on a person when its open step
  // does, in people's color: the step is the one drawn as it stands.
  const toneOf = (is) => {
    if (is.plan && !is.plan.done) return is.plan.stage === "review" || is.plan.waiting ? "people" : "";
    if (is.stage === "review" || is.waiting?.kind === "stopped") return "bug";
    return is.stage === "asking" || is.stage === "ratifying" ? "people" : "";
  };
  // A plan's issue sits where its open step is, which it waits on, and one
  // the factory has stopped on sits at its stage (#948, #896).
  const stoppedAt = (is) => {
    if (is.plan?.stage && !is.plan.done) return stoppedAt({ stage: is.plan.stage, waiting: is.plan.waiting ? { kind: is.plan.waiting, failure: is.plan.failure } : null });
    if (is.waiting?.kind === "stopped") return is.stage === "review" ? "building" : is.stage;
    if (is.stage !== "review") return is.stage;
    if (is.waiting?.kind === "stuck") return "queued";
    return ["stopped", "limit", "gate"].includes(is.waiting?.failure) ? "building" : "gate";
  };
  // In one repository's view its issues need no repository before their
  // numbers, on the orbit and the fleet, where labels are tight.
  const dotLabel = (is) => (scope === is.repo ? `#${is.number}` : ref(is.repo, is.number));
  const stationAngle = (i) => -Math.PI / 2 + (i * Math.PI) / 3;
  const orbit = {
    built: false,
    angles: new Map(),
    build() {
      const el = $("#orbit");
      let st = "";
      STATIONS.forEach((s, i) => {
        const a = stationAngle(i), x = ORBIT_R * Math.cos(a), y = ORBIT_R * Math.sin(a);
        const lx = (ORBIT_R + 34) * Math.cos(a), ly = (ORBIT_R + 34) * Math.sin(a);
        const anchor = Math.abs(lx) < 20 ? "middle" : lx > 0 ? "start" : "end";
        st += `<g class="station s-${s.color}" data-key="${s.key}">
          <circle class="halo" cx="${x}" cy="${y}" r="9" fill="none" stroke-width="2" opacity="0"/>
          <circle class="dot" cx="${x}" cy="${y}" r="7"/>
          <text x="${lx}" y="${ly - 2}" text-anchor="${anchor}">${s.name}</text>
          <text class="sub" x="${lx}" y="${ly + 13}" text-anchor="${anchor}">${s.sub}</text></g>`;
      });
      el.innerHTML = `<svg viewBox="-250 -250 500 500" aria-hidden="true">
        <defs>
          <filter id="glow" x="-100%" y="-100%" width="300%" height="300%"><feGaussianBlur stdDeviation="4" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>
          <radialGradient id="coreGlow"><stop offset="0" style="stop-color:var(--accent);stop-opacity:.3"/><stop offset="1" style="stop-color:var(--accent);stop-opacity:0"/></radialGradient>
        </defs>
        <circle r="130" fill="url(#coreGlow)"/>
        <circle class="ring2" r="${ORBIT_R}"/>
        <circle class="ring" r="${ORBIT_R}"/>
        <g id="moons"></g>
        <g id="ghost"></g>
        ${st}
        <circle class="core-pulse" r="13"/><circle class="core" r="13"/>
        <text class="core-num" id="coreNum" y="56" text-anchor="middle">0</text>
        <text class="core-label" id="coreLabel" y="76" text-anchor="middle">merged</text>
        <g id="dots"></g>
      </svg>`;
      this.built = true;
    },
    update(s) {
      if (!this.built) this.build();
      const mine = s.issues.filter((i) => inScope(i.repo));
      $("#coreNum").textContent = totalsOf(s).merged;
      // Some merges are proved and some are tested against the model, and the
      // count claims only what every one of them has: the gate passed (D-0015).
      $("#coreLabel").textContent = "merged through the gate";
      // The ghost: the factory's attention, circling. Slow and dim when it's off.
      const period = s.factory.running ? 14 : 36, op = s.factory.running ? 0.95 : 0.35;
      const path = `M0,${-ORBIT_R} A${ORBIT_R},${ORBIT_R} 0 1 1 -0.01,${-ORBIT_R}`;
      let g = "";
      if (!REDUCED) {
        [0, 0.18, 0.34, 0.48].forEach((lag, i) => {
          g += `<circle r="${[4.5, 3.4, 2.5, 1.8][i]}" class="ghost" opacity="${op * [1, 0.5, 0.3, 0.15][i]}"><animateMotion dur="${period}s" begin="-${(lag + 1 + (turned(period) / 360) * period).toFixed(2)}s" repeatCount="indefinite" path="${path}"/></circle>`;
        });
      }
      $("#ghost").innerHTML = g;
      // Merged issues orbit the invariant like moons: the most recent ones
      // that fit inside the orbit. Each merged issue's ring is wider than the
      // last, and one per issue put most of them far outside the graphic,
      // drifting across the words beside it (#845). The count says how many
      // merged.
      const merged = mine.filter((i) => i.stage === "merged").slice().reverse().slice(0, Math.floor((ORBIT_R - 52) / 13) + 1);
      $("#moons").innerHTML = merged.map((is, i) => {
        const r = 40 + i * 13, per = 22 + i * 9, start = (i * 137 + (REDUCED ? 0 : turned(per))) % 360;
        const spin = REDUCED ? "" : `<animateTransform attributeName="transform" type="rotate" from="${start.toFixed(1)}" to="${(start + 360).toFixed(1)}" dur="${per}s" repeatCount="indefinite"/>`;
        return `<g class="${quiet(is.repo)}" ${tag(is.repo)} transform="rotate(${start.toFixed(1)})"><circle class="moonring" r="${r}"/>${spin}<circle class="moon" cx="${r}" cy="0" r="3.2"><title>${esc(ref(is.repo, is.number))} ${esc(is.title)}: merged ${esc(ref(is.repo, is.pr))}${is.byHand ? ", finished by hand" : ""}</title></circle></g>`;
      }).join("");
      // Open issues sit at their stage.
      const open = mine.filter((i) => i.open);
      const active = new Set(open.map(stoppedAt));
      document.querySelectorAll("#orbit .station").forEach((el) => {
        el.classList.toggle("active", active.has(el.dataset.key));
        el.querySelector(".halo").setAttribute("opacity", active.has(el.dataset.key) ? "1" : "0");
      });
      const dots = $("#dots");
      const counts = {};
      const want = open.map((is) => {
        const k = stoppedAt(is);
        const idx = Math.max(0, STATIONS.findIndex((st) => st.key === k));
        const nth = (counts[k] = (counts[k] || 0) + 1) - 1;
        return { is, k, nth, angle: stationAngle(idx) + nth * 0.2 };
      });
      dots.innerHTML = want.map(({ is, k, nth }) => {
        const bug = toneOf(is) === "bug";
        // Issues that share a station sit a label's width apart, and their
        // labels take turns: one up and to the right, the next centered
        // beneath its dot, so none covers its neighbor. At the Gate a label
        // to the right would run into the orbit's caption, so it sits above.
        const over = `x="0" y="-13" text-anchor="middle"`;
        const at = counts[k] === 1 ? (k === "gate" ? over : `x="12" y="4"`) : nth % 2 ? `x="0" y="21" text-anchor="middle"` : k === "gate" ? over : `x="12" y="-7"`;
        return `<g class="${quiet(is.repo)}" ${tag(is.repo)} data-n="${esc(issueKey(is))}"><circle r="7" class="issue-dot${bug ? " bug" : ""}"/><text class="issue-label" ${at}>${esc(dotLabel(is))}</text><title>${esc(ref(is.repo, is.number))} ${esc(is.title)}</title></g>`;
      }).join("");
      want.forEach(({ is, angle }) => {
        const k = issueKey(is);
        const from = this.angles.has(k) ? this.angles.get(k) : stationAngle(0);
        this.angles.set(k, angle);
        const g = [...dots.children].find((el) => el.dataset.n === k);
        const place = (a) => g.setAttribute("transform", `translate(${ORBIT_R * Math.cos(a)},${ORBIT_R * Math.sin(a)})`);
        if (REDUCED || from === angle) return place(angle);
        let to = angle;
        while (to < from) to += 2 * Math.PI;
        const t0 = performance.now();
        const step = (now) => {
          const t = Math.min(1, (now - t0) / 1400), e = 1 - Math.pow(1 - t, 3);
          place(from + (to - from) * e);
          if (t < 1) requestAnimationFrame(step);
        };
        requestAnimationFrame(step);
      });
    },
  };

  // ---------- numbers ----------
  // countTo counts el from the number it last counted to, up or down, to
  // to, and calls done once it's there. Drawing the numbers again stops
  // every count still running.
  let counting = 0;
  function countTo(el, to, fmtFn = (v) => nf.format(Math.round(v)), done = () => {}) {
    const from = Number(el.dataset.v || 0), run = counting;
    el.dataset.v = to;
    if (REDUCED || from === to) {
      el.textContent = fmtFn(to);
      return done();
    }
    const t0 = performance.now();
    const step = (now) => {
      if (run !== counting) return;
      const t = Math.min(1, (now - t0) / 1600), e = 1 - Math.pow(1 - t, 4);
      el.textContent = fmtFn(from + (to - from) * e);
      if (t < 1) requestAnimationFrame(step);
      else done();
    };
    requestAnimationFrame(step);
  }
  // The tiles' words come from the server (#152). A number below a million
  // shows in full and counts up, as 30/30 counts up its 30 caught. One of a
  // million or more shows short, as 1.29M, with the number exactly in the
  // small text and the tooltip. style.css sets a number no larger than its
  // tile's inside width over its width in em, --ems, and a counting one for
  // the wider of where it counts from and to.
  function renderNumbers(s) {
    const tiles = tilesOf(s), box = $("#numbers");
    counting++;
    if (!box.children.length) {
      box.innerHTML = tiles.map((x) => `<div class="num" data-k="${esc(x.key)}"><div class="v">0</div><div class="l"></div><div class="s"></div></div>`).join("");
    }
    tiles.forEach((x) => {
      const el = box.querySelector(`[data-k="${x.key}"]`);
      if (!el) return;
      // The first tile holds at zero. Any other count there is a failure.
      if (x.key === "bad") {
        el.classList.toggle("holds", x.shown === "0");
        el.classList.toggle("breaks", x.shown !== "0");
      }
      el.title = x.title || "";
      el.querySelector(".l").textContent = x.label;
      el.querySelector(".s").textContent = x.small;
      const v = el.querySelector(".v"), fit = (ems) => v.style.setProperty("--ems", ems);
      const full = /^([\d,]+)(\/[\d,]+)?$/.exec(x.shown);
      if (!full) {
        // A short number shows as it is, and the next count starts from 0.
        v.textContent = x.shown;
        v.dataset.v = v.dataset.ems = 0;
        return fit(x.ems);
      }
      fit(Math.max(Number(v.dataset.ems || 0), x.ems));
      v.dataset.ems = x.ems;
      countTo(v, Number(full[1].replaceAll(",", "")), (n) => nf.format(Math.round(n)) + (full[2] || ""), () => fit(x.ems));
    });
  }

  // ---------- the state graph ----------
  function hash01(i) {
    let x = (i + 1) * 2654435761;
    x ^= x >>> 13; x = Math.imul(x, 1274126177); x ^= x >>> 16;
    return (x >>> 0) / 4294967296;
  }
  // layoutGraph puts each state on a ring by its distance from Init, and
  // orders each ring by where the states that lead to it sit.
  function layoutGraph(g) {
    const n = g.states;
    const out = Array.from({ length: n }, () => []), inn = Array.from({ length: n }, () => []);
    for (let i = 0; i < g.edges.length; i += 3) {
      const a = g.edges[i], b = g.edges[i + 1];
      if (a !== b) { out[a].push(b); inn[b].push(a); }
    }
    const depth = new Int32Array(n).fill(-1), q = [];
    for (const s of g.init) { depth[s] = 0; q.push(s); }
    for (let h = 0; h < q.length; h++) for (const w of out[q[h]]) if (depth[w] < 0) { depth[w] = depth[q[h]] + 1; q.push(w); }
    let D = 1;
    for (let i = 0; i < n; i++) D = Math.max(D, depth[i]);
    for (let i = 0; i < n; i++) if (depth[i] < 0) depth[i] = D;
    const rings = Array.from({ length: D + 1 }, () => []);
    for (let i = 0; i < n; i++) rings[depth[i]].push(i);
    const angle = new Float64Array(n);
    rings[0].forEach((v, i) => (angle[v] = -Math.PI / 2 + (2 * Math.PI * i) / rings[0].length));
    for (let d = 1; d <= D; d++) {
      const ring = rings[d], pref = new Float64Array(n);
      for (const v of ring) {
        let sx = 0, sy = 0;
        for (const p of inn[v]) if (depth[p] === d - 1) { sx += Math.cos(angle[p]); sy += Math.sin(angle[p]); }
        pref[v] = sx || sy ? Math.atan2(sy, sx) : hash01(v) * 2 * Math.PI;
      }
      ring.sort((a, b) => pref[a] - pref[b]);
      const m = ring.length;
      let ox = 0, oy = 0;
      ring.forEach((v, i) => { const df = pref[v] - (2 * Math.PI * i) / m; ox += Math.cos(df); oy += Math.sin(df); });
      const off = Math.atan2(oy, ox);
      ring.forEach((v, i) => (angle[v] = off + (2 * Math.PI * i) / m));
    }
    const jit = new Float32Array(n);
    if (n > 1500) for (let i = 0; i < n; i++) jit[i] = (hash01(i) - 0.5) * 0.38;
    return { n, out, depth, D, angle, jit, rings };
  }
  function place(L, R0, R1, into) {
    const gap = (R1 - R0) / L.D;
    for (let i = 0; i < L.n; i++) {
      const r = R0 + gap * L.depth[i] + gap * L.jit[i];
      into.x[i] = r * Math.cos(L.angle[i]);
      into.y[i] = r * Math.sin(L.angle[i]);
    }
    into.gap = gap;
  }

  const graphs = new Map(); // model key → graph JSON (or a promise)
  function getGraph(key) {
    // A graph that fails to load is asked for again at the next draw.
    if (!graphs.has(key)) graphs.set(key, fetch(`/api/graph/${key}.json?v=${VERSION}`).then((r) => (r.ok ? r.json() : Promise.reject(r.status))).then((g) => { g.layout = layoutGraph(g); return g; }).catch((e) => { graphs.delete(key); throw e; }));
    return graphs.get(key);
  }

  const cosmos = {
    wrap: $("#cosmos"), cv: $("#sky"), tip: $("#tip"),
    g: null, key: "", meta: null, visible: false, raf: 0, theta: 0, last: 0,
    walkers: [], twinkles: [], bug: null, bugIndex: 0, nextBug: 0, hover: -1,
    x: null, y: null,
    init() {
      this.ctx = this.cv.getContext("2d");
      new ResizeObserver(() => { clearTimeout(this.rt); this.rt = setTimeout(() => this.resize(), 120); }).observe(this.wrap);
      new IntersectionObserver((es) => { this.visible = es[0].isIntersecting; this.kick(); }, { threshold: 0.05 }).observe(this.wrap);
      document.addEventListener("visibilitychange", () => this.kick());
      this.cv.addEventListener("pointermove", (e) => this.pointer(e));
      this.cv.addEventListener("pointerleave", () => { this.hover = -1; this.tip.classList.remove("show"); });
      $("#replay").addEventListener("click", () => this.replay(true));
    },
    async show(key, meta) {
      this.key = key;
      this.meta = meta;
      this.caption();
      let g;
      try { g = await getGraph(key); } catch { return; }
      if (this.key !== key) return;
      this.g = g;
      this.bug = null;
      $("#bugcard").classList.remove("show");
      $("#replay").style.display = g.bugs?.length ? "" : "none";
      this.bugIndex = 0;
      this.nextBug = performance.now() + 6000;
      this.resize();
      this.caption();
    },
    caption() {
      const m = this.meta;
      if (!m) return;
      const inv = m.statements.filter((s) => s.kind === "invariant").map((s) => s.name);
      $("#caption").innerHTML = `<div class="t">${esc(cap(m.name))}</div>
        <div class="m">${nf.format(m.states)} states · ${m.depth} steps deep${this.g?.allEdges ? ` · ${nf.format(this.g.allEdges)} steps, ${nf.format(this.g.edges.length / 3)} drawn` : ""} · ${esc(Object.entries(m.bounds || {}).map(([k, v]) => `${k} = ${v}`).join(", "))}</div>
        <div class="h">In every one of them, <b>${esc(inv.slice(0, 4).join(", "))}</b>${inv.length > 4 ? ` and ${inv.length - 4} more` : ""} hold${inv.length === 1 ? "s" : ""}.</div>${(m.dir || "").startsWith("factory/") ? `<div class="h itself">These are the factory's own rules. The factory drafted them, people ratified them, and the factory built and proved the code it runs on.</div>` : ""}`;
    },
    resize() {
      const W = this.wrap.clientWidth, H = this.wrap.clientHeight;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      this.W = W; this.H = H; this.dpr = dpr;
      this.cv.width = Math.round(W * dpr); this.cv.height = Math.round(H * dpr);
      if (!this.g) return;
      const L = this.g.layout;
      // Leave room for the caption, the legend, and the step a planted bug
      // takes out of the model.
      const wide = W > 900, out = 46;
      const top = wide ? 26 : 112, bottom = wide ? 40 : 30;
      this.cx = wide ? W * 0.58 : W / 2;
      this.cy = top + (H - top - bottom) / 2;
      this.R1 = Math.max(50, Math.min((H - top - bottom) / 2 - out, W - this.cx - out - 12, this.cx - out - 12));
      this.R0 = L.D > 1 ? this.R1 * 0.07 : this.R1 * 0.3;
      this.x = new Float32Array(L.n); this.y = new Float32Array(L.n);
      const pos = { x: this.x, y: this.y };
      place(L, this.R0, this.R1, pos);
      this.gapR = pos.gap;
      this.prerender();
      this.grid();
      this.resetWalkers();
      this.kick();
      if (REDUCED) this.frame(performance.now());
    },
    prerender() {
      const g = this.g, L = g.layout, dpr = this.dpr;
      const size = Math.ceil((this.R1 + 60) * 2);
      const off = (this.off = document.createElement("canvas"));
      off.width = off.height = Math.round(size * dpr);
      this.offSize = size;
      const c = off.getContext("2d");
      c.scale(dpr, dpr);
      c.translate(size / 2, size / 2);
      c.lineWidth = 1;
      for (let d = 0; d <= L.D; d++) {
        c.beginPath();
        c.arc(0, 0, this.R0 + this.gapR * d, 0, 2 * Math.PI);
        c.strokeStyle = rgba("ink", (L.n > 2500 ? 0.06 : 0.035) * (V.light ? 1.4 : 1));
        c.stroke();
      }
      const big = L.n > 2500;
      const E = g.edges;
      c.lineWidth = big ? 0.5 : 0.7;
      for (let i = 0; i < E.length; i += 3) {
        const a = E[i], b = E[i + 1];
        if (a === b) continue;
        const hue = V.edges[E[i + 2] % V.edges.length];
        c.strokeStyle = big ? `rgba(${hue},${V.light ? 0.03 : 0.022})` : `rgba(${hue},${V.light ? 0.22 : 0.16})`;
        c.beginPath();
        c.moveTo(this.x[a], this.y[a]);
        if (big) c.lineTo(this.x[b], this.y[b]);
        else c.quadraticCurveTo((this.x[a] + this.x[b]) * 0.41, (this.y[a] + this.y[b]) * 0.41, this.x[b], this.y[b]);
        c.stroke();
      }
      c.fillStyle = rgba("ink", big ? (V.light ? 0.34 : 0.42) : V.light ? 0.78 : 0.9);
      const r = big ? 0.62 : L.n > 600 ? 1.5 : 2.1;
      for (let i = 0; i < L.n; i++) {
        if (big) c.fillRect(this.x[i] - r, this.y[i] - r, r * 2, r * 2);
        else { c.beginPath(); c.arc(this.x[i], this.y[i], r, 0, 2 * Math.PI); c.fill(); }
      }
      c.strokeStyle = rgba("glow", 0.9);
      c.lineWidth = 1.2;
      for (const s of g.init) { c.beginPath(); c.arc(this.x[s], this.y[s], big ? 3.5 : 4.5, 0, 2 * Math.PI); c.stroke(); }
    },
    grid() {
      const cell = 14, grid = new Map();
      for (let i = 0; i < this.x.length; i++) {
        const k = `${Math.floor(this.x[i] / cell)},${Math.floor(this.y[i] / cell)}`;
        if (!grid.has(k)) grid.set(k, []);
        grid.get(k).push(i);
      }
      this.cell = cell;
      this.cells = grid;
    },
    resetWalkers() {
      const L = this.g.layout, count = L.n > 2500 ? 7 : L.n > 200 ? 4 : 3;
      this.walkers = [];
      for (let i = 0; i < count; i++) this.walkers.push(this.newWalker(i * 380));
      this.twinkles = [];
    },
    newWalker(delay = 0) {
      const g = this.g, start = g.init[Math.floor(Math.random() * g.init.length)];
      return { cur: start, next: this.pick(start), t0: performance.now() + delay, trail: [], steps: 0 };
    },
    pick(v) {
      const o = this.g.layout.out[v];
      return o.length ? o[Math.floor(Math.random() * o.length)] : -1;
    },
    kick() {
      if (REDUCED || !this.g) return;
      const run = this.visible && !document.hidden;
      if (run && !this.raf) {
        this.last = performance.now();
        const loop = (now) => { this.raf = requestAnimationFrame(loop); this.frame(now); };
        this.raf = requestAnimationFrame(loop);
      } else if (!run && this.raf) {
        cancelAnimationFrame(this.raf);
        this.raf = 0;
      }
    },
    replay(user) {
      const bugs = this.g?.bugs;
      if (!bugs?.length) return;
      if (REDUCED) return this.showBugStatic(bugs[this.bugIndex++ % bugs.length]);
      const b = bugs[this.bugIndex++ % bugs.length];
      this.bug = { b, t0: performance.now(), stepMs: 700 };
      $("#bugcard").classList.remove("show");
      this.nextBug = performance.now() + (user ? 20000 : 17000);
    },
    showBugStatic(b) {
      this.bug = { b, t0: -1e9, stepMs: 700, fixed: true };
      this.frame(performance.now());
      this.bugCard(b);
    },
    bugCard(b) {
      const card = $("#bugcard");
      const projects = state ? models(state).find((m) => m.key === this.key)?.projects || [] : [];
      const replay = projects.flatMap((p) => p.bugs.filter((bug) => bug.name === b.name)
        .map((bug) => `${p.repo ? p.repo + " · " : ""}${p.language} · ${p.dir}: ${bugReplayDetail(bug)}`));
      card.innerHTML = `<div class="k">Model bug · caught</div><div class="t">${esc(b.label)}</div><div class="d">${esc(b.says)}</div>
        <div class="c">After ${b.steps} steps, <code>${esc(b.action)}</code> breaks <b>${esc(b.violated)}</b> in the model.</div>
        <div class="c">${replay.length ? replay.map(esc).join("<br>") : "No code replay evidence is available."}</div>`;
      card.classList.add("show");
    },
    escapePoint(i) {
      // Where a bug leaves the model: straight out from its last state.
      const x = this.x[i], y = this.y[i];
      const r = Math.hypot(x, y) || 1, a = r > 1 ? Math.atan2(y, x) : -Math.PI / 2;
      const R = this.R1 + 40;
      return [R * Math.cos(a), R * Math.sin(a)];
    },
    frame(now) {
      const c = this.ctx, g = this.g;
      if (!g || !this.off) return;
      const dt = Math.min(64, now - this.last);
      this.last = now;
      if (!REDUCED) this.theta += dt * ((2 * Math.PI) / 260000);
      c.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
      c.clearRect(0, 0, this.W, this.H);
      const cx = this.cx, cy = this.cy;

      const pulse = REDUCED ? 0.5 : (now % 3000) / 3000;
      const glow = c.createRadialGradient(cx, cy, 0, cx, cy, this.R0 * 3.2 + 30);
      glow.addColorStop(0, rgba("accent", V.light ? 0.2 : 0.3));
      glow.addColorStop(1, rgba("accent", 0));
      c.fillStyle = glow;
      c.fillRect(cx - this.R1, cy - this.R1, this.R1 * 2, this.R1 * 2);

      c.save();
      c.translate(cx, cy);
      c.rotate(this.theta);
      c.drawImage(this.off, -this.offSize / 2, -this.offSize / 2, this.offSize, this.offSize);

      // Twinkles: a few states brighten and fade.
      if (!REDUCED) {
        if (this.twinkles.length < Math.min(40, g.states / 6) && Math.random() < 0.5) this.twinkles.push({ i: Math.floor(Math.random() * g.states), t0: now, life: 1400 + Math.random() * 1600 });
        this.twinkles = this.twinkles.filter((t) => now - t.t0 < t.life);
        for (const t of this.twinkles) {
          const p = (now - t.t0) / t.life, a = Math.sin(p * Math.PI);
          c.fillStyle = rgba("glow", 0.75 * a);
          c.beginPath(); c.arc(this.x[t.i], this.y[t.i], 1.2 + 1.6 * a, 0, 2 * Math.PI); c.fill();
        }
      }

      const bugOn = this.bug && !this.bug.done;
      const L = g.layout, stepMs = L.n > 2500 ? 230 : 620;
      if (!REDUCED) {
        for (const w of this.walkers) {
          if (now < w.t0) continue;
          let t = (now - w.t0) / stepMs;
          while (t >= 1) {
            w.trail.push(w.cur);
            if (w.trail.length > (L.n > 2500 ? 20 : 14)) w.trail.shift();
            w.cur = w.next;
            w.steps++;
            w.t0 += stepMs;
            t -= 1;
            if (w.cur < 0 || w.steps > 60) { Object.assign(w, this.newWalker(500)); t = 0; break; }
            w.next = this.pick(w.cur);
            if (w.next < 0) { w.next = w.cur; }
          }
          if (w.cur < 0 || now < w.t0) continue;
          const e = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2;
          const x = this.x[w.cur] + (this.x[w.next] - this.x[w.cur]) * e;
          const y = this.y[w.cur] + (this.y[w.next] - this.y[w.cur]) * e;
          const dim = bugOn ? 0.25 : 1;
          c.strokeStyle = rgba("glow", 0.35 * dim);
          c.lineWidth = 1;
          c.beginPath(); c.moveTo(this.x[w.cur], this.y[w.cur]); c.lineTo(this.x[w.next], this.y[w.next]); c.stroke();
          w.trail.forEach((v, k) => {
            const a = ((k + 1) / w.trail.length) * 0.45 * dim;
            c.fillStyle = rgba("glow", a);
            c.beginPath(); c.arc(this.x[v], this.y[v], 1.3 + (k / w.trail.length) * 1.6, 0, 2 * Math.PI); c.fill();
          });
          c.shadowColor = V.light ? rgba("glow", 0.45) : "#fff"; c.shadowBlur = (V.light ? 8 : 16) * dim;
          c.fillStyle = rgba("glow", dim);
          c.beginPath(); c.arc(x, y, L.n > 2500 ? 3.6 : 3.1, 0, 2 * Math.PI); c.fill();
          c.shadowBlur = 0;
        }
      }

      if (this.bug) this.drawBug(c, now);
      if (this.hover >= 0) {
        const h = this.hover;
        c.strokeStyle = rgba("glow", 0.55);
        c.lineWidth = 1;
        for (const w of L.out[h]) { c.beginPath(); c.moveTo(this.x[h], this.y[h]); c.lineTo(this.x[w], this.y[w]); c.stroke(); }
        c.fillStyle = rgba("glow", 1);
        c.beginPath(); c.arc(this.x[h], this.y[h], 4, 0, 2 * Math.PI); c.fill();
      }
      c.restore();

      // The invariant, fixed at the center, the only thing in the accent.
      c.fillStyle = rgba("accent", 0.45 * (1 - pulse));
      c.beginPath(); c.arc(cx, cy, 6 + 16 * pulse, 0, 2 * Math.PI); c.fill();
      c.fillStyle = rgba("accent", 1);
      c.shadowColor = rgba("accent", 1); c.shadowBlur = V.light ? 10 : 18;
      c.beginPath(); c.arc(cx, cy, 6, 0, 2 * Math.PI); c.fill();
      c.shadowBlur = 0;

      if (!REDUCED && this.g.bugs?.length && !this.bug && now > this.nextBug) this.replay(false);
    },
    drawBug(c, now) {
      const B = this.bug, b = B.b, path = b.path;
      const el = B.fixed ? 1e9 : now - B.t0;
      const stepsDone = el / B.stepMs;
      const red = (a) => rgba("bug", a);
      const n = Math.min(path.length - 1, Math.floor(stepsDone));
      c.strokeStyle = red(0.9); c.lineWidth = 2;
      c.shadowColor = rgba("bug", 1); c.shadowBlur = V.light ? 4 : 10;
      c.beginPath();
      c.moveTo(this.x[path[0]], this.y[path[0]]);
      for (let k = 1; k <= n; k++) c.lineTo(this.x[path[k]], this.y[path[k]]);
      let hx = this.x[path[n]], hy = this.y[path[n]];
      if (n < path.length - 1) {
        const t = stepsDone - n;
        hx += (this.x[path[n + 1]] - hx) * t;
        hy += (this.y[path[n + 1]] - hy) * t;
        c.lineTo(hx, hy);
      }
      c.stroke();
      for (let k = 0; k <= n; k++) { c.fillStyle = red(0.95); c.beginPath(); c.arc(this.x[path[k]], this.y[path[k]], 3.2, 0, 2 * Math.PI); c.fill(); }
      const walked = (path.length - 1) * B.stepMs;
      const last = path[path.length - 1];
      const [ex, ey] = this.escapePoint(last);
      if (el > walked) {
        const t = Math.min(1, (el - walked) / 900), e = 1 - Math.pow(1 - t, 3);
        const x = this.x[last] + (ex - this.x[last]) * e, y = this.y[last] + (ey - this.y[last]) * e;
        c.setLineDash([5, 5]);
        c.beginPath(); c.moveTo(this.x[last], this.y[last]); c.lineTo(x, y); c.stroke();
        c.setLineDash([]);
        hx = x; hy = y;
        if (t >= 1) {
          const tc = Math.min(1, (el - walked - 900) / 1300);
          c.strokeStyle = red(1 - tc); c.lineWidth = 2;
          c.beginPath(); c.arc(ex, ey, 6 + 34 * tc, 0, 2 * Math.PI); c.stroke();
          c.strokeStyle = red(1); c.lineWidth = 2.4;
          c.beginPath(); c.moveTo(ex - 7, ey - 7); c.lineTo(ex + 7, ey + 7); c.moveTo(ex + 7, ey - 7); c.lineTo(ex - 7, ey + 7); c.stroke();
          if (!B.carded) { B.carded = true; this.bugCard(b); }
        }
      }
      c.fillStyle = red(1);
      c.beginPath(); c.arc(hx, hy, 4.2, 0, 2 * Math.PI); c.fill();
      c.shadowBlur = 0;
      if (!B.fixed && el > walked + 900 + 5200) {
        this.bug = null;
        $("#bugcard").classList.remove("show");
      }
    },
    pointer(e) {
      if (!this.g || !this.x) return;
      const r = this.cv.getBoundingClientRect();
      const mx = e.clientX - r.left - this.cx, my = e.clientY - r.top - this.cy;
      const cs = Math.cos(-this.theta), sn = Math.sin(-this.theta);
      const x = mx * cs - my * sn, y = mx * sn + my * cs;
      const gx = Math.floor(x / this.cell), gy = Math.floor(y / this.cell);
      let best = -1, bd = 10 * 10;
      for (let i = -1; i <= 1; i++) for (let j = -1; j <= 1; j++) {
        for (const v of this.cells.get(`${gx + i},${gy + j}`) || []) {
          const d = (this.x[v] - x) ** 2 + (this.y[v] - y) ** 2;
          if (d < bd) { bd = d; best = v; }
        }
      }
      this.hover = best;
      const tip = this.tip;
      if (best < 0) return tip.classList.remove("show");
      const L = this.g.layout, label = this.g.labels?.[best];
      const onward = L.out[best].length;
      tip.innerHTML = `<b>State ${best + 1}</b> · ${L.depth[best]} step${L.depth[best] === 1 ? "" : "s"} from the start · ${onward ? `${onward} way${onward === 1 ? "" : "s"} onward` : "no way onward"}${label ? "\n" + esc(label.replace(/\/\\ /g, "")) : ""}`;
      const tx = Math.min(e.clientX - r.left + 14, r.width - 350), ty = Math.min(e.clientY - r.top + 14, r.height - 20 - (label ? 120 : 30));
      tip.style.left = `${Math.max(8, tx)}px`;
      tip.style.top = `${Math.max(8, ty)}px`;
      tip.classList.add("show");
      if (REDUCED) this.frame(performance.now());
    },
  };

  // Models: projects that check the same model share one graph.
  let currentModel = "";
  function models(s) {
    const byKey = new Map();
    for (const p of s.projects) {
      if (!inScope(p.repo) || p.receiptMissing) continue;
      if (!byKey.has(p.model)) byKey.set(p.model, { key: p.model, projects: [], meta: p });
      const m = byKey.get(p.model);
      m.projects.push(p);
      if (p.factory && !m.meta.factory) m.meta = p;
    }
    const list = [...byKey.values()];
    const names = {};
    list.forEach((m) => (names[m.meta.name] = (names[m.meta.name] || 0) + 1));
    list.forEach((m) => {
      m.label = cap(m.meta.name);
      if (names[m.meta.name] > 1) {
        const suffix = m.projects.map((p) => p.dir.split("/").pop()).find((d) => /-synthesized$/.test(d));
        m.label += suffix ? " (synthesized)" : "";
      }
    });
    return list.sort((a, b) => b.meta.states - a.meta.states);
  }
  function renderTabs(s) {
    const ms = models(s);
    if (!ms.length) { $("#tabs").innerHTML = ""; return; }
    if (!currentModel || !ms.find((m) => m.key === currentModel)) {
      const pick = ms.find((m) => m.meta.factory && m.meta.graph) || ms.find((m) => m.meta.graph) || ms[0];
      currentModel = pick.key;
    }
    $("#tabs").innerHTML = ms.map((m) => `<button class="tab${quiet(m.meta.repo)}" type="button" ${tag(m.meta.repo)} data-key="${m.key}" aria-pressed="${m.key === currentModel}">${esc(m.label)}<span>${nf.format(m.meta.states)}</span></button>`).join("");
    $("#tabs").querySelectorAll(".tab").forEach((b) => b.addEventListener("click", () => selectModel(b.dataset.key)));
    const cur = ms.find((m) => m.key === currentModel);
    if (cur.meta.graph && cosmos.key !== currentModel) cosmos.show(currentModel, cur.meta);
    else if (!cur.meta.graph) $("#caption").innerHTML = `<div class="t">${esc(cap(cur.meta.name))}</div><div class="m">TLC is drawing this state graph…</div>`;
    if (cosmos.key === currentModel && cosmos.bug?.b && $("#bugcard").classList.contains("show")) cosmos.bugCard(cosmos.bug.b);
  }
  function selectModel(key) {
    currentModel = key;
    document.querySelectorAll("#tabs .tab").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.key === key)));
    const m = models(state).find((x) => x.key === key);
    if (m?.meta.graph) cosmos.show(key, m.meta);
  }

  // ---------- lanes ----------
  // A wait's label sits over the middle of its dashes. Near either end of a
  // lane, as on a phone, it's moved in so it stays on the card. Offsets are
  // read, not rectangles, since a segment is scaled while it draws in.
  function fitWaits() {
    document.querySelectorAll("#lanes .track").forEach((track) => {
      const labels = [...track.querySelectorAll(".seg.people .wait")].map((label) => {
        const seg = label.parentElement;
        const mid = seg.offsetLeft + seg.offsetWidth / 2, half = label.offsetWidth / 2;
        const shift = Math.max(0, half - mid) - Math.max(0, mid + half - track.clientWidth);
        label.style.transform = shift ? `translateX(calc(-50% + ${shift.toFixed(1)}px))` : "";
        return { label, from: mid + shift - half, to: mid + shift + half, weight: (label.dataset.open ? 1e12 : 0) + Number(label.dataset.secs) };
      });
      // Where two labels would overlap, the wait that's still open keeps
      // its label, or else the longer one. The other is in its dashes' title.
      const kept = [];
      labels.sort((a, b) => b.weight - a.weight).forEach((l) => {
        const clear = kept.every((k) => l.to + 4 <= k.from || l.from >= k.to + 4);
        l.label.style.visibility = clear ? "" : "hidden";
        if (clear) kept.push(l);
      });
    });
  }
  window.addEventListener("resize", fitWaits);
  // On a phone a lane scaled to the longest one is a speck, so each fills
  // its own card there, and lanes are drawn again when the width crosses over.
  const NARROW = matchMedia("(max-width: 560px)");
  NARROW.addEventListener("change", () => { delete seen.lanes; if (state) render(state); });

  let lanesShown = false;
  function renderLanes(all) {
    const box = $("#lanes");
    if (!all.length) { box.innerHTML = `<p class="skeleton">No issues yet.</p>`; return; }
    const first = (i) => (i.repo === state.repo ? 0 : 1);
    const open = all.filter((i) => i.open).sort((a, b) => first(a) - first(b)), closed = all.filter((i) => !i.open);
    const issues = lanesAll ? open.concat(closed) : open.concat(closed.slice(0, Math.max(0, 4 - open.length + 1)));
    // A list that didn't come is empty, so one issue can't stop the rest (#430).
    issues.forEach((i) => { i.spans ||= []; i.events ||= []; });
    const hidden = all.length - issues.length;
    const FOLD = 11; // a wait on people takes this share of the widest lane's factory time
    const maxFactory = Math.max(...issues.map((i) => i.spans.filter((s) => s.who !== "people").reduce((a, s) => a + (T(s.to) - T(s.from)) / 1000, 0)), 60);
    const unitsOf = (sp) => (sp.who === "people" ? FOLD : Math.max(0.6, ((T(sp.to) - T(sp.from)) / 1000 / maxFactory) * 100));
    const widest = Math.max(...issues.map((i) => i.spans.reduce((a, sp) => a + unitsOf(sp), 0)), 1);
    const stageChip = {
      merged: `<span class="chip holds"><i></i>merged</span>`, gate: `<span class="chip ci pulse"><i></i>CI's gate</span>`,
      building: `<span class="chip factory pulse"><i></i>building</span>`, asking: `<span class="chip people"><i></i>asking</span>`,
      ratifying: `<span class="chip people"><i></i>awaiting ratification</span>`, review: `<span class="chip bug"><i></i>needs a person</span>`,
      queued: `<span class="chip factory"><i></i>queued</span>`, closed: `<span class="chip"><i></i>closed</span>`,
    };
    box.innerHTML = issues.map((is) => {
      let acc = 0, segs = "", marks = "";
      const at = [], own = Math.max(is.spans.reduce((a, sp) => a + unitsOf(sp), 0), 1);
      is.spans.forEach((sp, k) => {
        const w = (unitsOf(sp) / (NARROW.matches ? own : widest)) * 100;
        const secs = (T(sp.to) - T(sp.from)) / 1000;
        const cls = `seg ${sp.who}${sp.open ? " open" : ""}`;
        const inner = sp.who === "people" ? `<span class="wait" data-secs="${Math.round(secs)}"${sp.open ? ` data-open="1"` : ""}>${sp.open ? "waiting " : ""}${dur(secs)}</span>` : "";
        segs += `<div class="${cls}" style="width:${w.toFixed(3)}%;transition-delay:${k * 90}ms" title="${esc(sp.who === "people" ? "Waiting on a person" : sp.who === "ci" ? "CI's gate" : "The factory working")} · ${dur(secs)}">${inner}</div>`;
        at.push(acc);
        acc += w;
      });
      at.push(acc);
      is.events.forEach((e, k) => {
        const left = at[Math.min(k, at.length - 1)];
        const cls = e.who === "person" ? "person" : e.kind === "merged" ? "merged" : e.kind === "failed" ? "failed" : "factory";
        const who = e.who === "person" ? `@${e.by}` : "Invariant";
        marks += `<span class="mark ${cls}" style="left:${left.toFixed(3)}%" title="${esc(stamp(e.at))} · ${esc(who)} ${esc(e.text)}"></span>`;
      });
      const chips = [
        is.language ? `<span class="chip">${esc(langName[is.language] || is.language)}</span>` : "",
        is.amends ? `<span class="chip">amends ${esc(is.amends)}</span>` : "",
        laneChip(is, stageChip),
      ].join("");
      return `<article class="lane${quiet(is.repo)}" ${tag(is.repo)}>
        <div class="lane-head"><span class="no">${esc(ref(is.repo, is.number))}</span><span class="title">${esc(is.title)}</span><span class="chips">${chips}</span></div>
        <div class="track">${segs}${marks}</div>
        <div class="lane-foot"><span>factory <b>${dur(is.factorySeconds)}</b></span><span class="p">waiting on people <b>${dur(is.peopleSeconds)}</b></span><span><b>${is.peopleComments}</b> comment${is.peopleComments === 1 ? "" : "s"} from people</span>${is.questions ? `<span><b>${is.questions}</b> question${is.questions === 1 ? "" : "s"} asked</span>` : ""}${is.statements ? `<span><b>${is.statements}</b> statements</span>` : ""}${is.spendUSD ? `<span>agents <b>$${is.spendUSD.toFixed(2)}</b></span>` : ""}${is.gateRuns ? `<span><b>${is.gateRuns}</b> gate run${is.gateRuns === 1 ? "" : "s"}</span>` : ""}${is.pr ? `<span>pull request <b>${esc(ref(is.repo, is.pr))}</b></span>` : ""}</div>
      </article>`;
    }).join("");
    if (hidden > 0 || lanesAll) {
      box.insertAdjacentHTML("beforeend", `<div class="more"><button class="btn" type="button" id="lanesmore">${lanesAll ? "Show fewer" : `Show ${hidden} more`}</button></div>`);
      $("#lanesmore").addEventListener("click", () => { lanesAll = !lanesAll; delete seen.lanes; render(state); });
    }
    fitWaits();
    if (lanesShown || REDUCED) box.classList.add("shown");
    else {
      const io = new IntersectionObserver((es) => {
        if (es[0].isIntersecting) { requestAnimationFrame(() => box.classList.add("shown")); lanesShown = true; io.disconnect(); }
      }, { threshold: 0.15 });
      io.observe(box);
    }
  }

  // laneChip is what a lane says of its issue: what the factory is doing
  // with it, while a step runs on it, before it has posted anything; what a
  // plan's issue waits on, its open step; that the factory has stopped on
  // it; or that a person finished what the factory built (#948, #896).
  // Otherwise it's its stage.
  function laneChip(is, stageChip) {
    if (is.stage === "merged" && is.byHand) return `<span class="chip holds"><i></i>merged, finished by hand</span>`;
    if (!is.open) return stageChip[is.stage] || "";
    if (is.waiting?.kind === "stopped") return `<span class="chip bug"><i></i>stopped: a person repairs it</span>`;
    if (is.plan) return `<span class="chip ${planTone(is.plan)}"><i></i>${esc(planWords(is))}</span>`;
    if (is.waits) return `<span class="chip factory"><i></i>waiting for Codex's turn</span>`;
    if (is.doing && DOING[is.doing] && !["merged", "gate", "review", "asking", "ratifying"].includes(is.stage)) return `<span class="chip factory pulse"><i></i>${DOING[is.doing]}</span>`;
    return stageChip[is.stage] || "";
  }
  const DOING = { formalizing: "drafting", answering: "drafting again", building: "building", "waiting for checks": "waiting for checks", ratifying: "committing the ratification" };
  // planWords says where a plan of issues stands, on its own issue: its
  // open step and that step's state, which is what it waits on.
  function planWords(is) {
    const p = is.plan;
    if (p.done) return "plan done: every issue merged";
    if (!p.issue) return "plan ratified: no step opened yet";
    const of = `step ${p.step}${p.steps ? ` of ${p.steps}` : ""}, ${ref(is.repo, p.issue)}`;
    const state = p.waiting === "stopped" ? "is stopped" : p.stage === "review" || p.waiting ? "needs a person"
      : { queued: "is queued", asking: "is asking", ratifying: "awaits ratification", building: "is building", gate: "waits for CI's gate", merged: "merged", closed: "closed without a merge" }[p.stage] || "";
    return state ? `${of}, ${state}` : of;
  }
  const planTone = (p) => (p.done ? "holds" : p.stage === "review" || p.waiting ? "people" : "factory");

  // ---------- projects ----------
  // A proposal's reader evidence: its checked chart, its note and a link to
  // the evidence page. A project's chart is in its row's tile (#675).
  function readerEvidence(p) {
    const r = p.reader;
    if (!r) return '<p class="reader-note">This legacy snapshot has no reader evidence. Waiting for a receipt refresh.</p>';
    // A chart people read: the poster where there is one, which the
    // complete evidence image, shrunk to a card, never is (#784).
    const image = r.status !== "chart" ? ""
      : p.posters ? `<a href="${esc(r.page)}"><picture><source media="(prefers-reduced-motion: reduce)" srcset="${esc(p.posters.still)}"><img class="reader-poster" src="${esc(p.posters.animated)}" alt="Checked state chart for ${esc(p.name)}" loading="lazy"></picture></a>`
      : r.svg ? `<a href="${esc(r.page)}"><img class="reader-image" src="${esc(r.svg)}" alt="Checked reader chart and complete report for ${esc(p.name)}" loading="lazy"></a>` : "";
    return `<div class="reader-evidence">${image}<p class="reader-note">${esc(r.message)}</p>${r.status !== "chart" ? readerDetails(r) : ""}
      <a href="${esc(r.page)}">Read model evidence</a>
      <p class="fp">Receipt commit <code>${esc(r.commit)}</code></p></div>`;
  }

  function comparisonDiagnostic(p) {
    const r = p.reader;
    return r && (r.status !== "chart" || r.message.startsWith("Comparison unavailable:"))
      ? `<p class="reader-note">${esc(p.name)} (${esc(p.dir)}): ${esc(r.message)}</p>${readerDetails(r)}` : "";
  }

  function readerDetails(r) {
    return `<details data-reader-page="${esc(r.page)}"><summary>Complete sources and checked evidence</summary><p><a href="${esc(r.page)}">Read model evidence</a></p><div class="reader-record"></div></details>`;
  }

  // Cards read the same validated, immutable explanation as the script-free
  // page. Copy only literal text, never markup or image links from evidence.
  const readerPages = new Map();
  function loadReaderDetails(root) {
    const live = new Set([...document.querySelectorAll("details[data-reader-page]")].map((el) => el.dataset.readerPage));
    for (const page of readerPages.keys()) if (!live.has(page)) readerPages.delete(page);
    root.querySelectorAll("details[data-reader-page]").forEach((details) => {
      const page = details.dataset.readerPage;
      if (!/^\/reader\/[0-9a-f]{64}\.html(?:\?h=[0-9a-f]{16})?$/.test(page)) return;
      if (!readerPages.has(page)) {
        readerPages.set(page, fetch(page).then((r) => {
          if (!r.ok) throw new Error("Evidence unavailable");
          return r.text();
        }).then((html) => {
          const doc = new DOMParser().parseFromString(html, "text/html");
          return Array.from(doc.querySelectorAll("[data-reader-details]")).flatMap((fold) =>
            Array.from(fold.children).filter((el) => el.tagName !== "SUMMARY").map((el) => ({pre: el.tagName === "PRE", text: el.textContent})));
        }).catch(() => { readerPages.delete(page); return []; }));
      }
      readerPages.get(page).then((records) => {
        if (!details.isConnected) return;
        const target = details.querySelector(".reader-record");
        target.replaceChildren(...records.map((record) => {
          const el = document.createElement(record.pre ? "pre" : "p");
          el.textContent = record.text;
          el.style.whiteSpace = "pre-wrap";
          el.style.overflowWrap = "anywhere";
          return el;
        }));
      });
    });
  }

  // Projects whose models are identical share a row, in the order they
  // come: the examples, then Invariant's own parts, then other repositories.
  function modelRows(ps, primary) {
    const rows = [], at = new Map();
    for (const p of ps) {
      const key = `${p.repo}\u0000${p.model}`;
      let row = at.get(key);
      if (!row) {
        const top = (p.dir || "").split("/")[0];
        const group = p.repo && p.repo !== primary ? short(p.repo) : top === "examples" ? "Examples" : top === "factory" ? "Invariant's own parts" : "Projects";
        row = { key, group, ps: [] };
        at.set(key, row);
        rows.push(row);
      }
      row.ps.push(p);
    }
    return rows;
  }
  const baseName = (name) => cap((name || "").replace(/\s*\([^)]*\)\s*$/, ""));
  const variant = (p) => {
    const m = /\(([^)]*)\)\s*$/.exec(p.name || "");
    return m ? m[1] : langName[p.language] || p.language;
  };
  // How much of the model's states each conformance check visited (#802), as
  // short text: "2/5 states (40%)", or "coverage unknown". The fractions and
  // truncated percentages are the server's, made from checked integers, since
  // a JavaScript number can't hold every count. One check gives its share
  // alone; several are named by invocation, each once, and never added up.
  function coverageShares(p) {
    const rows = [], seen = new Set();
    for (const c of p.coverage || []) {
      const name = c.invocation || (c.target || "").replace(/^[^#]*#/, "").replace(/@.*$/, "") || c.source;
      const share = c.status === "unknown" ? "coverage unknown" : `${c.fraction} states (${c.percent})`;
      // An application's invocation and the component check made from it
      // say the same thing.
      const key = `${name}\u0000${share}\u0000${c.checked}`;
      if (!seen.has(key)) { seen.add(key); rows.push({ name, share }); }
    }
    return rows.length === 1 ? rows[0].share : rows.map((r) => `${r.name}: ${r.share}`).join("; ");
  }
  // Whether a passing check was sampled and the assurance doesn't say so, as
  // a proved project's doesn't: then it's said beside the result.
  const sampledBeside = (p) => !/sampled/.test(p.assurance || "") && !!p.coverage?.some((c) => c.checked && c.sampled);
  function bugReplayLabel(p) {
    return p.bugs.map((b) => `${b.name}: ${bugReplayDetail(b)}`).join("; ");
  }

  function bugReplayDetail(b) {
    const overall = `${b.replay_status?.label || "not replayed: not classified"}${b.replay_message ? ": " + b.replay_message : ""}`;
    const invocations = (b.application_replays || []).map(({key, evidence}) =>
      `application replay ${key.target} · ${key.check} · ${key.id}: ${evidence.status}${evidence.message ? ": " + evidence.message : ""}`);
    return [overall, ...invocations].join("; ");
  }

  function codeEvidence(p) {
    if (p.coverage?.length) {
      const lead = p.assurance === "proved" ? `${p.verified} function${p.verified === 1 ? "" : "s"} proved`
        : p.assurance === "tested in every state" ? "every state reached" : "";
      return [lead, coverageShares(p)].filter(Boolean).join(" · ");
    }
    if (p.assurance === "proved") return `${p.verified} function${p.verified === 1 ? "" : "s"} proved`;
    if (p.assurance === "tested in every state") return "every state reached";
    if (p.assurance === "tested") return `${nf.format(p.visited || 0)}/${nf.format(p.states)} states run`;
    return "code unchecked";
  }
  const provOf = (p) => p.ratified ? `@${p.ratified.by} on ${ref(p.repo, p.ratified.issue)}${p.ratified.previous ? `, amending ${p.ratified.previous}` : ""}`
    : p.decision ? `${p.decision}, by hand` : "";
  // Who ratified a row's models, each person and amendment once: "@gitdek
  // on #65, #51 and #50, amending D-0027".
  function provenance(ps) {
    const by = new Map(), hand = new Set();
    for (const p of ps) {
      if (p.decision && !p.ratified) { hand.add(p.decision); continue; }
      if (!p.ratified) continue;
      const k = `${p.ratified.by}\u0000${p.ratified.previous || ""}`;
      if (!by.has(k)) by.set(k, { who: p.ratified.by, previous: p.ratified.previous, issues: [] });
      by.get(k).issues.push(esc(ref(p.repo, p.ratified.issue)));
    }
    const and = (xs) => xs.length < 2 ? xs.join("") : `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`;
    const parts = [...by.values()].map((r) => `<b>@${esc(r.who)}</b> on ${and(r.issues)}${r.previous ? `, amending ${esc(r.previous)}` : ""}`);
    const said = parts.length ? `Ratified by ${parts.join("; ")}` : "";
    const hands = hand.size ? `Ratified in <b>${[...hand].map(esc).join(", ")}</b>, by hand` : "";
    return [said, hands].filter(Boolean).join(". ") || "Hand-built, before the factory";
  }
  // The row's tile: its poster, framed to the chart, for a checked reader
  // chart, or else why there's none, with the model's size. A tile never
  // stands a raw graph in for a reader chart (D-0353); that stays the
  // separately labeled detail.
  const NO_CHART = { missing_view: "No saved view at this receipt", too_large: "Too many states to chart", smaller_bound: "Smaller-bound chart", paths_only: "Paths only" };
  function tile(p, title) {
    const r = p.reader;
    if (r && (r.status === "smaller_bound" || r.status === "paths_only")) {
      const label = NO_CHART[r.status];
      return `<a class="tile none" href="${esc(r.page)}" title="${esc(r.message)}" aria-label="${esc(title)}: ${esc(label)}. Open its scoped evidence page."><span class="none-head">${esc(label)}</span><span class="none-n">${nf.format(p.states)}</span><span class="none-l">original checked states</span><span class="none-why">Original and display scope in evidence</span></a>`;
    }
    if (r && r.status === "chart" && p.poster) {
      const src = REDUCED ? p.poster.still : p.poster.animated;
      return `<a class="tile chart" href="${esc(r.page)}" data-peek="${esc(src)}" data-name="${esc(title)}" title="${esc(r.message)}" aria-label="${esc(title)}: checked state chart. Open its evidence page.">
        <img src="${esc(src)}" alt="" loading="lazy" decoding="async">
        <span class="tag">State chart</span><span class="zoom" aria-hidden="true">${ICON_ZOOM}</span></a>`;
    }
    const why = r ? NO_CHART[r.status] || "No checked chart at this receipt" : "No reader evidence yet";
    const body = `<span class="none-head">No reader chart</span>${p.receiptMissing ? "" : `<span class="none-n">${nf.format(p.states)}</span><span class="none-l">checked states</span>`}<span class="none-why">${esc(why)}</span>`;
    return r ? `<a class="tile none" href="${esc(r.page)}" title="${esc(r.message)}" aria-label="${esc(title)}: no reader chart. Open its evidence page.">${body}</a>`
      : `<div class="tile none">${body}</div>`;
  }
  const ICON_ZOOM = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/></svg>';

  function renderProjects(s) {
    // Each repository's receipts come from CI's gate on its own main, so the
    // label names that commit of each repository in view (#948).
    const from = (s.repos || []).filter((r) => r.receipts && inScope(r.name));
    const each = from.map((r) => `${esc(r.short)}'s <code>${esc(r.receipts.sha.slice(0, 7))}</code>`);
    $("#receipts").innerHTML = !from.length ? ""
      : from.length === 1 ? `Receipts from CI's gate on <code>${esc(from[0].receipts.sha.slice(0, 7))}</code>`
      : `Receipts from CI's gate on ${each.slice(0, -1).join(", ")} and ${each[each.length - 1]}`;
    const ps = s.projects.filter((p) => inScope(p.repo)).sort((a, b) => (a.repo === s.repo ? 0 : 1) - (b.repo === s.repo ? 0 : 1) || (a.repo || "").localeCompare(b.repo || "") || (a.dir || "").localeCompare(b.dir || ""));
    if (pview === "table") return renderTable(s, ps);
    $("#projects").className = "models";
    let group = "";
    $("#projects").innerHTML = modelRows(ps, s.repo).map((row) => {
      const p = row.ps[0], title = baseName(p.name);
      const head = row.group !== group ? `<h4 class="group">${esc(row.group)}</h4>` : "";
      group = row.group;
      const same = (f) => row.ps.every((q) => f(q) === f(p));
      const tally = (q) => `${q.bugs.filter((b) => b.caught).length}/${q.bugs.length}`;
      const caught = p.bugs.filter((b) => b.caught).length;
      const facts = p.receiptMissing ? `<p class="prov">Receipt unavailable</p>` : `<dl class="facts">
          <div><dt>States</dt><dd>${nf.format(p.states)}</dd></div>
          <div><dt>Statements</dt><dd>${p.statements.length}</dd></div>
          ${same(tally) ? `<div><dt>Bugs caught</dt><dd class="${caught === p.bugs.length ? "holds" : ""}">${tally(p)}</dd></div>` : ""}
        </dl>`;
      const prov = provenance(row.ps);
      const chips = row.ps.map((q) => {
        const assure = q.assurance === "proved" ? "proved" : q.assurance === "tested in every state" ? "every" : q.assurance === "tested" || q.assurance === "tested (sampled)" ? "tested" : "unchecked";
        const label = q.receiptMissing ? "receipt unavailable" : q.assurance;
        const tip = [q.dir, q.fingerprint ? q.fingerprint.slice(0, 19) : "", provOf(q)].filter(Boolean).join(" · ");
        const href = q.reader ? q.reader.page : "";
        const pass = sampledBeside(q) ? "passed (sampled)" : "passed";
        const inner = `<span class="lang ${esc(q.language)}">${esc(variant(q))}</span><span class="assure ${assure}">${esc(label)}</span>${q.receiptMissing ? "" : `<span class="ev">${esc(codeEvidence(q))}</span>${same(tally) ? "" : `<span class="ev">${esc(tally(q))} bugs</span>`}<span class="${q.passed ? "ok" : "bad"}">${q.passed ? pass : "failed"}</span>`}`;
        return `<li>${href ? `<a class="impl" href="${esc(href)}" title="${esc(tip)}">${inner}</a>` : `<span class="impl" title="${esc(tip)}">${inner}</span>`}${q.receiptMissing || !q.bugs.length ? "" : `<span class="ev">Bug replay: ${esc(bugReplayLabel(q))}</span>`}${comparisonDiagnostic(q)}</li>`;
      }).join("");
      return `${head}<article class="model${quiet(p.repo)}" ${tag(p.repo)}>
        ${tile(p, title)}
        <div class="model-body">
          <div class="model-head"><h3>${esc(title)}</h3><p class="dir">${p.repo && p.repo !== s.repo ? esc(short(p.repo)) + " · " : ""}${esc(p.dir)}${row.ps.length > 1 ? ` <span class="more">+${row.ps.length - 1}</span>` : ""}</p>${p.receiptMissing ? "" : `<button type="button" class="btn raw-graph side" data-model="${esc(p.model)}">Raw state graph detail</button>`}</div>
          ${facts}
          <p class="prov">${prov}</p>
          <ul class="impls" aria-label="Implementations">${chips}</ul>
        </div>
      </article>`;
    }).join("");
    loadReaderDetails($("#projects"));
    document.querySelectorAll("#projects .raw-graph").forEach((el) => {
      const go = () => { selectModel(el.dataset.model); $("#states").scrollIntoView({ behavior: REDUCED ? "auto" : "smooth" }); };
      el.addEventListener("click", go);
    });
  }

  // A chart tile frames the top of its poster's chart: its first states,
  // below the poster's own header, which ends above y = 124 at every size
  // (#665's layout), and across the middle of a wide poster.
  function frameTile(img) {
    const W = img.naturalWidth, tw = img.parentElement.clientWidth;
    if (!W || !tw) return;
    const shown = Math.min(W, Math.max(620, tw * 2.6)), k = tw / shown;
    img.style.width = `${W * k}px`;
    img.style.transform = `translate(${(-(W - shown) / 2) * k}px, ${-124 * k}px)`;
  }
  document.addEventListener("load", (e) => {
    if (e.target instanceof HTMLImageElement && e.target.closest(".tile.chart")) frameTile(e.target);
  }, true);
  window.addEventListener("resize", () => document.querySelectorAll(".tile.chart img").forEach(frameTile));

  // While a chart tile is hovered or focused, its poster shows whole beside
  // it; a click still follows the tile to the evidence page (#675). Touch
  // goes straight to the page.
  const peek = document.createElement("div");
  peek.className = "peek";
  peek.setAttribute("aria-hidden", "true");
  peek.innerHTML = '<img alt=""><p></p>';
  document.body.appendChild(peek);
  let peekTile = null, peekWait = 0, peekIntent = 0, peekArmed = null, scrolled = 0;
  function placePeek() {
    if (!peekTile) return;
    const img = peek.firstChild, m = 12, gap = 16, pad = 10, cap = 34;
    const box = peekTile.getBoundingClientRect(), vw = document.documentElement.clientWidth, vh = window.innerHeight;
    const nw = img.naturalWidth || 920, nh = img.naturalHeight || 1100;
    const k = Math.min(1, Math.min(600, vw - 2 * m - 2 * pad) / nw, (vh - 2 * m - 2 * pad - cap) / nh);
    const w = Math.round(nw * k), h = Math.round(nh * k), W = w + 2 * pad, H = h + 2 * pad + cap;
    img.style.width = `${w}px`;
    img.style.height = `${h}px`;
    let left = box.right + gap;
    if (left + W > vw - m) left = box.left - gap - W;
    if (left < m) left = Math.max(m, Math.min(vw - m - W, box.left));
    const top = Math.max(m, Math.min(box.top + box.height / 2 - H / 2, vh - m - H));
    peek.style.left = `${Math.round(left)}px`;
    peek.style.top = `${Math.round(top)}px`;
  }
  function showPeek(t) {
    clearTimeout(peekWait);
    if (peekTile === t) return;
    peekTile = t;
    const img = peek.firstChild;
    peek.lastChild.textContent = `${t.dataset.name} · click to open its evidence`;
    peek.classList.remove("on");
    const open = () => { if (peekTile !== t) return; placePeek(); requestAnimationFrame(() => peek.classList.add("on")); };
    if (img.getAttribute("src") !== t.dataset.peek) {
      img.onload = open;
      img.src = t.dataset.peek;
      if (img.complete && img.naturalWidth) open();
    } else open();
  }
  function hidePeek(now) {
    clearTimeout(peekWait);
    const go = () => { peekTile = null; peek.classList.remove("on"); };
    if (now) go(); else peekWait = setTimeout(go, 90);
  }
  // A mouse that moves onto a tile and rests opens its peek; one that only
  // crosses it, or a tile the page scrolls under a still pointer, doesn't.
  document.addEventListener("pointermove", (e) => {
    const t = e.target instanceof Element && e.target.closest(".tile.chart");
    if (!t || e.pointerType !== "mouse" || peekTile === t || peekArmed === t || performance.now() - scrolled < 250) return;
    clearTimeout(peekIntent);
    peekArmed = t;
    peekIntent = setTimeout(() => { peekArmed = null; showPeek(t); }, peekTile ? 0 : 120);
  });
  document.addEventListener("pointerout", (e) => {
    const t = e.target instanceof Element && e.target.closest(".tile.chart");
    if (t && !(e.relatedTarget instanceof Node && t.contains(e.relatedTarget))) { clearTimeout(peekIntent); peekArmed = null; hidePeek(false); }
  });
  document.addEventListener("focusin", (e) => {
    const t = e.target instanceof Element && e.target.closest(".tile.chart");
    if (t && t.matches(":focus-visible")) showPeek(t);
  });
  document.addEventListener("focusout", (e) => { if (e.target instanceof Element && e.target.closest(".tile.chart")) hidePeek(true); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") hidePeek(true); });
  window.addEventListener("scroll", () => { scrolled = performance.now(); clearTimeout(peekIntent); peekArmed = null; if (peekTile) hidePeek(true); }, { passive: true });
  window.addEventListener("resize", () => { if (peekTile) hidePeek(true); });

  // ---------- road ----------
  let roadShown = false;
  function renderRoad(slices) {
    const words = { done: "done", now: "in progress", proposed: "proposed", planned: "planned", later: "later" };
    const road = $("#road");
    road.innerHTML = `<div class="rail"></div><div class="fill"></div><div class="train"></div>` + slices.map((s) => `
      <div class="stop ${s.status}" title="${esc(s.detail || s.title)}">
        <div class="dot">${s.status === "done" ? "✓" : ""}</div>
        <div class="id">${s.id === "Later" ? "Later" : `Slice ${esc(s.id)}`}</div>
        <div class="tt">${esc(s.title)}</div>
        <div class="st">${words[s.status] || esc(s.status)}</div>
      </div>`).join("");
    const go = () => {
      const now = road.querySelector(".stop.now") || [...road.querySelectorAll(".stop.done")].pop();
      if (!now) return;
      const x = now.offsetLeft + 13;
      road.querySelector(".fill").style.width = `${x}px`;
      road.querySelector(".train").style.left = `${x}px`;
      // The road is wider than most screens and hides its scrollbar, so bring
      // the current slice into view instead of leaving it past the edge (#430).
      road.scrollTo({ left: Math.max(0, now.offsetLeft - (road.clientWidth - now.offsetWidth) / 2), behavior: REDUCED ? "auto" : "smooth" });
    };
    if (roadShown || REDUCED) return go();
    const io = new IntersectionObserver((es) => { if (es[0].isIntersecting) { roadShown = true; setTimeout(go, 150); io.disconnect(); } }, { threshold: 0.3 });
    io.observe(road);
  }

  // ---------- who builds what ----------
  function renderWho(s) {
    const w = s.who, proposed = s.decisions.status.proposed || 0;
    const people = `<svg class="glyph" viewBox="0 0 56 56" aria-hidden="true" style="color:var(--people)"><circle cx="28" cy="28" r="24" fill="none" stroke="currentColor" stroke-opacity=".35" stroke-width="2"/>
      <path d="M17 29 L25 37 L40 20" fill="none" stroke="currentColor" stroke-width="4" stroke-linecap="round" stroke-linejoin="round" stroke-dasharray="40" stroke-dashoffset="40">
      ${REDUCED ? "" : `<animate attributeName="stroke-dashoffset" values="40;0;0;40" keyTimes="0;.25;.85;1" dur="4s" repeatCount="indefinite"/>`}</path></svg>`;
    const proves = `<svg class="glyph" viewBox="-30 -30 60 60" aria-hidden="true" style="color:var(--ink)"><circle r="21" fill="none" stroke="currentColor" stroke-opacity=".25" stroke-width="2"/>
      <g><circle cx="21" cy="0" r="4.5" fill="currentColor"/>${REDUCED ? "" : `<animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="6s" repeatCount="indefinite"/>`}</g>
      <circle r="8" style="fill:var(--accent)"/></svg>`;
    const agent = `<svg class="glyph" viewBox="0 0 56 56" aria-hidden="true" style="color:var(--agent)"><path d="M20 16 L9 28 L20 40 M36 16 L47 28 L36 40" fill="none" stroke="currentColor" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>
      <rect x="26" y="19" width="4" height="18" rx="1" fill="currentColor">${REDUCED ? "" : `<animate attributeName="opacity" values="1;1;0;0" keyTimes="0;.5;.5;1" dur="1.1s" repeatCount="indefinite"/>`}</rect></svg>`;
    $("#who").innerHTML = `
      <div class="col people">${people}<h3>@gitdek decides</h3><p>What must be true, every fork the factory can't settle, and every requirement.</p>
        <ul><li><b>${w.ratified}</b>decisions ratified</li><li><b>${w.answered}</b>questions answered on issues</li><li><b>${w.ratifications}</b>proposals ratified on issues</li></ul></div>
      <div class="col proves">${proves}<h3>Invariant proves</h3><p>Code proved or tested against what was ratified, merged only when CI's gate passes on the exact commit.</p>
        <ul><li><b>${w.merged}</b>pull requests merged</li><li><b>${w.built}</b>ratified statements it built against</li><li><b>${w.botCommits}</b>commits by its own bot</li>${w.itself ? `<li class="itself"><b>${w.itself}</b>part${w.itself === 1 ? "" : "s"} of itself it proves: the rules its factory runs on</li>` : ""}</ul></div>
      <div class="col agent">${agent}<h3>Agents build</h3><p>The machinery: the gate, the verifiers, the GitHub plumbing, the prompts, the docs, and this page. Any coding agent, working with @gitdek.</p>
        <ul><li><b>${w.logged}</b>calls made and logged as they built</li><li><b>${w.slices}</b>slices built</li><li><b>${proposed}</b>proposal${proposed === 1 ? "" : "s"} waiting on @gitdek</li></ul></div>`;
  }

  // ---------- decisions ----------
  function renderDecisions(d, name) {
    if (!d.total) {
      $("#decisions").innerHTML = `<p class="muted">No decisions are recorded in ${esc(name || "this repository")} yet. They show here once it keeps a journal in <code>decisions/journal</code>.</p>`;
      return;
    }
    const st = d.status || {};
    const parts = [["ratified", st.ratified || 0, "ratified by @gitdek"], ["decided", st.decided || 0, "decided by an agent"], ["proposed", st.proposed || 0, "proposed"]];
    const total = Math.max(1, d.total);
    const doors = { "one-way": "◆ one-way", "two-way": "◇ two-way" };
    $("#decisions").innerHTML = `<div class="bar">${parts.map(([k]) => `<span class="${k}" data-w="${((st[k] || 0) / total) * 100}"></span>`).join("")}</div>
      <div class="barkey">${parts.map(([k, n, l]) => `<span><i class="${k}"></i><b>${n}</b> ${l}</span>`).join("")}</div>
      <ol class="dlist">${d.latest.map((x) => `<li><span class="id">${esc(x.id)}</span>
        <span class="meta"><span class="st ${esc(x.status)}">${esc(x.status)}</span><span>${esc(doors[x.door] || x.door)}</span><span>${esc(x.date)}</span></span>
        <span class="txt">${esc(x.text)}</span></li>`).join("")}</ol>`;
    requestAnimationFrame(() => document.querySelectorAll("#decisions .bar span").forEach((el) => (el.style.width = `${el.dataset.w}%`)));
    document.querySelectorAll("#decisions .dlist li").forEach((li) => li.addEventListener("click", () => li.classList.toggle("open-text")));
  }

  // ---------- the decision graph ----------
  // Every decision in the journal on one spiral arm, the oldest at its center
  // and the newest at its end, with every edge the journal records between
  // two of them. Choosing one shows its words and who made the call, and
  // lights up what rests on it, as `invariant decisions dependents` lists it.
  const dgraph = {
    box: $("#dgraph"), map: $("#dmap"), card: $("#dcard"),
    g: null, byId: new Map(), pos: new Map(), known: new Set(), fresh: new Set(),
    chosen: "", width: 0, shown: REDUCED,
    init() {
      new ResizeObserver(() => {
        if (!this.g || this.map.clientWidth === this.width) return;
        clearTimeout(this.rt);
        this.rt = setTimeout(() => this.draw(), 120);
      }).observe(this.map);
      // The spiral unwinds, oldest first, the first time it's seen.
      if (!this.shown) {
        const io = new IntersectionObserver((es) => {
          if (!es[0].isIntersecting || !this.g) return;
          this.shown = true;
          $("svg", this.map)?.classList.add("shown");
          io.disconnect();
        }, { threshold: 0.1 });
        io.observe(this.map);
      }
      const pick = (el) => this.choose(el && el.dataset.id !== this.chosen ? el.dataset.id : "");
      this.map.addEventListener("click", (e) => pick(e.target.closest(".dn")));
      this.map.addEventListener("keydown", (e) => {
        const el = e.target.closest(".dn");
        if (!el) return;
        // The graph is one tab stop, and the arrows walk the journal from
        // there: a decision each way, or to its first or last.
        const all = [...this.map.querySelectorAll(".dn")], at = all.indexOf(el);
        const to = { ArrowRight: at + 1, ArrowDown: at + 1, ArrowLeft: at - 1, ArrowUp: at - 1, Home: 0, End: all.length - 1 }[e.key];
        if (to !== undefined) {
          e.preventDefault();
          const next = all[Math.max(0, Math.min(all.length - 1, to))];
          this.stop(next.dataset.id);
          next.focus();
          return;
        }
        if (e.key !== "Enter" && e.key !== " ") return;
        e.preventDefault();
        pick(el);
      });
      this.card.addEventListener("click", (e) => {
        const b = e.target.closest("[data-dg]");
        if (b) this.choose(b.dataset.dg);
      });
    },
    update(g, repo = "") {
      // Another repository's journal numbers its decisions from D-0001 too,
      // so none of its decisions is new to a graph it replaces (#773).
      if (repo !== this.repo) {
        this.repo = repo;
        this.known = new Set();
        this.chosen = this.stopped = "";
      }
      this.box.hidden = !g?.nodes?.length;
      if (this.box.hidden) return;
      // A decision that's new since the last graph arrives on its own.
      this.fresh = new Set(this.known.size ? g.nodes.filter((n) => !this.known.has(n.id)).map((n) => n.id) : []);
      g.nodes.forEach((n) => this.known.add(n.id));
      this.g = g;
      this.byId = new Map(g.nodes.map((n) => [n.id, n]));
      this.draw();
    },
    draw() {
      const g = this.g, N = g.nodes.length, f = (v) => v.toFixed(1);
      const W = (this.width = this.map.clientWidth || 320);
      // Decision k, from 1, sits s·k along an Archimedean spiral whose arms
      // are s apart, so each is about s from the decisions just before and
      // after it, and from its neighbors on the next arm.
      const pad = 24, turns = Math.sqrt(N / Math.PI);
      const s = Math.max(8, Math.min(64, (Math.min(W, 640) / 2 - pad) / turns));
      const R = s * turns, H = Math.ceil(2 * (R + pad)), cx = W / 2, cy = H / 2, dense = s < 30;
      const spot = (k) => {
        const t = Math.sqrt(4 * Math.PI * k), r = s * Math.sqrt(k / Math.PI);
        return [cx + r * Math.cos(t), cy + r * Math.sin(t)];
      };
      // What rests on a decision makes it a little bigger.
      const rb = Math.max(3, Math.min(6.5, s * 0.15));
      this.pos = new Map(g.nodes.map((n, i) => [n.id, [...spot(i + 1), rb * (1 + Math.min(0.7, Math.sqrt(n.dependents.length) * 0.12))]]));
      let arm = "";
      for (let k = 1; k <= N; k += 0.25) {
        const [x, y] = spot(k);
        arm += `${arm ? "L" : "M"}${f(x)} ${f(y)}`;
      }
      // An edge bends toward the center, the more the farther it reaches.
      const curve = ([x1, y1], [x2, y2]) => {
        const k = 1 - 0.5 * Math.min(1, Math.hypot(x2 - x1, y2 - y1) / (2 * R));
        return `M${f(x1)} ${f(y1)}Q${f(cx + ((x1 + x2) / 2 - cx) * k)} ${f(cy + ((y1 + y2) / 2 - cy) * k)} ${f(x2)} ${f(y2)}`;
      };
      const edges = g.edges.filter((e) => e.from !== e.to && this.pos.has(e.from) && this.pos.has(e.to))
        .sort((a, b) => (b.kind === "cites") - (a.kind === "cites"))
        .map((e) => `<path class="de ${esc(e.kind)}" data-from="${esc(e.from)}" data-to="${esc(e.to)}" d="${curve(this.pos.get(e.from), this.pos.get(e.to))}"><title>${esc(`${e.from} ${e.kind} ${e.to}`)}</title></path>`).join("");
      const nodes = g.nodes.map((n, i) => {
        const [x, y, r] = this.pos.get(n.id), q = r * 1.25;
        const dot = n.door === "one-way" ? `<path class="dot" d="M0 ${f(-q)}L${f(q)} 0L0 ${f(q)}L${f(-q)} 0Z"/>` : `<circle class="dot" r="${f(r)}"/>`;
        // Its number sits outward from the center.
        const a = Math.atan2(y - cy, x - cx), ca = Math.cos(a), sa = Math.sin(a), d = r + 5;
        const anchor = ca > 0.38 ? "start" : ca < -0.38 ? "end" : "middle";
        const ly = sa * d + (anchor !== "middle" ? 3.5 : sa > 0 ? 8.5 : -1.5);
        return `<g class="dn ${esc(n.status)}${this.fresh.has(n.id) ? " fresh" : ""}" data-id="${esc(n.id)}" transform="translate(${f(x)} ${f(y)})" style="--d:${Math.min(i * 8, 1200)}ms" tabindex="-1" role="button" aria-pressed="false" aria-label="${esc(`${n.id}, ${n.status}: ${n.says}`)}">`
          + `<title>${esc(`${n.id} · ${n.status} · ${n.says}`)}</title><circle class="hit" r="${f(Math.max(r + 4, Math.min(s / 2, 18)))}"/>${dot}`
          + `<text class="lbl" x="${f(ca * d)}" y="${f(ly)}" text-anchor="${anchor}">${esc(n.id.replace(/^D-0*(?=\d)/, ""))}</text></g>`;
      }).join("");
      this.map.innerHTML = `<svg class="${this.shown ? "shown" : ""}${dense ? " dense" : ""}" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="group" aria-label="${esc(`The decision graph: ${N} decisions, the oldest at the center`)}">`
        + `<path class="arm" d="${arm}"/><g class="edges">${edges}</g><g class="nodes">${nodes}</g><circle class="dhalo" r="0"/></svg>`;
      this.fresh = new Set();
      this.choose(this.chosen);
    },
    // stop makes one decision the graph's tab stop: the one given, else the
    // chosen one, else the stop it had, else the newest.
    stop(id) {
      const all = [...this.map.querySelectorAll(".dn")];
      const at = all.find((el) => el.dataset.id === id) || all.find((el) => el.dataset.id === this.chosen)
        || all.find((el) => el.dataset.id === this.stopped) || all[all.length - 1];
      all.forEach((el) => el.setAttribute("tabindex", el === at ? "0" : "-1"));
      this.stopped = at ? at.dataset.id : "";
    },
    choose(id) {
      const n = this.byId.get(id), svg = $("svg", this.map), lit = new Set(n ? n.dependents : []);
      this.chosen = n ? id : "";
      this.stop(this.chosen);
      if (svg) {
        svg.classList.toggle("choosing", !!n);
        svg.querySelectorAll(".dn").forEach((el) => {
          el.classList.toggle("chosen", el.dataset.id === this.chosen);
          el.classList.toggle("lit", lit.has(el.dataset.id));
          el.setAttribute("aria-pressed", String(el.dataset.id === this.chosen));
        });
        svg.querySelectorAll(".de").forEach((el) => el.classList.toggle("lit", lit.has(el.dataset.from) && (el.dataset.to === this.chosen || lit.has(el.dataset.to))));
        const halo = $(".dhalo", svg), p = this.pos.get(this.chosen);
        halo.classList.toggle("on", !!p);
        if (p) {
          halo.setAttribute("cx", p[0].toFixed(1));
          halo.setAttribute("cy", p[1].toFixed(1));
          halo.setAttribute("r", (p[2] + 5).toFixed(1));
        }
      }
      this.say(n);
    },
    say(n) {
      if (!n) {
        this.card.innerHTML = `<p class="hint">Choose a decision to read it, see who made the call, and light up what rests on it.</p>`;
        return;
      }
      const doors = { "one-way": "◆ one-way", "two-way": "◇ two-way" };
      const deps = n.dependents, who = n.who === "agent" ? "an agent" : n.who;
      const rests = deps.length ? `<b>${deps.length}</b> ${deps.length === 1 ? "decision rests" : "decisions rest"} on it:` : "Nothing in the journal rests on it yet.";
      this.card.innerHTML = `<div class="top"><span class="id">${esc(n.id)}</span><span class="ds ${esc(n.status)}">${esc(n.status)}</span><span>${esc(doors[n.door] || n.door)}</span><span>${esc(n.date)}</span>${who ? `<span>made by <b>${esc(who)}</b></span>` : ""}</div>
        <p class="txt">${esc(n.text)}</p>
        <div class="deps"><span>${rests}</span>${deps.map((d) => `<button type="button" data-dg="${esc(d)}">${esc(d)}</button>`).join("")}</div>`;
    },
  };

  // ---------- activity ----------
  const known = new Set();
  function renderActivity(items) {
    const first = known.size === 0;
    $("#activity").innerHTML = items.slice(0, 16).map((e, k) => {
      const key = `${e.repo}|${e.at}|${e.who}|${e.kind}|${e.text}`;
      const fresh = !known.has(key);
      known.add(key);
      let text;
      const on = esc(ref(e.repo, e.issue));
      if (e.who === "factory") text = `<span class="who">Invariant</span> ${esc(e.text)} on ${on}`;
      else if (e.who === "person") text = e.kind === "opened" ? `<span class="who">@${esc(e.by)}</span> opened ${on}` : `<span class="who">@${esc(e.by)}</span> ${esc(e.text)} on ${on}`;
      else if (e.who === "commit") text = `<span class="who">@${esc(e.by)}</span> committed <code>${esc(e.kind)}</code> ${esc(e.text)}`;
      else text = `<span class="who">CI</span> ${e.repo && e.repo !== state.repo ? esc(short(e.repo)) + "'s " : ""}${esc(e.text)}`;
      const style = fresh ? `style="animation-delay:${first ? k * 45 : 0}ms"` : `style="animation:none"`;
      return `<li class="${esc(e.who)} ${esc(e.kind)}${quiet(e.repo)}" ${tag(e.repo)} ${style}>${text}<span class="when" data-ago="${esc(e.at)}" title="${esc(stamp(e.at))}"></span></li>`;
    }).join("");
  }


  // ---------- scope: which repositories the page shows ----------
  let scope = "all", pview = "cards", lanesAll = false;
  try { scope = localStorage.getItem("invariant-scope") || "all"; pview = localStorage.getItem("invariant-pview") || "cards"; } catch (e) {}
  // An address can name the repository to show, as ?repo=ask3d, by its short
  // name or as owner/name, so each repository's view can be bookmarked and
  // shared. It's settled against the repositories once the snapshot comes
  // (#773).
  let asked = new URLSearchParams(location.search).get("repo");
  const inScope = (repo) => scope === "all" || !repo || repo === scope;
  // What a repository has established, in plain words: functions proved,
  // models checked and changes tested, never "projects" (#775).
  const many = (n, one, more) => `${Number(n).toLocaleString("en-US")} ${n === 1 ? one : more}`;
  function established(t, words = { proved: ["function", "functions"], models: ["model", "models"], tested: ["change", "changes"] }) {
    const parts = [];
    if (t.proved) parts.push(`${many(t.proved, ...words.proved)} proved`);
    if (t.models) parts.push(`${many(t.models, ...words.models)} checked`);
    if (t.tested) parts.push(`${many(t.tested, ...words.tested)} tested`);
    if (!t.proved && !t.models) parts.unshift(t.tested ? "nothing proved yet" : "nothing checked yet");
    return parts.join(" · ");
  }
  // The same, short enough for Show's choices.
  const briefly = (t) => established(t, { proved: ["", ""], models: ["", ""], tested: ["", ""] }).replace(/ {2}/g, " ");
  const shortOf = (s, name) => (s.repos || []).find((r) => r.name === name)?.short || name;
  // The decisions the page shows: Invariant's own, or the chosen
  // repository's, from its journal (#773).
  const decisionsOf = (s) => (scope === "all" || scope === s.repo ? s.decisions : (s.repos || []).find((r) => r.name === scope)?.decisions) || { total: 0, status: {}, who: {}, latest: [] };
  // The address names the repository the page shows, by its short name
  // unless another repository shares it, or none for everything (#773).
  function addressOf(v) {
    const repos = state?.repos || [], r = repos.find((x) => x.name === v), u = new URL(location.href);
    if (r) u.searchParams.set("repo", repos.filter((x) => x.short === r.short).length > 1 ? r.name : r.short);
    else u.searchParams.delete("repo");
    return u;
  }
  function address(push) {
    const u = addressOf(scope);
    if (u.href !== location.href) history[push ? "pushState" : "replaceState"](null, "", u);
  }
  // Back and forward move between the views the address named.
  addEventListener("popstate", () => {
    const v = new URLSearchParams(location.search).get("repo");
    setScope((state?.repos || []).find((r) => r.name === v || r.short === v)?.name || "all", false);
  });
  // Every item from a repository says which, so choosing one repository can
  // fade the others out. With everything shown, another repository's items
  // stay quieter than Invariant's own.
  const tag = (repo) => `data-repo="${esc(repo || "")}"`;
  const quiet = (repo) => (scope === "all" && repo && state && repo !== state.repo ? " aside" : "");
  // The big numbers, for the chosen repository alone.
  const totalsOf = (s) => (scope !== "all" && (s.repos || []).find((r) => r.name === scope)?.totals) || s.totals;
  // And their tiles, in the server's words.
  const tilesOf = (s) => (scope !== "all" && (s.repos || []).find((r) => r.name === scope)?.tiles) || s.tiles || [];
  let fading = 0, fades = [];
  // What a choice leaves out fades away, and what it brings back fades in,
  // by opacity alone: a blur on every element at once is the heaviest thing
  // the page asks of a browser (#781). Each fade is an animation the page
  // starts and lets end. A class that held a finished animation stayed on
  // every element it had touched until that part of the page was drawn
  // again, or the page was read again (#886).
  //
  // A fade names one end only, nothing, or where a fade away had got to.
  // The other end is whatever the element shows by its own rules at each
  // moment, so a card that has an entrance of its own comes in with both
  // together. Faded to the opacity it had when the fade began, a card
  // whose entrance began at nothing stayed unseen for the whole fade and
  // then appeared at once.
  function fade(el, away, from = 0) {
    try {
      return el.animate(away ? { opacity: 0 } : { opacity: from, offset: 0 },
        { duration: away ? 360 : 500, easing: away ? "ease" : "cubic-bezier(0.2, 0.8, 0.2, 1)", fill: away ? "forwards" : "none" });
    } catch (e) {
      // A browser that can't fade this way shows the change at once.
      return null;
    }
  }
  // What has faded away stays away until the page is drawn for the choice.
  // Then every such fade ends, so nothing drawn again, kept or brought back
  // by a second choice stays unseen.
  function endFades() {
    for (const a of fades) a.cancel();
    fades = [];
  }
  // The section a reader is in, and where its top is, so that it's there
  // again once the page is drawn for a choice: what's above it grows and
  // shrinks with what's shown, and moved the page thousands of pixels.
  function placeNow() {
    const under = $("#scope").getBoundingClientRect().bottom;
    const el = [...document.querySelectorAll("main > section")].find((s) => s.getClientRects().length && s.getBoundingClientRect().bottom > under + 1);
    return el ? { el, top: el.getBoundingClientRect().top } : null;
  }
  function keepPlace(place) {
    if (!place) return;
    // A section the choice leaves out gives its place to the one before it.
    let el = place.el, same = true;
    while (el && (el.tagName !== "SECTION" || !el.getClientRects().length)) { el = el.previousElementSibling; same = false; }
    if (!el) return;
    const under = $("#scope").getBoundingClientRect().bottom, box = el.getBoundingClientRect();
    // Its top goes back where it was. If that leaves it out of sight, since
    // it's shorter now, it starts under the bar.
    let by = same ? box.top - place.top : box.top - under;
    if (same && box.bottom - by < under + 40) by = box.top - under;
    if (Math.abs(by) >= 1) scrollBy(0, by);
  }
  // The scope settles before anything is drawn, so what each part last drew
  // for is the scope it drew: on the repository the address asked for, or on
  // everything when the page doesn't show the one chosen. The address follows
  // it.
  function settleScope(s) {
    const repos = s.repos || [];
    if (asked !== null) {
      scope = repos.find((r) => r.name === asked || r.short === asked)?.name || "all";
      asked = null;
      try { localStorage.setItem("invariant-scope", scope); } catch (e) {}
    }
    if (scope !== "all" && !repos.find((r) => r.name === scope)) scope = "all";
    address(false);
  }
  function setScope(v, push = true) {
    if (v === scope) return;
    const was = scope;
    scope = v;
    try { localStorage.setItem("invariant-scope", v); } catch (e) {}
    if (!state) return;
    address(push);
    markScope();
    // A choice made before the last one was drawn takes its place. What
    // had started to fade away for that one, and is shown again by this
    // one, comes back from where it had got to.
    clearTimeout(fading);
    const partly = new Map(fades.map((a) => [a.effect.target, getComputedStyle(a.effect.target).opacity]));
    endFades();
    const place = placeNow();
    // What the choice leaves out fades first. Then the page is drawn for it,
    // with the reader's section where it was, and what comes back fades in.
    // Only what's in sight fades: when nothing there leaves, the page is
    // drawn for the choice at once.
    const inSight = (el) => !el.closest(".resting");
    const draw = () => {
      render(state);
      endFades();
      keepPlace(place);
      if (REDUCED || was === "all") return;
      document.querySelectorAll("[data-repo]").forEach((el) => {
        if (el.dataset.repo && el.dataset.repo !== was && inSight(el)) fade(el, false, partly.get(el) || 0);
      });
    };
    const leaving = [...document.querySelectorAll("[data-repo]")].filter((el) => el.dataset.repo && !inScope(el.dataset.repo) && inSight(el));
    if (REDUCED || !leaving.length) return draw();
    fades = leaving.map((el) => fade(el, true)).filter(Boolean);
    fading = setTimeout(draw, 380);
  }
  // The bar says as much as fits its column, the same for every choice, so
  // no choice is cut off and choosing one never moves the bar. First what
  // each choice has established goes, from the end: tested, then checked,
  // then proved. Then the bar's own label and the words beside each count,
  // and last the dots. The page's column is 1,200 pixels at most and three
  // choices in full need more, so the last one was cut off, and choosing it
  // scrolled the bar sideways, out from under the pointer, where it stayed
  // (#886). What's left out is hidden, not removed, and each choice's
  // tooltip and its name for a screen reader keep the words in full. A bar
  // that still doesn't fit scrolls sideways, as before.
  let fitted = -1;
  function fitScope() {
    const nav = $("#scope"), all = [...nav.querySelectorAll(".est")].map((est) => ({ parts: [...est.querySelectorAll(".p")], then: est.querySelector(".then") }));
    const fits = () => nav.scrollWidth <= nav.clientWidth + 1;
    fitted = nav.clientWidth;
    nav.classList.remove("tight", "tighter");
    const most = Math.max(0, ...all.map((est) => est.parts.length));
    for (let drop = 0; drop <= most; drop++) {
      for (const { parts, then } of all) {
        const keep = Math.max(0, parts.length - drop);
        parts.forEach((p, i) => { p.hidden = i >= keep; });
        if (then) then.hidden = !keep;
      }
      if (fits()) return;
    }
    nav.classList.add("tight");
    if (!fits()) nav.classList.add("tighter");
  }
  // The fit is made again when the bar's width changes, and when the page's
  // fonts arrive, since they're wider or narrower than what stood in for
  // them.
  window.addEventListener("resize", () => { if ($("#scope").clientWidth !== fitted) fitScope(); });
  document.fonts?.addEventListener?.("loadingdone", fitScope);
  // The current choice is marked on the bar as it stands, at once. The page
  // under it is drawn a moment later, once what the choice leaves out has
  // faded, and until then the bar still marked the last choice (#886).
  function markScope() {
    for (const a of document.querySelectorAll("#scope a")) {
      if (a.dataset.scope === scope) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    }
  }
  // One listener hears every choice, so the bar's links can stay as they
  // are from one draw to the next. Each is a link to its view, so a click
  // that asks for a new tab or window is left to the browser.
  $("#scope").addEventListener("click", (e) => {
    const a = e.target.closest?.("a[data-scope]");
    if (!a || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    setScope(a.dataset.scope);
  });
  function renderScope(s) {
    const repos = s.repos || [];
    const nav = $("#scope");
    // The bar keeps a row's height until now, so nothing below it moves
    // when it fills (#855).
    nav.classList.remove("pending");
    if (repos.length < 2) { put(nav, ""); return; }
    const openIn = (name) => s.issues.filter((i) => i.open && (!name || i.repo === name)).length;
    // What needs a person there now, which is what a choice is most often
    // made for. Without any, the choice says how many issues are open.
    const needIn = (name) => s.issues.filter((i) => i.open && i.waiting && !stalled(i) && (!name || i.repo === name)).length;
    // Each choice is a link to its view, so it can open in a new tab.
    const link = (value, label, t, open, need, live) =>
      `<a href="${esc(addressOf(value).href)}" data-scope="${esc(value)}" title="${esc(established(t))}" aria-label="${esc(`${label}: ${established(t)}${need ? `, ${need === 1 ? "1 needs you" : `${need} need you`}` : open ? `, ${open} open` : ""}`)}"><i class="lamp${live ? " on" : ""}"></i>${esc(label)}<span class="ct"><span class="est">${briefly(t).split(" · ").map((part, i) => `<span class="p">${i ? " · " : ""}${esc(part)}</span>`).join("")}${need || open ? `<span class="then"> · </span>` : ""}</span>${need ? `<b class="needs">${need}<span class="w">${need === 1 ? " needs you" : " need you"}</span></b>` : open ? `${open}<span class="w"> open</span>` : ""}</span></a>`;
    const html = `<span class="lbl">Show</span>` + link("all", "Everything", s.totals, openIn(""), needIn(""), repos.some((r) => r.factory?.running)) +
      repos.map((r) => link(r.name, r.short, r.totals, openIn(r.name), needIn(r.name), r.factory?.running)).join("");
    // The choices are written only when what they say changes, and the
    // current one is marked on them. Written again at every choice, the one
    // under the pointer was a new element each time: its dot's glow started
    // over, and it lost the pointer until the pointer moved (#886).
    const written = nav.dataset.html !== html;
    put(nav, html);
    markScope();
    if (written) fitScope();
    // On a narrow screen the bar scrolls sideways, and the current choice's
    // start stays in view (#845). Only the bar moves, never the page.
    const current = nav.querySelector('a[aria-current="page"]');
    if (current && (current.offsetLeft < nav.scrollLeft || current.offsetLeft > nav.scrollLeft + nav.clientWidth * 0.6)) nav.scrollLeft = Math.max(0, current.offsetLeft - 8);
  }

  // ---------- what's established ----------
  // Before the numbers, each repository in view says what's proved,
  // model-checked and tested, in those words (#775).
  function renderAssurance(s) {
    const level = (key, label, n, says) => `<div class="lvl ${key}${n ? " on" : ""}"><b>${label}</b><span>${n ? says : "Nothing yet"}</span></div>`;
    $("#assurance").innerHTML = (s.repos || []).filter((r) => inScope(r.name)).map((r) => {
      const t = r.totals;
      return `<div class="arow${quiet(r.name)}" ${tag(r.name)}><span class="repo">${esc(r.short)}</span>
        ${level("proved", "Proved", t.proved, `${many(t.proved, "function", "functions")}, by Gobra and Nagini`)}
        ${level("checked", "Model-checked", t.models, `${many(t.models, "model", "models")}, ${many(t.states, "state", "states")} explored`)}
        ${level("tested", "Tested", t.tested, `${many(t.tested, "change", "changes")}, by ${many(t.tests, "acceptance test", "acceptance tests")}`)}</div>`;
    }).join("");
  }

  // ---------- needs you ----------
  const people = "var(--people)";
  function needGlyph(kind) {
    if (kind === "forks") return `<svg class="glyph" viewBox="0 0 64 64" aria-hidden="true" style="color:${people}">
      <circle cx="32" cy="32" r="30" fill="none" stroke="currentColor" stroke-opacity=".22"/>
      <path d="M10 32 H28 C34 32, 36 18, 50 18 M28 32 C34 32, 36 46, 50 46" fill="none" stroke="currentColor" stroke-opacity=".45" stroke-width="2.4" stroke-linecap="round"/>
      <circle cx="50" cy="18" r="3" fill="currentColor" fill-opacity=".5"/><circle cx="50" cy="46" r="3" fill="currentColor" fill-opacity=".5"/>
      ${REDUCED ? `<circle cx="28" cy="32" r="4" fill="currentColor"/>` : `<circle r="4" fill="currentColor"><animateMotion dur="3.2s" repeatCount="indefinite" keyPoints="0;0.42;0.42;1" keyTimes="0;0.35;0.65;1" calcMode="linear" path="M10 32 H28 C34 32, 36 18, 50 18"/></circle>
      <circle r="4" fill="currentColor" opacity=".55"><animateMotion dur="3.2s" begin="1.6s" repeatCount="indefinite" keyPoints="0;0.42;0.42;1" keyTimes="0;0.35;0.65;1" calcMode="linear" path="M10 32 H28 C34 32, 36 46, 50 46"/></circle>`}
      <text x="28" y="26" text-anchor="middle" font-size="10" font-weight="700" fill="currentColor" font-family="JetBrains Mono, monospace">?</text></svg>`;
    if (kind === "proposal") return `<svg class="glyph" viewBox="0 0 64 64" aria-hidden="true" style="color:${people}">
      <rect x="15" y="9" width="34" height="44" rx="4" fill="none" stroke="currentColor" stroke-opacity=".5" stroke-width="2"/>
      <path d="M21 19 H43 M21 25 H43 M21 31 H36" stroke="currentColor" stroke-opacity=".35" stroke-width="2" stroke-linecap="round"/>
      <path d="M20 44 c4 -6 6 4 9 -1 s4 -5 6 0 s3 3 8 -2" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-dasharray="40" stroke-dashoffset="${REDUCED ? 0 : 40}">
        ${REDUCED ? "" : `<animate attributeName="stroke-dashoffset" values="40;0;0;40" keyTimes="0;.35;.85;1" dur="3.6s" repeatCount="indefinite"/>`}</path>
      <circle cx="50" cy="50" r="8" fill="var(--bg)" stroke="currentColor" stroke-width="2"/><path d="M46.5 50 l2.5 2.5 l5 -5.5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
    if (kind === "plan") return `<svg class="glyph" viewBox="0 0 64 64" aria-hidden="true" style="color:${people}">
      <rect x="7" y="12" width="22" height="40" rx="3" fill="none" stroke="currentColor" stroke-opacity=".5" stroke-width="2"/>
      <path d="M12 21 H24 M12 27 H24 M12 33 H20" stroke="currentColor" stroke-opacity=".35" stroke-width="2" stroke-linecap="round"/>
      ${[18, 32, 46].map((y, i) => `<path d="M29 32 C35 32, 34 ${y}, 40 ${y}" fill="none" stroke="currentColor" stroke-opacity=".4" stroke-width="1.6"/>
      <rect x="40" y="${y - 4}" width="17" height="8" rx="2" fill="currentColor" fill-opacity=".18" stroke="currentColor" stroke-opacity=".6" stroke-width="1.5">${REDUCED ? "" : `<animate attributeName="fill-opacity" values=".18;.7;.18" dur="2.4s" begin="${i * 0.8}s" repeatCount="indefinite"/>`}</rect>`).join("")}</svg>`;
    if (kind === "acted") return `<svg class="glyph" viewBox="0 0 64 64" aria-hidden="true" style="color:var(--accent)">
      <circle cx="32" cy="32" r="22" fill="currentColor" fill-opacity=".12" stroke="currentColor" stroke-opacity=".6" stroke-width="2"/>
      <path d="M22 33 l7 7 l14 -15" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
    return `<svg class="glyph" viewBox="0 0 64 64" aria-hidden="true" style="color:var(--bug)">
      <circle cx="32" cy="32" r="14" fill="currentColor" fill-opacity=".14" stroke="currentColor" stroke-width="2"/>
      ${REDUCED ? "" : `<circle cx="32" cy="32" r="14" fill="none" stroke="currentColor" stroke-width="2"><animate attributeName="r" values="14;29" dur="1.8s" repeatCount="indefinite"/><animate attributeName="opacity" values=".8;0" dur="1.8s" repeatCount="indefinite"/></circle>`}
      <path d="M32 24 V34" stroke="currentColor" stroke-width="3" stroke-linecap="round"/><circle cx="32" cy="39.5" r="2" fill="currentColor"/></svg>`;
  }
  function calmGlyph() {
    return `<svg viewBox="-20 -20 40 40" aria-hidden="true"><circle r="15" fill="none" stroke="currentColor" stroke-opacity=".25" style="color:var(--ink)"/>
      <path d="M-6 0 l4 4 l8 -9" fill="none" stroke="var(--accent)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>
      <g>${REDUCED ? "" : `<animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="7s" repeatCount="indefinite"/>`}<circle cx="15" cy="0" r="2.4" style="fill:var(--ink)"/></g></svg>`;
  }
  // What has waited on a person for more than two days isn't today's work.
  // Needs you folds it under a line of its own, and the headline and the
  // Show choices count what's new.
  // A card's wait counts from the factory's post, or from when its pull
  // request last changed if that's later. A gate that has passed since, a
  // push, or a conflict that's gone is news however old the post is: a card
  // that became ready to merge once sat in the fold for half a day (#902).
  const STALLED_AFTER = 2 * 24 * 3600 * 1000;
  const waitingSince = (i) => Math.max(new Date(i.waiting.since).getTime(), i.waiting.now?.changed ? new Date(i.waiting.now.changed).getTime() : 0);
  const stalled = (i) => Date.now() - waitingSince(i) > STALLED_AFTER;
  let stalledOpen = false;
  // The lede names the repositories in view: every one, or the one chosen
  // (#848). /act has words of its own.
  let needsLede = (where) => `What the factory is waiting for from a person${where}: questions to answer, proposals to ratify, and pull requests that failed. Click an answer to copy its command, then comment it on the issue. The owner can post them from <a href="/act#inbox-block">/act</a> instead, with a button.`;
  function renderInbox(s) {
    const several = (s.repos || []).length > 1;
    $("#needs-lede").innerHTML = needsLede(!several ? "" : scope === "all" ? ", in every repository" : `, in ${esc(shortOf(s, scope))}`);
    const items = s.issues.filter((i) => i.open && i.waiting && inScope(i.repo));
    // On /act, each issue acted on shows after those that wait, as the
    // snapshot says, until a read of GitHub finds what was posted (#175).
    // The public page shows only what waits.
    const done = ACT ? s.issues.filter((i) => i.open && i.acted && inScope(i.repo)) : [];
    if (ACT) for (const i of s.issues) if (i.acted) acts.delete(issueKey(i));
    const box = $("#inbox");
    const calm = `<div class="calm">${calmGlyph()}<span>Nothing needs you right now. When the factory asks a question, proposes statements or needs a person, it shows up here.</span></div>`;
    if (!items.length && !done.length) {
      box.innerHTML = calm;
      toOpen = "";
      return;
    }
    // Each repository's cards together, in the order Show lists them, then
    // the longest wait first: the order the factory took them in. What was
    // posted comes in the order it was.
    const places = new Map((s.repos || []).map((r, k) => [r.name, k]));
    const first = (i) => places.get(i.repo) ?? places.size;
    items.sort((a, b) => first(a) - first(b) || new Date(a.waiting.since) - new Date(b.waiting.since));
    done.sort((a, b) => first(a) - first(b) || new Date(a.acted.at) - new Date(b.acted.at));
    // What has waited more than two days folds under a line of its own, so
    // the list a person reads first is what's new. A card the page opened
    // at is shown wherever it is.
    const fresh = items.filter((i) => !stalled(i)), old = items.filter(stalled);
    if (toOpen && old.some((i) => issueKey(i) === toOpen)) stalledOpen = true;
    // With everything shown, each repository's cards sit under its name and
    // how many there are. None is dimmed: every one waits on a person.
    const named = scope === "all" && new Set(items.map((i) => i.repo)).size > 1;
    const short = (repo) => (s.repos || []).find((r) => r.name === repo)?.short || repo;
    const cards = (list) => list.map((i, k) => (named && (k === 0 || list[k - 1].repo !== i.repo)
      ? `<h3 class="need-repo" ${tag(i.repo)}>${esc(short(i.repo))}<span>${list.filter((j) => j.repo === i.repo).length}</span></h3>` : "") + needCard(i)).join("");
    const folded = old.length ? `<details class="stalled"${stalledOpen ? " open" : ""}><summary>${old.length === 1 ? "1 issue has" : `${old.length} issues have`} waited more than two days</summary>${cards(old)}</details>` : "";
    const nothingNew = !fresh.length && old.length ? `<div class="calm">${calmGlyph()}<span>Nothing new needs you. What has waited more than two days is below.</span></div>` : "";
    const disclosures = new Map([...box.querySelectorAll("[data-plan-sources]")].map((el) => [planDisclosureKey(el), el]));
    // A card fades in the first time it's shown. One that was there already
    // is drawn again in place, without its entrance (#845).
    const shown = new Set([...box.querySelectorAll(".need[data-issue]")].map((el) => el.dataset.issue));
    box.innerHTML = (items.length ? batchBanner(items) + nothingNew + cards(fresh) + folded : calm) + done.map(actedCard).join("");
    box.querySelectorAll(".need[data-issue]").forEach((el) => el.classList.toggle("shown", shown.has(el.dataset.issue)));
    box.querySelector("details.stalled")?.addEventListener("toggle", (e) => { stalledOpen = e.currentTarget.open; });
    wirePlanSources(box, disclosures, items);
    loadReaderDetails(box);
    if (toOpen) openAt(box);
  }
  // actedCard is an issue acted on from /act, its Ratify all or the agent's
  // door: the command, what the factory does next, when it was posted, and
  // the comment on GitHub. It offers nothing to post.
  function actedCard(is) {
    const a = is.acted, repo = is.repo, key = `${repo}#${is.number}`;
    return `<article class="need acted${key === OPEN ? " opened" : ""}${quiet(repo)}" ${tag(repo)} data-issue="${esc(key)}"><div>${needGlyph("acted")}</div><div>
      <div class="need-top"><span class="ref">${esc(ref(repo, is.number))}</span><span class="title">${esc(is.title)}</span><span class="since">posted <span data-ago="${esc(a.at)}"></span></span></div>
      <p class="ask">${esc(a.text)}</p><pre class="sent">${esc(a.command)}</pre>
      <div class="cmds"><a class="gh" href="${esc(a.url)}" target="_blank" rel="noopener">See the comment on GitHub ↗</a></div></div></article>`;
  }
  // proposalText says what a proposal asks a person to ratify. A rebuild
  // that changes no statement says so first, since that's all there is to
  // check.
  // A plan's summary comes as one paragraph, a dozen sentences long, and a
  // person ratifies from it. Each sentence gets a line of its own. The
  // words and the spaces between them stay as they came.
  const sentences = (text) => String(text || "").replace(/([.!?])\s+(?=[A-Z\[`"“(])/g, "$1\n").split("\n").filter(Boolean);
  function mistakeRecord(p) {
    const rows = p?.mistakes || [];
    if (!rows.length) return "";
    return `<details class="mistake-record"><summary>Listed mistakes (${rows.length})</summary><p>Before ratifying or choosing, review each bug's modeled step and moment and every reason for planting none.</p><ol>${rows.map((m) => `<li><p>${esc(m.says)}</p><p>${m.bugs?.length ? `Bugs: ${m.bugs.map((name) => `<code>${esc(name)}</code>`).join(", ")}` : `No bug planted: ${esc(m.reason)}`}</p></li>`).join("")}</ol></details>`;
  }
  function proposalText(w, repo, who) {
    const n = (w.statements || []).length, name = `<strong>${esc(w.name)}</strong>`;
    // A plumbing plan is tested, not proved (D-0105).
    if (w.plan) {
      const files = (w.plan.files || []).length, trusted = (w.plan.trusted || []).length;
      // said() lists every test's name and what it says. Native tests also
      // name the complete identity being ratified.
      const tests = (w.plan.tests || []).filter((t) => t.framework).map((t) => `<li><strong>${esc(t.name)}</strong> · part <code>${esc(t.part)}</code> · ${esc(t.framework)} · <code>${esc(t.file)}</code> · selector <code>${esc(t.selector)}</code></li>`).join("");
      const sources = `<details data-plan-sources="${esc(w.plan.sourceHash)}" data-source-url="${esc(w.plan.sourceURL)}"><summary>Read acceptance sources</summary><div data-source-content aria-live="polite">Open to load the exact acceptance files.</div></details>`;
      const execution = w.plan.execution ? `<p>Captured execution: <code>${esc(w.plan.execution.digest)}</code><br>Base provenance: <code>${esc(w.plan.execution.base)}</code></p>` : "";
      return `<p class="ask">A plan for ${name}: it changes <strong>${files}</strong> file${files === 1 ? "" : "s"}, and its <strong>${n}</strong> acceptance test${n === 1 ? "" : "s"} fail until it's built. It's tested, not proved${trusted ? ", and it changes the trusted base, so a person merges it" : ""}. Waiting for ${who} to ratify it.</p><p class="ask says">${sentences(w.plan.summary).map((part) => `<span>${esc(part)} </span>`).join("")}</p>${tests ? `<ul>${tests}</ul>` : ""}${execution}${sources}`;
    }
    // A plan of issues pins no statement: it's the issues, in order.
    if (w.issuePlan) {
      const titles = w.issuePlan.issues || [];
      return `<p class="ask">A plan for ${name}: <strong>${titles.length}</strong> issue${titles.length === 1 ? "" : "s"}, in order. Waiting for ${who} to ratify it.</p><p class="ask">${esc(w.issuePlan.summary)}</p><ol class="planned">${titles.map((t) => `<li>${esc(t)}</li>`).join("")}</ol>`;
    }
    if (w.unchanged) return `<p class="ask"><b class="same">No statement changes.</b> All <strong>${n}</strong> statements for ${name} stay exactly as ${esc(amendsRef(repo, w.amends))} ratified them, and only the code changes.</p>${unreplayedText(w)}`;
    return `<p class="ask">${w.amends ? `An amendment to what ${esc(amendsRef(repo, w.amends))} ratified: ` : ""}<strong>${n}</strong> statements for ${name}, already checked by TLC, and waiting for ${who} to ratify them.</p>${unreplayedText(w)}${relaxedText(w, repo)}`;
  }
  // A bug a proposal calls current is one the gate has to replay against
  // the code. Until the gate can run a replay, a build of such a proposal
  // stops there, and a person should know before ratifying it (#857).
  function unreplayedText(w) {
    const names = w.unreplayed || [];
    if (!names.length) return "";
    const one = names.length === 1;
    return `<p class="ask unreplayed"><b class="same">This can't be built yet.</b> It calls ${names.map((name) => `<strong>${esc(name)}</strong>`).join(", ")} current, so the gate has to replay ${one ? "it" : "each"} against the code, and this route cannot execute the required replay. A build would stop there.</p>`;
  }
  // A bug the lock being amended calls current is one the gate has to show
  // in the code, by replaying it. An amendment that calls it something
  // else, or leaves it out, ends that, and nothing else on the card would
  // say so before the statements are opened (#857).
  function relaxedText(w, repo) {
    const names = w.relaxed || [];
    if (!names.length) return "";
    const list = names.map((name) => `<strong>${esc(name)}</strong>`).join(", ");
    const replayed = w.replays ? `, and the gate has to show that by replaying ${names.length === 1 ? "it" : "each"} against the code` : "";
    return `<p class="ask relaxed"><b class="same">${names.length === 1 ? "One bug is" : `${names.length} bugs are`} no longer called current.</b> What ${esc(amendsRef(repo, w.amends))} ratified says the code has ${list} today${replayed}. This amendment doesn't say so.</p>`;
  }
  // behaviorText is what a bug's statement says of the code (#857), in the
  // words the proposal's comment and the receipt use, and what the lock
  // being amended said when that's something else.
  // The gate replays a current bug only where a driver checks the code.
  const BEHAVIOR = {
    current: (w) => (w.replays ? "The code has this bug today, so the gate has to replay it against the code." : "The code has this bug today."),
    hypothetical: () => "A mistake the model has to catch. Nothing says the code has it.",
    "not classified": () => "A lock from before bugs were classified. It's caught in the model, and not replayed against the code.",
  };
  const behaviorText = (st, w) => (st.behavior
    ? `<span class="cb${st.was ? " changed" : ""}" title="${esc(BEHAVIOR[st.behavior]?.(w) || "")}">Code behavior: ${esc(st.behavior)}${st.was ? ` <em>(was ${esc(st.was)})</em>` : ""}</span>`
    : "");
  // The same disclosure serves both pages. Keep the node on ordinary inbox
  // refreshes, including its open files, loading state and explicit retry.
  const planSources = new Map();
  const planDisclosureKey = (el) => JSON.stringify([el.closest("[data-issue]")?.dataset.issue, el.dataset.planSources, el.dataset.sourceUrl]);

  function wirePlanSources(box, previous, items) {
    box.querySelectorAll("[data-plan-sources]").forEach((el) => {
      const kept = previous.get(planDisclosureKey(el));
      if (kept) { el.replaceWith(kept); return; }
      const key = el.closest("[data-issue]")?.dataset.issue;
      const plan = items.find((is) => issueKey(is) === key)?.waiting?.plan;
      let started = false;
      el.addEventListener("toggle", () => {
        if (el.open && !started) { started = true; showPlanSources(el, plan); }
      });
      el.addEventListener("click", (event) => {
        if (event.target.closest("[data-source-retry]") && el.open) showPlanSources(el, plan);
      });
    });
  }

  function checkedPlanResponse(plan, response) {
    const files = [...new Set((plan.tests || []).map((t) => t.file))].sort();
    const map = (v) => v && typeof v === "object" && !Array.isArray(v);
    if (!response || response.hash !== plan.sourceHash || !files.length ||
        !map(response.sources) || !map(response.languages) ||
        JSON.stringify(Object.keys(response.sources).sort()) !== JSON.stringify(files) ||
        JSON.stringify(Object.keys(response.languages).sort()) !== JSON.stringify(files) ||
        files.some((f) => typeof response.sources[f] !== "string" || !response.sources[f] ||
          !["go", "python", "typescript", "javascript"].includes(response.languages[f]))) {
      throw new Error("The response does not contain the exact proposal's acceptance files.");
    }
    return response;
  }

  function fetchPlanSources(plan) {
    if (!plan || !/^sha256:[0-9a-f]{64}$/.test(plan.sourceHash) ||
        plan.sourceURL !== `/api/plan-sources/${plan.sourceHash.slice(7)}.json`) {
      return Promise.reject(new Error("Verified acceptance sources are unavailable."));
    }
    const hash = plan.sourceHash;
    if (!planSources.has(hash)) {
      const pending = fetch(plan.sourceURL).then((r) => {
        if (!r.ok) throw new Error(`Acceptance sources unavailable (HTTP ${r.status}).`);
        return r.json();
      }).then((response) => checkedPlanResponse(plan, response)).catch((error) => {
        planSources.delete(hash);
        throw error;
      });
      planSources.set(hash, pending);
    }
    return planSources.get(hash).then((response) => checkedPlanResponse(plan, response));
  }

  async function showPlanSources(el, plan) {
    const content = $("[data-source-content]", el), hash = el.dataset.planSources, url = el.dataset.sourceUrl;
    const current = () => el.isConnected && el.dataset.planSources === hash && el.dataset.sourceUrl === url;
    content.textContent = "Loading acceptance sources…";
    try {
      const response = await fetchPlanSources(plan);
      if (!current()) return;
      content.innerHTML = Object.keys(response.sources).sort().map((file) => {
        const language = response.languages[file], source = response.sources[file];
        return `<details><summary><code>${esc(file)}</code> · ${esc(language)}</summary><pre><code class="language-${esc(language)}">${planSource(source, language).replace(/\r/g, "&#13;")}</code></pre></details>`;
      }).join("");
    } catch (error) {
      if (current()) content.innerHTML = `<p>${esc(error.message)}</p><button type="button" data-source-retry>Retry acceptance sources</button>`;
    }
  }

  // Highlight escaped tokens only. Source and labels never become page markup.
  function planSource(source, language) {
    const keywords = {
      go: "package import func var const type struct interface map chan return if else for range switch case default select go defer break continue true false nil",
      python: "def class import from as return if elif else for while in is not and or assert raise try except finally with async await lambda pass yield True False None",
      typescript: "import export from as const let var function class interface type return if else for while switch case default async await new throw try catch finally true false null undefined",
    };
    const words = new Set((keywords[language === "javascript" ? "typescript" : language] || "").split(" "));
    const tokens = language === "python"
      ? /#[^\r\n]*|'''[\s\S]*?'''|"""[\s\S]*?"""|'(?:\\[\s\S]|[^'\\])*'|"(?:\\[\s\S]|[^"\\])*"|\b[A-Za-z_]\w*\b|\b\d+(?:\.\d+)?\b/g
      : /\/\/[^\r\n]*|\/\*[\s\S]*?\*\/|'(?:\\[\s\S]|[^'\\])*'|"(?:\\[\s\S]|[^"\\])*"|`(?:\\[\s\S]|[^`\\])*`|\b[A-Za-z_]\w*\b|\b\d+(?:\.\d+)?\b/g;
    let out = "", end = 0;
    for (const match of source.matchAll(tokens)) {
      out += esc(source.slice(end, match.index));
      const token = match[0], comment = language === "python" ? token.startsWith("#") : token.startsWith("//") || token.startsWith("/*");
      const color = comment ? "var(--muted)" : words.has(token) ? "var(--accent)" : "";
      out += color ? `<span style="color:${color}">${esc(token)}</span>` : esc(token);
      end = match.index + token.length;
    }
    return out + esc(source.slice(end));
  }
  // why says, in words, why a failed issue needs a person. What a retry
  // does then is the server's to say, in retryText (#263).
  function why(w, repo) {
    if (w.kind === "stuck") return "The factory couldn't make a draft that checks out. Say what to change in a comment on the issue, then have it draft again.";
    if (w.gone) return "The factory can't build the plan again: the commit holding its ratification is gone. Draft the plan again, and ratify the new draft before it's built.";
    const pr = w.pr ? `<a href="https://github.com/${esc(repo)}/pull/${esc(w.pr)}" target="_blank" rel="noopener"><strong>${esc(ref(repo, w.pr))}</strong></a>` : "the pull request";
    switch (w.failure) {
      case "stopped": return "The build stopped before it made a pull request. Build it again, or draft again from the comments.";
      case "limit": return "Two builds stopped before they made a pull request, so the factory won't start another on its own. Build it again, or draft again.";
      case "gate": return `The build failed in the factory's own run: its agent stopped with an error, its code didn't pass the factory's checks, or the second agent's review asked for changes. Its last attempt is in draft ${pr}.`;
      case "unmergeable": return `${pr} passed CI's gate, but it can't merge: it reaches outside its project, or its lock isn't the one ratified.`;
      case "ci": return `CI's gate didn't pass on ${pr}.`;
      case "trusted": return `${pr} passed CI's gate, and it changes the trusted base, so a person merges it. Review it and merge it on GitHub.`;
      case "merge": return `CI's gate passed on ${pr}, but GitHub refused to merge it, or to mark its draft ready, or kept failing to for half an hour, or an hour and a half under its primary rate limit.`;
      case "unready": return `The build passed, but GitHub refused to mark ${pr}, the draft open from its branch, ready for review, or kept failing to for half an hour, or an hour and a half under its primary rate limit.`;
      case "draft": return `CI's gate passed on ${pr}, but it's a draft no retry has the factory watch, as when a person turned it into one to stop the factory, so the factory hasn't marked it ready. It stays stopped until a writer's retry has the factory watch it.`;
    }
    return `${w.pr ? `Pull request ${pr} didn't pass. ` : ""}A person needs to look.`;
  }
  // nowText says what a card's pull request is now, as the last refresh read
  // it from GitHub. The rest of the card says how it was when the factory
  // stopped, and a pull request moves on: a push, a passing gate, a conflict,
  // a merge (#865). A card whose pull request couldn't be read says nothing.
  const pullLink = (w, repo) => `<a href="https://github.com/${esc(repo)}/pull/${esc(w.pr)}" target="_blank" rel="noopener"><strong>${esc(ref(repo, w.pr))}</strong></a>`;
  // pullGood is a pull request a person can merge as it stands: open, ready
  // for review, mergeable, and past CI's gate on its head.
  const pullGood = (w) => !!w.now && w.now.state === "open" && !w.now.draft && !w.now.conflicts && !w.now.unsettled && w.now.gate === "passed";
  // pullPassed is a pull request nothing keeps from merging but a retry:
  // open, mergeable and past CI's gate on its head, a draft or not, since
  // the factory marks a draft ready when a retry has it watch one.
  const pullPassed = (w) => !!w.now && w.now.state === "open" && !w.now.conflicts && !w.now.unsettled && w.now.gate === "passed";
  // stoppedThen dates what the rest of a card says, where a line above it
  // says what the pull request is now: the two can disagree, and did (#902).
  const stoppedThen = (w) => (w.now && w.pr ? `When the factory stopped, <span data-since="${esc(w.since)}"></span> ago: ` : "");
  function nowText(w, repo) {
    const p = w.now;
    if (!p || !w.pr) return "";
    if (p.state === "merged") return `<p class="now good">Now: ${pullLink(w, repo)} has merged. The factory records that on its next poll.</p>`;
    if (p.state === "closed") return `<p class="now">Now: ${pullLink(w, repo)} is closed, and didn't merge.</p>`;
    const gate = { passed: "CI's gate passed on its head", failed: "CI's gate failed on its head", running: "CI's gate is running on its head" }[p.gate] || "CI's gate hasn't run on its head";
    // "It can merge" is said only of one a person can merge as it stands.
    // Said of every pull request GitHub found no conflict in, a draft's
    // card and a failed gate's read "and it can merge" (#889).
    const fits = p.conflicts ? "it conflicts with its base" : p.unsettled ? "" : pullGood(w) ? "it can merge" : "it doesn't conflict with its base";
    const parts = [p.draft ? "is a draft" : "is ready for review", gate, fits].filter(Boolean);
    const tone = pullGood(w) ? " good" : p.conflicts || p.gate === "failed" ? " bad" : "";
    return `<p class="now${tone}">Now: ${pullLink(w, repo)} ${parts.slice(0, -1).join(", ")}, and ${parts.at(-1)}.</p>`;
  }
  // review is the first thing a card offers for a pull request that can
  // merge as it stands: opening it, ahead of a retry that might replace it.
  const review = (w, repo) => (pullGood(w) ? `<a class="cmd primary review" href="https://github.com/${esc(repo)}/pull/${esc(w.pr)}" target="_blank" rel="noopener">Review ${esc(ref(repo, w.pr))} on GitHub ↗</a>` : "");
  // A retry leads a card unless its pull request can merge as it stands, or
  // is no longer open.
  const retryLeads = (w) => !w.now || (w.now.state === "open" && !pullGood(w));
  // takes says whether the factory takes a command now, as the server works
  // it out, so a card never offers one the factory refuses (#218).
  const takes = (w, verb) => (w.takes || []).includes(verb);
  // fixes is what a failed build's card, or a draft's the factory couldn't
  // make, offers: a retry, a draft again, or both, the main one first. A
  // retry's label says what it does, as the server says it (#263).
  const fixes = (w) => (w.takes || []).filter((v) => v === "retry" || v === "revise")
    .map((v) => (v === "retry" ? [(pullPassed(w) && w.retry?.labelPassed) || w.retry?.label || "Retry", "/invariant retry"] : ["Draft again", "/invariant revise"]));
  // retryText is what the retry a card offers leads to: building the
  // ratified proposal again, building a plan's failed draft again in a new
  // pull request that replaces it (#271), or watching its pull request again
  // until CI's gate passes, with no other review, and who merges it then.
  const retryText = (w) => (takes(w, "retry") && w.retry ? `<p class="ask">${esc(w.retry.guidance)}</p>` : "");
  const closedText = (w, repo) => `${w.pr ? `<strong>${esc(ref(repo, w.pr))}</strong>` : "The pull request"} was closed without merging, so the factory stopped. To go on, have it draft again from the comments on the issue.`;
  // said is what a proposal's statements, or a plan's tests, say. A plan of
  // issues has none: its card lists the issues.
  const said = (w) => (w.statements || []).length
    ? `<details class="stmts"><summary>Read what they say</summary><ul>${w.statements.map((st) => `<li><span class="k">${esc(st.kind)}</span><span><b>${esc(st.name)}</b>${esc(st.says)}${behaviorText(st, w)}</span></li>`).join("")}</ul></details>`
    : "";
  // stoppedText says that the factory has stopped on an issue, at which of
  // its comments, why, and what a person does about it. It acts on nothing
  // there until then, so no command is offered: one posted now would wait
  // (#896).
  function stoppedText(w) {
    const st = w.stopped || {};
    const comment = st.url ? `<a href="${esc(st.url)}" target="_blank" rel="noopener">its comment</a>` : "its comment";
    return `<p class="ask"><b>The factory has stopped on this issue.</b> It can't read ${comment} posted <span data-ago="${esc(st.at)}"></span>: ${esc(st.why)}. Until that's repaired it acts on nothing here, and posts nothing, so a command posted now would wait.</p>`
      + (w.savedDraft?.problem ? `<p class="reader-note">${esc(w.savedDraft.problem)}</p>` : "")
      + `<p class="ask">To go on: ${esc(st.repair)}.</p>`;
  }
  const savedDraftLink = (w) => w.savedDraft && !w.savedDraft.problem
    ? `<p class="reader-note"><a href="${esc(w.savedDraft.locator)}">Complete saved draft and exact result.json</a></p>` : "";
  function needCard(is) {
    if (ACT) return actCard(is);
    const w = is.waiting, repo = is.repo, n = is.number;
    const gh = (body) => `gh issue comment ${n} -R ${repo} --body "${body}"`;
    const url = `https://github.com/${repo}/issues/${n}`;
    // The same card on /act, where the owner posts it with a button, signed
    // in through Cloudflare Access. This page only links there.
    const toAct = w.actURL ? `<a class="toact" href="${esc(w.actURL)}" title="The owner posts it from there, signed in through Cloudflare Access">Post from /act →</a>` : "";
    const open = `<a class="gh" href="${esc(url)}" target="_blank" rel="noopener">Open on GitHub ↗</a>${toAct}`;
    // A labeled command shows what it does beside what it copies.
    const cmd = (c, primary, label) => `<button class="cmd${primary ? " primary" : ""}" type="button" data-cmd="${esc(c)}" data-gh="${esc(gh(c))}" title="Click to copy. Shift-click copies it as a gh command.">${label ? `${esc(label)} · ` : ""}${esc(c)}<span class="cp">copy</span></button>`;
    let body = "", cls = "";
    if (w.kind === "stopped") {
      cls = "failed";
      body = `${stoppedText(w)}<div class="cmds">${open}</div>`;
    } else if (w.savedDraft?.problem) {
      body = `<p class="reader-note">${esc(w.savedDraft.problem)}</p><div class="cmds">${takes(w, "revise") ? cmd("/invariant revise") : ""}${open}</div>`;
    } else if (w.kind === "forks") {
      body = (w.forks || []).map((q) => `<p class="ask"><b>${esc(q.id)}</b>${esc(q.question)}</p><div class="opts">${(q.options || []).map((o) => {
        const c = `/invariant choose ${q.id} ${o.id}`;
        return `<div class="alternative"><button class="opt" type="button" data-cmd="${esc(c)}" data-gh="${esc(gh(c))}" title="Click to copy ${esc(c)}. Shift-click copies it as a gh command."><span class="id">${esc(o.id)}</span><span>${esc(o.says)}</span><span class="cp">copy</span></button>${mistakeRecord(o.preview?.model)}${o.reader ? readerEvidence({reader: o.reader, name: `${q.id}/${o.id}`, posters: o.posters}) : ""}</div>`;
      }).join("")}</div>`).join("") + `<div class="cmds">${takes(w, "revise") ? cmd("/invariant revise") : ""}${open}</div>`;
    } else if (w.kind === "proposal") {
      body = `${proposalText(w, repo, "a person")}${said(w)}${mistakeRecord(w.proposal)}${w.reader ? readerEvidence({reader: w.reader, name: w.name, posters: w.posters}) : ""}
        <div class="cmds">${cmd(`/invariant ratify ${w.hash}`, true)}${takes(w, "revise") ? cmd("/invariant revise") : ""}${open}</div>`;
    } else if (w.kind === "closed") {
      body = `${w.now && w.now.state !== "closed" ? nowText(w, repo) : ""}<p class="ask">${closedText(w, repo)}</p>
        <div class="cmds">${takes(w, "revise") ? cmd("/invariant revise", true) : ""}${open}</div>`;
    } else {
      cls = "failed";
      body = `${nowText(w, repo)}<p class="ask">${stoppedThen(w)}${why(w, repo)}</p>${retryText(w)}
        <div class="cmds">${review(w, repo)}${fixes(w).map(([label, c], i) => cmd(c, i === 0 && retryLeads(w), c === "/invariant retry" && w.retry ? label : "")).join("")}${open}</div>`;
    }
    return `<article class="need ${cls}${quiet(repo)}" ${tag(repo)} data-issue="${esc(issueKey(is))}"><div>${needGlyph(w.kind)}</div><div>
      <div class="need-top"><span class="ref">${esc(ref(repo, n))}</span><span class="title">${esc(is.title)}</span><span class="since">waiting <span data-since="${esc(w.since)}"></span></span></div>${savedDraftLink(w)}${body}</div></article>`;
  }
  document.addEventListener("click", async (e) => {
    const b = e.target.closest("[data-cmd]");
    if (!b) return;
    const text = e.shiftKey && b.dataset.gh ? b.dataset.gh : b.dataset.cmd;
    try { await navigator.clipboard.writeText(text); } catch {
      const ta = document.createElement("textarea");
      ta.value = text; document.body.append(ta); ta.select(); document.execCommand("copy"); ta.remove();
    }
    const cp = b.querySelector(".cp");
    b.classList.add("copied");
    if (cp) cp.textContent = e.shiftKey ? "gh copied" : "copied";
    setTimeout(() => { b.classList.remove("copied"); if (cp) cp.textContent = "copy"; }, 1600);
  });

  // On /act, proposals that change no statement can be ratified together:
  // plans, of either kind, and rebuilds at their lock's hash. One Ratify all
  // asks once, listing each, and sends exactly those. The server checks each
  // as it checks a single command, then posts each ratify on its own issue,
  // as the owner. A proposal that changes statements ratifies alone, from
  // its own card.
  const batch = { shown: [], confirm: null, busy: false, error: "" };
  function batchBanner(items) {
    if (!ACT) return "";
    const all = (batch.shown = items.filter((i) => i.waiting.kind === "proposal" && i.waiting.together && !i.waiting.savedDraft?.problem && !actOf(`${i.repo}#${i.number}`).posted));
    // A refresh can leave saved evidence unresolved. Ask again if any
    // selected proposal is no longer eligible at the hash shown.
    if (batch.confirm && batch.confirm.some((p) => !all.some((i) => i.repo === p.repo && i.number === p.issue && i.waiting.hash === p.hash))) {
      batch.confirm = null;
      batch.error = "The proposals available to ratify changed. Review them and ask again.";
    }
    const err = batch.error ? `<p class="acterr">${esc(batch.error)}</p>` : "";
    if (all.length < 2 && !batch.confirm) return err && `<div class="batch">${err}</div>`;
    const list = batch.confirm || [], off = batch.busy ? " disabled" : "";
    const row = batch.confirm
      ? `<div class="confirm"><span>Ratify all ${list.length} as you? Each posts its own ratify, on its own issue:</span><ul class="batchlist">${list.map((i) => `<li><span class="ref">${esc(ref(i.repo, i.issue))}</span><b>${esc(i.name)}</b><code>${esc(i.hash)}</code></li>`).join("")}</ul><button class="cmd act primary" type="button" data-batch="post"${off}>Yes, ratify all ${list.length}</button><button class="cmd" type="button" data-batch="cancel"${off}>Cancel</button></div>`
      : `<div class="cmds"><button class="cmd act primary" type="button" data-batch="ask"${off}>Ratify all ${all.length}</button></div>`;
    const refs = all.map((i) => esc(ref(i.repo, i.number))).join(", ");
    return `<div class="batch"><p class="ask"><b class="same">${all.length === 1 ? "1 proposal changes" : `${all.length} proposals change`} no statement:</b> ${refs}. Each is a plan, or a rebuild whose statements stay as they were ratified, so they can be ratified together.</p>${row}${err}</div>`;
  }

  // ---------- acting: at /act, the owner's clicks post to GitHub (D-0065) ----------
  // Cloudflare Access signs the owner in, and the server checks it again on
  // every post. Each card offers only what its issue is waiting for, and a
  // ratify or a retry asks first.
  const ACT = document.body.dataset.act || "";
  // An Access refusal anywhere on the owner's page also removes its
  // private live text, including a response still arriving from a poll.
  async function actFetch(url, options) {
    const r = await fetch(url, options);
    if (r.status === 401 || r.status === 403) clearShellCommands(true);
    return r;
  }
  // A card on the public page links to the same card here, and the server
  // marks the page with its issue when it shows that issue. The page opens
  // scrolled to the card, highlighted, with its repository shown.
  const OPEN = ACT ? document.body.dataset.open || "" : "";
  let toOpen = OPEN;
  if (OPEN && !inScope(OPEN.slice(0, OPEN.lastIndexOf("#")))) scope = "all";
  // openAt scrolls to the card the page opened at, once.
  function openAt(box) {
    const card = [...box.querySelectorAll(".need[data-issue]")].find((el) => el.dataset.issue === toOpen);
    toOpen = "";
    if (card) requestAnimationFrame(() => card.scrollIntoView({ behavior: REDUCED ? "auto" : "smooth", block: "center" }));
  }
  const acts = new Map(); // "repo#n" → { chosen: {F1: "C"}, confirm, busy, posted, sent, error }
  function actOf(key) {
    if (!acts.has(key)) acts.set(key, { chosen: {} });
    return acts.get(key);
  }
  function actCard(is) {
    const w = is.waiting, repo = is.repo, n = is.number, key = `${repo}#${n}`, a = actOf(key);
    const url = `https://github.com/${repo}/issues/${n}`;
    const open = `<a class="gh" href="${esc(url)}" target="_blank" rel="noopener">Open on GitHub ↗</a>`;
    const post = (label, body, primary) => `<button class="cmd act${primary ? " primary" : ""}" type="button" data-act-key="${esc(key)}" data-act-body="${esc(body)}"${a.busy ? " disabled" : ""}>${esc(label)}</button>`;
    const ask = (label, body, primary) => `<button class="cmd act${primary ? " primary" : ""}" type="button" data-act-key="${esc(key)}" data-act-confirm="${esc(body)}"${a.busy ? " disabled" : ""}>${esc(label)}</button>`;
    let body = "", cls = "", actions = "";
    if (w.kind === "stopped") {
      cls = "failed";
      body = stoppedText(w);
    } else if (w.savedDraft?.problem) {
      body = `<p class="reader-note">${esc(w.savedDraft.problem)}</p>`;
      actions = takes(w, "revise") ? ask("Draft again", "/invariant revise") : "";
    } else if (w.kind === "forks") {
      const forks = w.forks || [];
      body = forks.map((q) => `<p class="ask"><b>${esc(q.id)}</b>${esc(q.question)}</p><div class="opts">${(q.options || []).map((o) => {
        const on = a.chosen[q.id] === o.id;
        return `<div class="alternative"><button class="opt pick${on ? " chosen" : ""}" type="button" aria-pressed="${on}" data-act-key="${esc(key)}" data-act-pick="${esc(q.id)} ${esc(o.id)}"><span class="id">${esc(o.id)}</span><span>${esc(o.says)}</span><span class="cp">${on ? "chosen" : "choose"}</span></button>${mistakeRecord(o.preview?.model)}${o.reader ? readerEvidence({reader: o.reader, name: `${q.id}/${o.id}`, posters: o.posters}) : ""}</div>`;
      }).join("")}</div>`).join("");
      const picked = forks.filter((q) => a.chosen[q.id]);
      const lines = picked.map((q) => `/invariant choose ${q.id} ${a.chosen[q.id]}`).join("\n");
      actions = picked.length === forks.length && forks.length
        ? post(forks.length === 1 ? "Post my answer" : `Post my ${forks.length} answers`, lines, true)
        : `<button class="cmd act primary" type="button" disabled>Choose ${forks.length === 1 ? "an answer" : `all ${forks.length}`} to post</button>`;
      if (takes(w, "revise")) actions += ask("Draft again instead", "/invariant revise");
    } else if (w.kind === "proposal") {
      body = `${proposalText(w, repo, "you")}${said(w)}${mistakeRecord(w.proposal)}${w.reader ? readerEvidence({reader: w.reader, name: w.name, posters: w.posters}) : ""}`;
      // A plan is ratified as a plan. Its hash is in the question that follows.
      actions = ask(w.plan || w.issuePlan ? "Ratify this plan" : `Ratify ${w.hash}`, `/invariant ratify ${w.hash}`, true) + (takes(w, "revise") ? ask("Draft again", "/invariant revise") : "");
    } else if (w.kind === "closed") {
      body = `${w.now && w.now.state !== "closed" ? nowText(w, repo) : ""}<p class="ask">${closedText(w, repo)}</p>`;
      actions = takes(w, "revise") ? ask("Draft again", "/invariant revise", true) : "";
    } else {
      cls = "failed";
      body = `${nowText(w, repo)}<p class="ask">${stoppedThen(w)}${why(w, repo)}</p>${retryText(w)}`;
      actions = review(w, repo) + fixes(w).map(([label, c], i) => ask(label, c, i === 0 && retryLeads(w))).join("");
    }
    let row = `<div class="cmds">${actions}${open}</div>`;
    if (a.confirm && (!w.savedDraft?.problem || a.confirm === "/invariant revise")) {
      const pins = w.plan ? "this plan and its acceptance tests, and the factory starts building" : w.issuePlan ? "this plan, and the factory opens its issues one at a time" : "these statements, and the factory starts building";
      const what = a.confirm.startsWith("/invariant ratify") ? `Ratify <b>${esc(w.hash)}</b> as you? It pins ${pins}.`
        : a.confirm === "/invariant retry" ? esc(w.retry?.confirmation || "Have the factory try again, as you?")
        : "Have the factory draft again from the comments, as you?";
      row = `<div class="confirm"><span>${what}</span>${post("Yes, post it", a.confirm, true)}<button class="cmd" type="button" data-act-key="${esc(key)}" data-act-cancel>Cancel</button></div>`;
    }
    // A posted retry says what it does at once, as the server does once it
    // shows the issue acted on.
    if (a.posted) row = `${a.sent === "/invariant retry" && w.retry ? `<p class="ask">${esc(w.retry.posted)}</p>` : ""}<p class="posted">✓ Posted <a href="${esc(a.posted)}" target="_blank" rel="noopener">on GitHub</a> as you. The factory picks it up within 30 seconds.</p>`;
    if (a.error) row += `<p class="acterr">${esc(a.error)}</p>`;
    return `<article class="need ${cls}${key === OPEN ? " opened" : ""}${quiet(repo)}" ${tag(repo)} data-issue="${esc(key)}"><div>${needGlyph(w.kind)}</div><div>
      <div class="need-top"><span class="ref">${esc(ref(repo, n))}</span><span class="title">${esc(is.title)}</span><span class="since">waiting <span data-since="${esc(w.since)}"></span></span></div>${savedDraftLink(w)}${body}${row}</div></article>`;
  }
  if (ACT) {
    document.addEventListener("click", async (e) => {
      const b = e.target.closest("[data-batch]");
      if (!b || b.disabled || !state) return;
      batch.error = "";
      // What the owner confirms is what the banner listed when asked.
      if (b.dataset.batch === "ask") batch.confirm = batch.shown.map((i) => ({ repo: i.repo, issue: i.number, name: i.waiting.name, hash: i.waiting.hash }));
      if (b.dataset.batch === "cancel") batch.confirm = null;
      if (b.dataset.batch === "post" && batch.confirm) {
        const sent = batch.confirm;
        let posted = [];
        batch.busy = true;
        renderInbox(state);
        try {
          const r = await actFetch("/act/api/ratify", { method: "POST", headers: { "Content-Type": "application/json", "X-Invariant": "act" },
            body: JSON.stringify({ ratify: sent.map(({ repo, issue, hash }) => ({ repo, issue, hash })) }) });
          // A refusal is words, and a batch GitHub stopped partway through
          // still says which went.
          const text = await r.text();
          let j = {};
          try { j = JSON.parse(text) || {}; } catch {}
          posted = j.posted || [];
          for (const p of posted) actOf(`${p.repo}#${p.issue}`).posted = p.url || `https://github.com/${p.repo}/issues/${p.issue}`;
          if (posted.length) load();
          if (!r.ok) throw new Error(j.error || text.trim() || `HTTP ${r.status}`);
        } catch (err) {
          batch.error = posted.length ? err.message : `Nothing posted: ${err.message}`;
        }
        batch.busy = false;
        batch.confirm = null;
      }
      renderInbox(state);
    });
    document.addEventListener("click", async (e) => {
      const b = e.target.closest("[data-act-key]");
      if (!b || b.disabled) return;
      const key = b.dataset.actKey, a = actOf(key);
      a.error = "";
      if (b.dataset.actPick) {
        const [q, o] = b.dataset.actPick.split(" ");
        a.chosen[q] = a.chosen[q] === o ? undefined : o;
      } else if (b.dataset.actConfirm) {
        a.confirm = b.dataset.actConfirm;
      } else if ("actCancel" in b.dataset) {
        a.confirm = "";
      } else if (b.dataset.actBody) {
        const [repo, n] = key.split("#");
        const body = b.dataset.actBody;
        a.busy = true;
        if (state) renderInbox(state);
        try {
          const r = await actFetch("/act/api/comment", { method: "POST", headers: { "Content-Type": "application/json", "X-Invariant": "act" },
            body: JSON.stringify({ repo, issue: Number(n), body }) });
          if (!r.ok) throw new Error((await r.text()).trim() || `HTTP ${r.status}`);
          a.posted = (await r.json()).url || `https://github.com/${repo}/issues/${n}`;
          a.sent = body;
          a.confirm = "";
          load();
        } catch (err) {
          a.error = `Not posted: ${err.message}`;
        }
        a.busy = false;
      }
      if (state) renderInbox(state);
    });
    needsLede = (where) => `What the factory is waiting for from you${where}. You're signed in, so your answers post to GitHub as you: choose, then post. A ratify or a retry asks first. Or open a new issue for the factory to solve or plan, or plan one of your open issues it hasn't taken.`;
    composer();
    const who = document.createElement("span");
    who.className = "pill acting";
    who.title = `Signed in as ${ACT} through Cloudflare Access. Your clicks in Needs you post to GitHub as you.`;
    who.innerHTML = "<i></i>Acting as you";
    document.querySelector(".top-right")?.prepend(who);
  }

  // A new issue for the factory to solve, from /act: what must be true,
  // where its project goes, and the code it checks, if any. Or a PRD for it
  // to plan: what the plan must carry out, as issues that each name their
  // own project, code and language (#201).
  function composer() {
    const box = $("#compose");
    if (!box) return;
    let open = false, busy = false, done = null, error = "", confirm = false;
    const draft = { repo: "", title: "", body: "", project: "", code: "", language: "", plan: false };
    const repos = () => (state?.repos || []).map((r) => r.name);
    const projects = () => (state?.projects || []).filter((p) => (p.repo || state.repo) === (draft.repo || repos()[0])).map((p) => p.dir);
    function paint() {
      if (!open) {
        box.innerHTML = `<button class="cmd act primary newissue" type="button" data-compose="open">＋ New issue for the factory</button>` +
          (done ? `<p class="posted">✓ Opened <a href="${esc(done.url)}" target="_blank" rel="noopener">${esc(ref(done.repo, done.number))}</a> as you. The factory starts drafting within 30 seconds.</p>` : "");
        return;
      }
      const repo = draft.repo || repos()[0] || "", plan = draft.plan;
      box.innerHTML = `<form class="composer" autocomplete="off">
        <div class="row"><label>Repository<select name="repo">${repos().map((r) => `<option${r === repo ? " selected" : ""}>${esc(r)}</option>`).join("")}</select></label>
          <label>For the factory to<select name="kind"><option value="solve"${plan ? "" : " selected"}>solve: rules to prove, or plumbing</option><option value="plan"${plan ? " selected" : ""}>plan: a PRD, as issues</option></select></label>
          ${plan ? "" : `<label>Language<select name="language"><option value="">the repository's</option>${["go", "typescript", "python"].map((l) => `<option value="${l}"${draft.language === l ? " selected" : ""}>${l === "go" ? "Go" : l === "typescript" ? "TypeScript" : "Python"}</option>`).join("")}</select></label>`}</div>
        <label>Title<input name="title" maxlength="200" placeholder="${plan ? "Prove the decision journal in parts" : "Prove the lease protocol"}" value="${esc(draft.title)}"></label>
        ${plan ? `<label>What the plan must carry out<textarea name="body" rows="7" placeholder="The product requirements, in plain language: what people can do, what must always hold, and what's out of scope. The factory drafts the issues that carry it out, in order, for you to ratify.">${esc(draft.body)}</textarea></label>`
          : `<label>What must be true<textarea name="body" rows="7" placeholder="In plain language: what can happen, the rules that must always hold, and what must never happen. The factory asks about anything it can't decide.">${esc(draft.body)}</textarea></label>
        <div class="row"><label>Project <i>optional</i><input name="project" list="compose-projects" placeholder="a new directory, or a project to amend" value="${esc(draft.project)}"><datalist id="compose-projects">${projects().map((d) => `<option value="${esc(d)}">`).join("")}</datalist></label>
          <label>Code to check as it is <i>optional</i><input name="code" placeholder="src/lib, migrations/admin" value="${esc(draft.code)}"></label></div>`}
        ${confirm ? `<div class="confirm"><span>Open this as you, with <b>/invariant ${plan ? "plan" : "solve"}</b>? ${plan ? "The factory drafts a plan of issues within 30 seconds." : "The factory starts drafting within 30 seconds."}</span><button class="cmd act primary" type="button" data-compose="post"${busy ? " disabled" : ""}>Yes, open it</button><button class="cmd" type="button" data-compose="back">Not yet</button></div>`
          : `<div class="cmds"><button class="cmd act primary" type="button" data-compose="ask">Open it for the factory</button><button class="cmd" type="button" data-compose="close">Cancel</button></div>`}
        ${error ? `<p class="acterr">${esc(error)}</p>` : ""}
      </form>`;
    }
    box.addEventListener("input", (e) => {
      const f = e.target;
      if (f.name === "kind") draft.plan = f.value === "plan";
      else if (f.name in draft) draft[f.name] = f.value;
      if (f.name === "repo" || f.name === "kind") paint();
    });
    box.addEventListener("click", async (e) => {
      const b = e.target.closest("[data-compose]");
      if (!b || b.disabled) return;
      const what = b.dataset.compose;
      error = "";
      if (what === "open") { open = true; done = null; }
      if (what === "close") open = false;
      if (what === "back") confirm = false;
      if (what === "ask") {
        if (!draft.title.trim() || !draft.body.trim()) error = draft.plan ? "Give it a title, and say what the plan must carry out." : "Give it a title, and say what must be true.";
        else confirm = true;
      }
      if (what === "post") {
        busy = true; paint();
        const repo = draft.repo || repos()[0];
        try {
          const r = await actFetch("/act/api/issue", { method: "POST", headers: { "Content-Type": "application/json", "X-Invariant": "act" },
            body: JSON.stringify(draft.plan ? { repo, title: draft.title, body: draft.body, plan: true }
              : { repo, title: draft.title, body: draft.body, project: draft.project.trim(), language: draft.language,
                code: draft.code.split(/[,\n]/).map((c) => c.trim()).filter(Boolean) }) });
          if (!r.ok) throw new Error((await r.text()).trim() || `HTTP ${r.status}`);
          const j = await r.json();
          done = { repo, number: j.number, url: j.url };
          Object.assign(draft, { title: "", body: "", project: "", code: "", language: "" });
          open = false; confirm = false;
        } catch (err) {
          error = `Not opened: ${err.message}`; confirm = false;
        }
        busy = false;
      }
      paint();
    });
    paint();
  }

  // Open issues a writer opened that the factory hasn't taken, at /act: each
  // can be planned, read as a PRD, with a click that asks first (#201). The
  // list is behind Cloudflare Access, since a private repository's issues
  // are in it. What was posted stays, marked, until the page reloads.
  const untaken = (() => {
    const box = $("#untaken");
    const key = (u) => `${u.repo}#${u.number}`;
    let list = [], asked = "", busy = "", seen = "", waitsOpen = false;
    const posted = {}, error = {};
    // What handing an issue over does, by the command the server says hands
    // it over: solve for one change, plan for a PRD (#900).
    const HAND = {
      solve: { label: "Hand to the factory", ask: "Have the factory draft this change for you to ratify, as you?", done: "The factory takes it on its next poll, and drafts it when an agent is free." },
      plan: { label: "Plan it", ask: "Have the factory read this as a PRD and draft a plan of issues for it, as you?", done: "The factory drafts a plan of issues within 30 seconds." },
    };
    const hand = (u) => (HAND[u.hand] ? u.hand : "plan");
    async function refresh() {
      if (!box || !ACT) return;
      try {
        const r = await actFetch("/act/api/untaken.json", { cache: "no-store" });
        if (!r.ok) return;
        const next = await r.json(), js = JSON.stringify(next);
        if (js === seen) return;
        list = next;
        seen = js;
      } catch {
        return;
      }
      paint();
    }
    function card(u) {
      const k = key(u), p = posted[k], h = HAND[hand(u)];
      const open = `<a class="gh" href="${esc(u.url)}" target="_blank" rel="noopener">Open on GitHub ↗</a>`;
      let row = `<div class="cmds"><button class="cmd act primary" type="button" data-untaken-ask="${esc(k)}">${h.label}</button>${open}</div>`;
      // An issue that says it waits shows why, and offers no command.
      if (u.waits && !p) row = `<p class="ask"><b>Waits</b>${esc(u.waits)}</p><div class="cmds">${open}</div>`;
      else if (asked === k) row = `<div class="confirm"><span>${h.ask}</span><button class="cmd act primary" type="button" data-untaken-post="${esc(k)}"${busy ? " disabled" : ""}>Yes, post it</button><button class="cmd" type="button" data-untaken-cancel>Cancel</button></div>`;
      if (p) row = `<p class="posted">✓ Posted <a href="${esc(p.url)}" target="_blank" rel="noopener">/invariant ${esc(p.hand)} on GitHub</a> as you. ${HAND[p.hand].done}</p>`;
      if (error[k]) row += `<p class="acterr">${esc(error[k])}</p>`;
      return `<article class="need plan${quiet(u.repo)}" ${tag(u.repo)} data-issue="${esc(k)}"><div>${needGlyph("plan")}</div><div>
        <div class="need-top"><span class="ref">${esc(ref(u.repo, u.number))}</span><span class="title">${esc(u.title)}</span><span class="since">opened <span data-since="${esc(u.opened)}"></span></span></div>${row}</div></article>`;
    }
    function paint() {
      if (!box) return;
      // A posted issue stays where it was, newest first, once the list drops it.
      const items = [...list.filter((u) => !posted[key(u)]), ...Object.values(posted).map((p) => p.u)].filter((u) => inScope(u.repo))
        .sort((a, b) => (a.repo === b.repo ? b.number - a.number : 0));
      // What's ready comes first. What says it waits folds under one line,
      // as what has waited long does in Needs you.
      const ready = items.filter((u) => !u.waits || posted[key(u)]), waits = items.filter((u) => u.waits && !posted[key(u)]);
      const folded = waits.length ? `<details class="stalled waits"${waitsOpen ? " open" : ""}><summary>${waits.length === 1 ? "1 waits, and says why" : `${waits.length} wait, and say why`}</summary>${waits.map(card).join("")}</details>` : "";
      box.innerHTML = items.length ? `<div class="untaken"><h3>Not the factory's yet</h3><p class="lede">Open issues a writer opened that the factory hasn't taken. Hand one over, and the factory drafts its change for you to ratify. One that names no Kind, Project or Code is planned as a PRD instead: the factory drafts the issues that carry it out. One that waits says why, in a <code>Waits:</code> line of its text.</p>${ready.map(card).join("")}${folded}</div>` : "";
      box.querySelector("details.waits")?.addEventListener("toggle", (e) => { waitsOpen = e.currentTarget.open; });
      tick();
    }
    box?.addEventListener("click", async (e) => {
      const b = e.target.closest("[data-untaken-ask], [data-untaken-post], [data-untaken-cancel]");
      if (!b || b.disabled) return;
      if (b.dataset.untakenAsk) {
        asked = b.dataset.untakenAsk;
        delete error[asked];
      } else if ("untakenCancel" in b.dataset) {
        asked = "";
      } else if (b.dataset.untakenPost) {
        const k = b.dataset.untakenPost, u = list.find((x) => key(x) === k);
        if (!u) return;
        busy = k;
        paint();
        try {
          const r = await actFetch("/act/api/comment", { method: "POST", headers: { "Content-Type": "application/json", "X-Invariant": "act" },
            body: JSON.stringify({ repo: u.repo, issue: u.number, body: `/invariant ${hand(u)}` }) });
          if (!r.ok) throw new Error((await r.text()).trim() || `HTTP ${r.status}`);
          posted[k] = { u, hand: hand(u), url: (await r.json()).url || u.url };
          asked = "";
        } catch (err) {
          error[k] = `Not posted: ${err.message}`;
        }
        busy = "";
      }
      paint();
    });
    return { refresh, paint };
  })();

  // ---------- the fleet: every repository as a star system ----------
  const STAGE_ANGLE = { queued: -90, asking: -30, ratifying: 30, building: 90, gate: 150, merged: 210 };
  const langClass = (l) => (l === "typescript" ? "ts-c" : l === "python" ? "py-c" : "go-c");
  function renderFleet(s) {
    const box = $("#fleet");
    const repos = (s.repos || []).filter((r) => inScope(r.name));
    box.innerHTML = repos.map((r, k) => systemCard(s, r, k)).join("");
    box.querySelectorAll("[data-model]").forEach((el) => el.addEventListener("click", () => {
      selectModel(el.dataset.model);
      $("#states").scrollIntoView({ behavior: REDUCED ? "auto" : "smooth" });
    }));
  }
  // issueWords says what an open issue is at, in a comet's or a dot's
  // tooltip: what the lane's chip says.
  function issueWords(is) {
    if (is.waiting?.kind === "stopped") return "the factory has stopped on it";
    if (is.plan) return planWords(is);
    if (is.waits) return "waiting for Codex's turn";
    if (is.doing && DOING[is.doing] && is.stage === "queued") return DOING[is.doing];
    return is.stage;
  }
  function spin(from, dur) {
    if (REDUCED) return "";
    const at = from + turned(dur);
    return `<animateTransform attributeName="transform" type="rotate" from="${at.toFixed(1)}" to="${(at + 360).toFixed(1)}" dur="${dur}s" repeatCount="indefinite"/>`;
  }
  function systemCard(s, r, k) {
    const c = 200, R = 176;
    const projects = s.projects.filter((p) => p.repo === r.name).sort((a, b) => a.states - b.states);
    const issues = s.issues.filter((i) => i.repo === r.name);
    const open = issues.filter((i) => i.open), merged = issues.filter((i) => i.stage === "merged");
    const n = projects.length, inner = 50, outer = R - 40;
    const orbitR = (i) => (n <= 1 ? (inner + outer) / 2 : inner + ((outer - inner) * i) / (n - 1));
    // A watcher whose every step waits for Codex's turn, or for one of its
    // agent slots, isn't working yet (#948, #958).
    const turns = r.factory?.waiting || [], slotWaits = r.factory?.slotWaits || [];
    const working = r.factory?.running && r.factory?.doing && (r.factory.steps || [{ issue: r.factory.issue }]).some((st) => !turns.includes(st.issue) && !slotWaits.includes(st.issue));
    const waitingTurn = r.factory?.running && !working && turns.length > 0;
    const ciRunning = r.gate && r.gate.status !== "completed";
    let g = `<defs>
      <radialGradient id="corona${k}"><stop offset="0" style="stop-color:var(--ink);stop-opacity:.55"/><stop offset=".35" style="stop-color:var(--ink);stop-opacity:.12"/><stop offset="1" style="stop-color:var(--ink);stop-opacity:0"/></radialGradient>
      <linearGradient id="tail${k}" x1="0" x2="1"><stop offset="0" style="stop-color:var(--hi);stop-opacity:0"/><stop offset="1" style="stop-color:var(--hi);stop-opacity:.9"/></linearGradient>
    </defs>`;
    g += `<circle class="outer" cx="${c}" cy="${c}" r="${R}"/>`;
    for (const [stage, a] of Object.entries(STAGE_ANGLE)) {
      const t = (a * Math.PI) / 180;
      g += `<circle class="station2" cx="${c + R * Math.cos(t)}" cy="${c + R * Math.sin(t)}" r="3.2"><title>${stage}</title></circle>`;
    }
    projects.forEach((p, i) => { g += `<circle class="orbitline" cx="${c}" cy="${c}" r="${orbitR(i)}"/>`; });
    // The star: brighter and quicker while the factory works here, with a blue ring while CI runs.
    g += `<circle cx="${c}" cy="${c}" r="${working ? 58 : 46}" fill="url(#corona${k})">${REDUCED ? "" : `<animate attributeName="r" values="${working ? "50;64;50" : "42;50;42"}" dur="${working ? 2.2 : 5}s" repeatCount="indefinite"/>`}</circle>`;
    if (ciRunning) g += `<circle cx="${c}" cy="${c}" r="16" fill="none" style="stroke:var(--ci)" stroke-width="2">${REDUCED ? "" : `<animate attributeName="r" values="14;34" dur="1.6s" repeatCount="indefinite"/><animate attributeName="opacity" values=".9;0" dur="1.6s" repeatCount="indefinite"/>`}</circle>`;
    g += `<circle class="star" cx="${c}" cy="${c}" r="9"/><circle cx="${c}" cy="${c}" r="4" style="fill:var(--accent)"/>`;
    projects.forEach((p, i) => {
      const orr = orbitR(i), pr = 4 + 2.4 * Math.log10(Math.max(10, p.states));
      const start = (i * 137.5 + k * 40) % 360, period = 46 + i * 23;
      const moons = merged.filter((m) => m.project === p.dir);
      const moonSvg = moons.map((m, j) => `<g>${spin(j * 120, 7 + j * 3)}<circle class="moon2" cx="${pr + 7 + j * 3}" cy="0" r="2"><title>${esc(ref(m.repo, m.number))} ${esc(m.title)}${m.byHand ? ": merged, finished by hand" : ""}</title></circle></g>`).join("");
      const tip = `${cap(p.name)} · ${p.dir}\n` + (p.receiptMissing ? "Receipt unavailable" : `${nf.format(p.states)} states · ${p.assurance}\n${p.bugs.filter((b) => b.caught).length}/${p.bugs.length} planted bugs caught`);
      g += `<g transform="translate(${c} ${c})"><g transform="rotate(${start})">${spin(start, period)}<g class="planet" data-model="${esc(p.model)}" transform="translate(${orr} 0)"><title>${esc(tip)}</title>
        <circle class="${p.receiptMissing ? "orbitline" : p.passed ? "holds" : "fails"}" r="${pr + 4}"/><circle class="body ${langClass(p.language)}" r="${pr}"/>${moonSvg}</g></g></g>`;
    });
    // Comets: open issues on the outer orbit, parked at their stage.
    open.forEach((is, j) => {
      const a = (STAGE_ANGLE[stoppedAt(is)] ?? -90) + j * 9, t = (a * Math.PI) / 180;
      const x = c + R * Math.cos(t), y = c + R * Math.sin(t);
      const cls = toneOf(is);
      const tailA = ((a - 28) * Math.PI) / 180;
      g += `<path d="M${c + R * Math.cos(tailA)} ${c + R * Math.sin(tailA)} A${R} ${R} 0 0 1 ${x} ${y}" fill="none" stroke="url(#tail${k})" stroke-width="3" stroke-linecap="round" opacity=".75"/>
        <circle class="comet-head ${cls}" cx="${x}" cy="${y}" r="6">${REDUCED ? "" : `<animate attributeName="r" values="5;7.5;5" dur="1.8s" repeatCount="indefinite"/>`}<title>${esc(ref(is.repo, is.number))} ${esc(is.title)}: ${esc(issueWords(is))}</title></circle>
        <text class="comet-label" x="${x + (x > c ? 10 : -10)}" y="${y - 10}" text-anchor="${x > c ? "start" : "end"}">#${esc(is.number)}</text>`;
    });
    // A shooting star crosses the system while the factory works in it.
    if (working && !REDUCED) g += `<line x1="40" y1="60" x2="120" y2="20" stroke="url(#tail${k})" stroke-width="2" stroke-linecap="round" opacity="0">
        <animate attributeName="opacity" values="0;1;0" dur="2.8s" repeatCount="indefinite"/>
        <animateTransform attributeName="transform" type="translate" values="-60 40; 280 -20" dur="2.8s" repeatCount="indefinite"/></line>`;
    const legend = projects.length
      ? projects.slice().reverse().map((p) => `<span data-model="${esc(p.model)}" title="${esc(p.dir)}"><i class="${langClass(p.language)}"></i>${esc(cap(p.name))}</span>`).join("")
      : `<span>No models yet. The first model it checks will orbit here.</span>`;
    const state = r.factory?.running ? `<span class="chip factory${waitingTurn ? "" : " pulse"} state"><i></i>${working ? "working" : waitingTurn ? "waiting its turn" : "watching"}</span>` : `<span class="chip state"><i></i>factory off</span>`;
    return `<article class="system${quiet(r.name)}" ${tag(r.name)}>
      <header><h3>${esc(r.short)}</h3><span class="meta">${esc(established(r.totals))} · ${open.length} open · ${r.totals.merged} merged</span>${state}</header>
      <svg class="map" viewBox="0 0 400 400" role="img" aria-label="${esc(r.short)}: ${esc(established(r.totals))}, ${open.length} open issues">${g}</svg>
      <div class="legend2">${legend}</div></article>`;
  }

  // ---------- projects as a table ----------
  function renderTable(s, ps) {
    const box = $("#projects");
    box.className = "tablewrap";
    box.innerHTML = `<table class="ptable"><thead><tr><th>Project</th><th>Evidence</th><th>States</th><th>Statements</th><th>Bugs caught</th><th>Ratified</th></tr></thead><tbody>${ps.map((p) => {
      const caught = p.bugs.filter((b) => b.caught).length;
      const who = p.ratified ? `@${esc(p.ratified.by)} on ${esc(ref(p.repo, p.ratified.issue))}` : esc(p.decision || "by hand");
      return `<tr class="${quiet(p.repo)}" ${tag(p.repo)} data-model="${esc(p.model)}"><td class="name">${esc(cap(p.name))}<div class="repo">${p.repo !== s.repo ? esc(short(p.repo)) + " · " : ""}${esc(p.dir)}</div></td>
        <td class="ev">${p.receiptMissing ? "Receipt unavailable" : `${esc([p.assurance, sampledBeside(p) && "tested (sampled)", p.coverage?.length && coverageShares(p)].filter(Boolean).join(" · "))}${p.passed ? "" : ` · <span class="bad">failed</span>`}`}${p.reader ? ` · <a href="${esc(p.reader.page)}" title="${esc(p.reader.message)}">${p.reader.status === "chart" ? "Chart and evidence" : "Evidence"}</a>` : ""}${p.receiptMissing ? "" : ` · <button type="button" class="linkish raw-graph" data-model="${esc(p.model)}">Raw state graph</button>`}${comparisonDiagnostic(p)}</td><td class="count">${p.receiptMissing ? "—" : nf.format(p.states)}</td><td class="count">${p.receiptMissing ? "—" : p.statements.length}</td>
        <td class="count ${!p.receiptMissing && caught === p.bugs.length ? "ok" : ""}">${p.receiptMissing ? "—" : `${caught}/${p.bugs.length}<div class="ev">${esc(bugReplayLabel(p))}</div>`}</td><td>${p.receiptMissing ? "—" : who}</td></tr>`;
    }).join("")}</tbody></table>`;
    loadReaderDetails(box);
    box.querySelectorAll(".raw-graph").forEach((el) => el.addEventListener("click", () => { selectModel(el.dataset.model); $("#states").scrollIntoView({ behavior: REDUCED ? "auto" : "smooth" }); }));
  }
  document.querySelectorAll(".viewtoggle button").forEach((b) => {
    b.setAttribute("aria-pressed", String(b.dataset.view === pview));
    b.addEventListener("click", () => {
      pview = b.dataset.view;
      try { localStorage.setItem("invariant-pview", pview); } catch (e) {}
      document.querySelectorAll(".viewtoggle button").forEach((x) => x.setAttribute("aria-pressed", String(x.dataset.view === pview)));
      if (state) render(state);
    });
  });

  $("#theme").addEventListener("click", () => {
    const next = document.documentElement.dataset.theme === "light" ? "dark" : "light";
    const root = document.documentElement;
    root.classList.add("theming");
    root.dataset.theme = next;
    try { localStorage.setItem("invariant-theme", next); } catch (e) {}
    document.querySelector('meta[name="theme-color"]').setAttribute("content", next === "light" ? "#f4f6f8" : "#090c11");
    readTheme();
    if (cosmos.g) { cosmos.prerender(); if (REDUCED) cosmos.frame(performance.now()); }
    setTimeout(() => root.classList.remove("theming"), 500);
  });
  document.querySelector('meta[name="theme-color"]').setAttribute("content", V.light ? "#f4f6f8" : "#090c11");

  // ---------- the running steps, live (#97) ----------
  // /api/live.json is read from the watcher's work directory, every few
  // seconds while a step runs. It holds counts, times and file paths only,
  // never the agent's code, words or thinking (D-0051). Each step the
  // watcher is running has a card of its own (D-0113).
  const LIVE_KINDS = [["read", "reading"], ["search", "searching"], ["list", "listing"], ["build", "building"], ["test", "test runs"], ["git", "version control"], ["edit", "editing"], ["gate", "gate runs"], ["check", "draft checks"], ["other", "other tools"]];
  const LIVE_NOW = { thinking: "Thinking", read: "Reading a file", search: "Searching the code", list: "Listing files", build: "Building", git: "Using version control", edit: "Writing code", gate: "Running the gate", check: "Checking the draft", test: "Running the tests", other: "Using a tool" };
  let live = null;
  // The cards shown, by their step's repository, issue and run, so each
  // one is kept across reads and its dial and strip never start over. A
  // card holds its step, its elements, and what it last showed: how many
  // marks and checks, and the file it lit.
  const cards = new Map();
  const cardKey = (l) => JSON.stringify([l.repo, l.issue, l.since, l.doing, l.run || ""]);
  const kilo = (n) => (n >= 1e6 ? `${(n / 1e6).toFixed(1)}M` : n >= 1e4 ? `${Math.round(n / 1e3)}k` : n >= 1e3 ? `${(n / 1e3).toFixed(1)}k` : String(n || 0));
  const bytes = (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${(n / 1024).toFixed(1)} KB` : `${n} B`);
  const clock = (s) => (s < 60 ? `${Math.floor(s)}s` : s < 3600 ? `${Math.floor(s / 60)}m ${String(Math.floor(s % 60)).padStart(2, "0")}s` : `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}m`);
  const runName = (l) => ({ check: "Draft check", test: "Test run" }[l.runsKind] || "Gate run");
  // A step's runs number from 1 again each time its agent tries again, so
  // once there's a second try each run is named with its own: "Try 2 · test
  // run 1". The names are in the runs' order.
  function runNames(l) {
    const runs = l.runs || [], tries = [];
    let at = 1;
    runs.forEach((r, i) => {
      if (i && r.run <= runs[i - 1].run) at++;
      tries.push(at);
    });
    const name = runName(l);
    return runs.map((r, i) => (at > 1 ? `Try ${tries[i]} · ${name.toLowerCase()} ${r.run}` : `${name} ${r.run}`));
  }

  // This choice belongs to this page alone. Reset even a checkbox a
  // browser restores, and clear again before entering its back/forward cache.
  const shellToggle = ACT ? $("#show-shell-commands") : null;
  let shellEpoch = 0;
  let liveReads = 0, liveAgain = 0, liveRequest = null;
  if (shellToggle) {
    shellToggle.checked = false;
    shellToggle.addEventListener("change", () => {
      clearShellCommands();
      loadLive();
    });
    window.addEventListener("pagehide", () => clearShellCommands(true));
    window.addEventListener("pageshow", (e) => {
      if (e.persisted) {
        clearShellCommands(true);
        loadLive();
      }
    });
  }

  function clearShellCommands(turnOff = false) {
    shellEpoch++;
    if (turnOff && shellToggle) shellToggle.checked = false;
    for (const l of live?.steps || []) delete l.commands;
    for (const c of cards.values()) {
      delete c.l?.commands;
      const box = $(".shell-commands", c.el);
      if (box) {
        box.replaceChildren();
        box.hidden = true;
      }
      c.commands = "";
    }
  }

  async function loadLive() {
    const read = ++liveReads, epoch = shellEpoch;
    const commands = !!shellToggle?.checked;
    clearTimeout(liveAgain);
    liveRequest?.abort();
    liveRequest = new AbortController();
    let wait = 12000;
    try {
      const url = ACT ? `/act/api/live.json${commands ? "?commands=1" : ""}` : "/api/live.json";
      const r = await (ACT ? actFetch : fetch)(url, { cache: "no-store", signal: liveRequest.signal });
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      const next = await r.json();
      // Only the newest poll, under the current page-local choice, may
      // replace the cards. Opting out invalidates even an already-read body.
      if (read !== liveReads || epoch !== shellEpoch) return;
      for (const l of next.steps || []) {
        if (!commands || !shellToggle?.checked || l.ended) delete l.commands;
      }
      live = next;
      renderLive();
      if ((live.steps || []).some((l) => !l.ended)) wait = 3000;
    } catch (e) {
      if (read === liveReads && ACT) clearShellCommands(true);
    } finally {
      liveAnswered();
      if (read === liveReads && !document.hidden) liveAgain = setTimeout(loadLive, wait);
    }
  }
  // A page nobody is looking at stops both of its reads, and reads at once
  // when it's shown again (#854).
  document.addEventListener("visibilitychange", () => {
    clearTimeout(again);
    clearTimeout(liveAgain);
    if (!document.hidden) { load(); loadLive(); }
  });

  // The steps to show: the ones running in the chosen repositories, or else
  // the ones that ended, in the live view's order.
  function liveSteps() {
    const steps = (live?.steps || []).filter((l) => inScope(l.repo));
    const running = steps.filter((l) => !l.ended);
    return running.length ? running : steps;
  }

  // put replaces what el shows only when it changed, so its times don't
  // blink and its animations don't start over, and fills its times at once.
  function put(el, html) {
    if (el.dataset.html === html) return;
    el.dataset.html = html;
    el.innerHTML = html;
    fillTimes(el);
  }

  // renderLive keeps a card for each step to show, in the live view's
  // order. A new step's card is made from the template and arrives, and a
  // card leaves when its step leaves the list.
  function renderLive() {
    const steps = liveSteps(), keys = steps.map(cardKey), box = $("#live-cards");
    const section = $("#live"), inbox = $("#inbox-block");
    section.hidden = !steps.length;
    // While a step runs, the live cards come first. Once every step shown
    // has ended, what needs a person comes first, and the steps that ended
    // follow it, each folded to its heading.
    const finished = steps.length > 0 && steps.every((l) => l.ended);
    section.classList.toggle("finished", finished);
    if (inbox) {
      if (finished && inbox.nextElementSibling !== section) inbox.after(section);
      else if (!finished && section.nextElementSibling !== inbox) inbox.before(section);
    }
    for (const [key, c] of cards) {
      if (keys.includes(key)) continue;
      stripSize.unobserve(c.strip);
      $(".shell-commands", c.el)?.replaceChildren();
      delete c.l?.commands;
      c.el.remove();
      cards.delete(key);
    }
    steps.forEach((l, i) => {
      let c = cards.get(keys[i]);
      if (!c) {
        const el = $("#live-card").content.firstElementChild.cloneNode(true);
        if (shellToggle) $(".fineprint", el).textContent = "Counts, times and file paths from the agent's transcript, read every few seconds while it works. Shell commands appear only when you enable them.";
        c = { key: keys[i], el, strip: $(".strip", el), marks: 0, runs: 0, lit: "" };
        cards.set(c.key, c);
        stripSize.observe(c.strip);
        // A step that ended shows its heading, and its run when asked.
        const made = c;
        $(".fold", el)?.addEventListener("click", () => {
          el.classList.toggle("open");
          renderCard(made);
        });
      }
      if (box.children[i] !== c.el) box.insertBefore(c.el, box.children[i] || null);
      // A new card comes in once. A class that held the entrance played it
      // again whenever the card, or the section it's in, moved on the page,
      // as both do when a choice in Show changes which steps show (#886).
      if (!c.l && !REDUCED && c.el.animate) c.el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 600, easing: "ease-out" });
      c.l = l;
      renderCard(c);
    });
  }

  // holderWords names the step whose run holds Codex's turn, or whose
  // operation holds an agent slot: "#944's build".
  const holderWords = (h) => `${ref(h.repo, h.issue)}'s ${h.doing === "formalizing" || h.doing === "answering" ? "draft" : "build"}`;
  // slotWords says what a step that waits for an agent slot waits on: "which
  // #944's build and #945's draft hold" (#958).
  const slotWords = (held) => {
    const words = held.map(holderWords);
    const list = words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
    return words.length ? `, which ${list} ${words.length === 1 ? "holds" : "hold"}` : "";
  };
  // renderCard shows a step on its card.
  function renderCard(c) {
    const { el, l } = c;
    el.classList.toggle("ended", !!l.ended);
    el.classList.toggle("waiting", !!(l.waits || l.slot) && !l.ended);
    if (!l.ended) el.classList.remove("open");
    const word = $(".live-word", el), fold = $(".fold", el);
    if (word) word.textContent = l.ended ? "Finished" : l.waits || l.slot ? "Waiting" : "Live";
    if (fold) {
      const open = el.classList.contains("open");
      fold.hidden = !l.ended;
      fold.textContent = open ? "Hide the run" : "Show the run";
      fold.setAttribute("aria-expanded", String(open));
    }
    const issue = state?.issues.find((i) => i.repo === l.repo && i.number === l.issue);
    // The live JSON says what the step does, or, once it has ended, that it
    // ended, so a finished card never reads as still running (#269).
    put($(".live-title", el), `${esc(l.title)} <span class="n">${esc(ref(l.repo, l.issue))}</span>${issue ? ` <q>${esc(issue.title)}</q>` : ""}${l.by ? ` <span class="by">by ${esc(l.by)}</span>` : ""}`);

    // What the agent is doing now, or how its run ended.
    let now;
    if (l.ended) now = `This step ended <span data-ago="${esc(l.ended)}"></span>${l.agent ? `. The agent ${esc(l.agent)}` : ""}.`;
    // A Codex run that waits for its turn hasn't started, and says what it
    // waits for, and on whom, when the page can tell (#948).
    else if (l.waits) now = `<b>Waiting for Codex's turn</b>${l.heldBy ? `, which ${esc(holderWords(l.heldBy))} holds` : ""}. Its time starts when its turn comes · waiting <span data-since="${esc(l.waits)}"></span>`;
    // A step that waits for one of its watcher's agent slots hasn't started
    // its run, and says which steps hold the slots, as its watcher records
    // them (#958).
    else if (l.slot) now = `<b>Waiting for an agent slot</b>${esc(slotWords(l.slot.heldBy || []))}. Its time starts when its run does · waiting <span data-since="${esc(l.slot.since)}"></span>`;
    else if (l.agent) now = `<b>The agent ${esc(l.agent)}.</b> The factory is checking its work.`;
    else {
      // How long it's been at it: this stretch of thinking, or the tool
      // call still waiting for its result.
      const at = l.now && [...(l.marks || [])].reverse().find((m) => !m.until && (l.now === "thinking" ? m.kind === "think" : m.kind === l.now));
      now = `<b>${esc(LIVE_NOW[l.now] || "Working")}</b>${at ? ` for <span data-since="${esc(at.at)}"></span>` : ""}`;
      if (l.last) now += ` · last activity <span data-ago="${esc(l.last)}"></span>`;
    }
    put($(".live-now", el), now);

    const calls = Object.values(l.tools || {}).reduce((a, b) => a + b, 0);
    const thinking = l.thinkingPending ? "Pending" : l.thinkingExact ? nf.format(l.thinking) : `≈${kilo(l.thinking)}`;
    const stats = [["Turns", nf.format(l.turns || 0), ""], ["Thinking", thinking, l.thinkingPending ? "reported when the run ends" : "tokens"], ["Tool calls", nf.format(calls), ""]];
    // An agent that doesn't report what it holds in context gets no figure
    // for it, not a zero.
    if (l.context) stats.splice(2, 0, ["Holds", kilo(l.context), "tokens in context"]);
    if (l.output) stats.push(["Wrote", kilo(l.output), "output tokens"]);
    put($(".live-stats", el), stats.map(([k, v, u]) => `<div class="stat"><span class="k">${k}</span><b>${v}</b>${u ? `<span class="u">${u}</span>` : ""}</div>`).join(""));

    put($(".legend", el), LIVE_KINDS.filter(([k]) => l.tools?.[k]).map(([k, word]) => `<span class="lg ${k}"><i></i>${word} ${nf.format(l.tools[k])}</span>`).join("")
      + (!l.thinkingPending && (l.thinking || l.thinkingExact) ? `<span class="lg think"><i></i>thinking ${thinking} tokens</span>` : ""));

    renderShellCommands(c);

    const named = runNames(l);
    put($(".live-runs", el), (l.runs || []).map((r, i) => `<span class="chip ${r.passed ? "holds" : "bug"}"><i></i>${named[i]} ${r.passed ? "passed" : "failed"}${!r.passed && r.failed?.length ? `: ${esc(r.failed.join(", "))}` : ""}</span>`).join(""));

    const files = l.files || [], shown = files.slice(0, 12);
    put($(".live-files", el), !files.length ? `<div class="muted">No files touched yet.</div>` : `<div class="k">Files it touched</div>` + shown.map((f) => {
      const cut = f.path.lastIndexOf("/") + 1;
      const fresh = f.lit && f.path !== c.lit && !REDUCED;
      return `<div class="file${f.lit ? " lit" : ""}${fresh ? " fresh" : ""}"><code><span class="dir">${esc(f.path.slice(0, cut))}</span>${esc(f.path.slice(cut))}</code>`
        + `<span class="counts">${f.reads ? `<span class="r">read ${f.reads}</span>` : ""}${f.edits ? `<span class="e">edited ${f.edits}</span>` : ""}</span><span class="size">${f.size > 0 ? esc(bytes(f.size)) : ""}</span></div>`;
    }).join("") + (files.length > shown.length ? `<div class="more">and ${files.length - shown.length} more</div>` : ""));
    c.lit = files.find((f) => f.lit)?.path || "";

    tickCard(c, true);
    c.marks = (l.marks || []).length;
    c.runs = (l.runs || []).length;
  }

  function renderShellCommands(c) {
    const box = $(".shell-commands", c.el);
    if (!box) return;
    if (!shellToggle?.checked || c.l.ended || !Array.isArray(c.l.commands)) {
      box.replaceChildren();
      box.hidden = true;
      c.commands = "";
      return;
    }
    const value = JSON.stringify(c.l.commands);
    if (c.commands !== value) {
      const fragment = document.createDocumentFragment();
      for (const command of c.l.commands) {
        const row = document.createElement("div"), meta = document.createElement("div"), text = document.createElement("pre");
        row.className = "shell-command";
        meta.className = "shell-command-meta";
        meta.textContent = `${command.kind} · Started ${command.at}${command.until ? ` · Ended ${command.until}` : " · Running"}`;
        // Commands are transcript data: preserve every character as inert
        // text, without links, HTML, syntax interpretation or execution.
        text.textContent = command.command;
        row.append(meta, text);
        fragment.append(row);
      }
      if (!c.l.commands.length) {
        const empty = document.createElement("p");
        empty.className = "muted";
        empty.textContent = "No shell commands in this step yet.";
        fragment.append(empty);
      }
      box.replaceChildren(fragment);
      c.commands = value;
    }
    box.hidden = false;
  }

  // liveTick moves every card's dial and strip's clock.
  function liveTick() {
    if ($("#live").hidden) return;
    for (const c of cards.values()) tickCard(c, false);
  }

  // tickCard moves a card's dial and its strip's clock. Only a render with
  // new data lands new marks. The dial is drawn once for each step and then
  // moved, so its motion never starts over: with a limit, its ring fills
  // toward it; without one, a hand sweeps the ring once a minute.
  function tickCard(c, landing) {
    const l = c.l;
    // A run that waits for its turn has no clock yet (#948), and neither
    // does a step that waits for an agent slot (#958).
    if ((l.waits || l.slot) && !l.ended) return;
    const end = l.ended ? T(l.ended) : Date.now();
    // A Codex run's time starts with its turn, as its time limit does.
    const elapsed = Math.max(0, (end - (T(l.turn) || T(l.since))) / 1000);
    const C = 2 * Math.PI * 52;
    const dial = $(".dial", c.el), key = `${c.key}|${l.limit || 0}|${!!l.ended}`;
    if (dial.dataset.key !== key) {
      dial.dataset.key = key;
      dial.innerHTML = `<svg viewBox="0 0 128 128" role="img"><circle cx="64" cy="64" r="52" class="track"/>`
        + `<circle cx="64" cy="64" r="52" class="arc"/><text x="64" y="62" class="big"></text><text x="64" y="84" class="small"></text></svg>`;
    }
    const arc = $(".arc", dial);
    if (l.limit) {
      const frac = Math.min(1, elapsed / l.limit);
      arc.setAttribute("class", `arc fill ${frac > 0.95 ? "bug" : frac > 0.8 ? "people" : "accent"}`);
      arc.setAttribute("stroke-dasharray", `${(C * frac).toFixed(1)} ${C.toFixed(1)}`);
      arc.style.transform = "rotate(-90deg)";
      $(".small", dial).textContent = `of ${dur(l.limit)}`;
    } else {
      // The angle only grows, so the hand never turns back at the top.
      arc.setAttribute("class", `arc hand${l.ended ? " still" : ""}`);
      arc.setAttribute("stroke-dasharray", `26 ${C.toFixed(1)}`);
      arc.style.transform = `rotate(${(elapsed * 6 - 90).toFixed(1)}deg)`;
      $(".small", dial).textContent = l.ended ? "it ran" : "running";
    }
    $(".big", dial).textContent = clock(elapsed);
    $("svg", dial).setAttribute("aria-label", `${clock(elapsed)}${l.limit ? ` of ${dur(l.limit)}` : ""}`);
    drawStrip(c, end, landing);
  }

  // The heartbeat: the step's whole run in time. A tick per tool call,
  // colored by kind, a band per stretch of thinking, brighter the faster it
  // thought, and a diamond per check, green when it passed.
  function drawStrip(c, end, landing) {
    const l = c.l, box = c.strip;
    const W = Math.max(280, box.clientWidth), H = 100, top = 16, bottom = 70;
    const marks = l.marks || [];
    const t0 = T(l.turn) || T(l.since) || (marks[0] ? T(marks[0].at) : end);
    const span = Math.max(60000, end - t0);
    // The strip is drawn again only when it would look different: something
    // new on it, another width, or enough time gone that it moves a pixel. A
    // finished one is drawn once. Every redraw replaces its elements, which
    // drops a tooltip under the pointer (#845).
    const last = marks[marks.length - 1];
    const what = JSON.stringify([W, t0, marks.length, last?.until, (l.runs || []).length, !!l.ended]);
    // As a running step's time grows, what's on its strip slides left: by
    // this many pixels since it was last drawn, at most.
    const moved = l.ended ? 0 : ((W - 16) * (end - (c.drawnEnd || 0))) / span;
    if (!landing && c.drawn === what && moved < 1) return;
    c.drawn = what;
    c.drawnEnd = end;
    // What breathes or blinks takes its phase from the page's clock, so a
    // redraw doesn't start it over.
    box.style.setProperty("--phase", `-${Math.round(performance.now())}ms`);
    const x = (t) => 8 + ((T(t) - t0) / span) * (W - 16);
    const parts = [];
    const steps = [60, 300, 600, 900, 1800, 3600, 7200].map((s) => s * 1000);
    const step = steps.find((s) => span / s <= Math.max(3, Math.floor(W / 90))) || 7200000;
    for (let g = Math.ceil(t0 / step) * step; g < end; g += step) {
      const gx = x(g).toFixed(1);
      parts.push(`<line x1="${gx}" x2="${gx}" y1="${top - 8}" y2="${bottom + 4}" class="grid"/><text x="${gx}" y="${H - 4}" class="tick">${esc(clockOf(g))}</text>`);
    }
    for (const m of marks) {
      if (m.kind !== "think") continue;
      const a = x(m.at), stop = m.until ? T(m.until) : end, b = x(stop);
      const rate = Math.min(1, (m.tokens || 0) / Math.max(0.2, (stop - T(m.at)) / 60000) / 9000);
      parts.push(`<rect x="${a.toFixed(1)}" y="${top + 9}" width="${Math.max(2, b - a).toFixed(1)}" height="${bottom - top - 18}" rx="4" class="think${m.until ? "" : " on"}" fill-opacity="${(0.22 + 0.6 * rate).toFixed(2)}"><title>Thinking, ≈${kilo(m.tokens)} tokens</title></rect>`);
    }
    // A tool call that ran a while, or is still running, is a band in its
    // color from its start to its end, or to now.
    for (const m of marks) {
      if (m.kind === "think") continue;
      const open = !m.until && !l.ended;
      const stop = m.until ? T(m.until) : open ? end : 0;
      if (stop - T(m.at) < 8000) continue;
      const a = x(m.at);
      parts.push(`<rect x="${a.toFixed(1)}" y="${top + 9}" width="${Math.max(2, x(stop) - a).toFixed(1)}" height="${bottom - top - 18}" rx="4" class="span ${esc(m.kind)}${open ? " on" : ""}"><title>${esc(LIVE_NOW[m.kind] || m.kind)} for ${esc(clock((stop - T(m.at)) / 1000))}</title></rect>`);
    }
    marks.forEach((m, i) => {
      if (m.kind === "think") return;
      const mx = x(m.at).toFixed(1);
      const land = landing && i >= c.marks && !REDUCED ? ` new" style="animation-delay:${Math.min(i - c.marks, 60) * 14}ms` : "";
      const times = m.until ? `${clockOf(m.at)}–${clockOf(m.until)} · ${clock(Math.max(0, (T(m.until) - T(m.at)) / 1000))}` : `${clockOf(m.at)}${!l.ended ? " · running" : ""}`;
      parts.push(`<line x1="${mx}" x2="${mx}" y1="${top}" y2="${bottom}" class="tool ${esc(m.kind)}${land}"><title>${esc(LIVE_NOW[m.kind] || m.kind)} · ${esc(times)}</title></line>`);
    });
    const named = runNames(l);
    (l.runs || []).forEach((r, i) => {
      if (!r.at) return;
      const label = `${named[i]} ${r.passed ? "passed" : "failed"}${!r.passed && r.failed?.length ? ": " + r.failed.join(", ") : ""}`;
      const flash = landing && i >= c.runs && !REDUCED ? " new" : "";
      parts.push(`<g transform="translate(${x(r.at).toFixed(1)} ${bottom + 12})"><path d="M0 -7L7 0L0 7L-7 0Z" class="checkpoint ${r.passed ? "pass" : "fail"}${flash}"><title>${esc(label)}</title></path></g>`);
    });
    if (!l.ended) {
      const nx = x(end).toFixed(1);
      parts.push(`<line x1="${nx}" x2="${nx}" y1="${top - 10}" y2="${bottom + 6}" class="nowline"/><circle cx="${nx}" cy="${top - 10}" r="3.5" class="nowdot"/>`);
    }
    const said = `${marks.filter((m) => m.kind !== "think").length} tool calls and ${marks.filter((m) => m.kind === "think").length} stretches of thinking over ${clock(span / 1000)}`;
    box.innerHTML = `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(said)}">${parts.join("")}</svg>`;
  }
  // A card's strip is drawn again when its width changes.
  const stripSize = new ResizeObserver((entries) => {
    for (const e of entries) {
      const c = [...cards.values()].find((c) => c.strip === e.target);
      if (c) tickCard(c, false);
    }
  });

  cosmos.init();
  dgraph.init();
  load();
  loadLive();
  setInterval(tick, 1000);
})();
