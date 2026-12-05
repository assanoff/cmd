// fm.js — the player.
//
// One <audio> element lives outside #main, and htmx swaps only #main when a
// link is followed, so playback carries on while the library is browsed.
// Anything carrying data-ep describes an episode; inside it, data-play plays
// it and data-seek="<seconds>" plays it from there. A page with data-view is
// the page of one episode: its chapters and transcript follow the audio
// whenever that episode is the one playing.
(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const audio = $("audio");
  const bar = $("player");
  const ui = {
    art: $("p-art"), title: $("p-title"), sub: $("p-sub"), play: $("p-play"),
    cur: $("p-cur"), dur: $("p-dur"), track: $("p-track"), fill: $("p-fill"),
    ticks: $("p-ticks"), speed: $("p-speed"),
  };
  const SPEEDS = [1, 1.25, 1.5, 1.75, 2, 0.75];

  // Storage can be missing or refuse (private windows); the player must
  // work without it.
  const store = {
    get(k) { try { return localStorage.getItem(k); } catch { return null; } },
    set(k, v) { try { localStorage.setItem(k, v); } catch { /* none */ } },
  };

  let ep = null;       // the episode in the player
  let chapters = [];   // [{start, title}]
  let view = null;     // the episode page on screen: rows and cues to light up
  let savedAt = 0;
  let pending = null;  // a seek asked for before the audio could take it

  const fmt = (t) => {
    t = Math.max(0, Math.floor(t || 0));
    const h = Math.floor(t / 3600), m = Math.floor((t % 3600) / 60), s = t % 60;
    const ss = String(s).padStart(2, "0");
    return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
  };

  const duration = () =>
    isFinite(audio.duration) && audio.duration > 0 ? audio.duration : (ep ? ep.duration : 0);

  function describe(el) {
    const d = el.closest("[data-ep]").dataset;
    return {
      id: d.ep, src: d.src, title: d.title, show: d.show, art: d.art,
      page: d.page, chapters: d.chapters, duration: Number(d.duration) || 0,
    };
  }

  // ── loading ────────────────────────────────────────────────────────────

  function load(next, at, play) {
    if (!ep || ep.id !== next.id) {
      if (ep) savePosition();
      ep = next;
      chapters = [];
      pending = null;
      audio.src = next.src;
      audio.playbackRate = Number(store.get("fm:speed")) || 1;
      ui.title.textContent = next.title;
      ui.title.href = next.page;
      ui.sub.textContent = next.show;
      ui.art.hidden = !next.art;
      if (next.art) ui.art.src = next.art;
      ui.dur.textContent = fmt(next.duration);
      bar.hidden = false;
      document.body.classList.add("has-player");
      store.set("fm:last", JSON.stringify(next));
      mediaSession(next);
      fetchChapters(next);
      if (at == null) {
        const pos = Number(store.get("fm:pos:" + next.id)) || 0;
        if (pos > 10 && (!next.duration || pos < next.duration - 30)) at = pos;
      }
    }
    if (at != null) seek(at);
    if (play) audio.play().catch(() => {});
    paint();
  }

  function fetchChapters(next) {
    if (!next.chapters) return;
    fetch(next.chapters)
      .then((r) => (r.ok ? r.json() : null))
      .then((doc) => {
        if (!doc || !ep || ep.id !== next.id) return;
        chapters = (doc.chapters || []).map((c) => ({ start: c.startTime, title: c.title }));
        drawTicks();
        update();
      })
      .catch(() => {});
  }

  function seek(t) {
    t = Math.max(0, t);
    if (audio.readyState >= 1) {
      audio.currentTime = Math.min(t, duration() || t);
    } else {
      pending = t;
    }
    update(t);
  }

  const skip = (by) => seek(audio.currentTime + by);

  function chapterAt(t) {
    let i = -1;
    for (let k = 0; k < chapters.length && chapters[k].start <= t + 0.25; k++) i = k;
    return i;
  }

  function prevChapter() {
    const t = audio.currentTime, i = chapterAt(t);
    if (i < 0) return seek(0);
    // Early in a chapter, go to the one before, as a CD player does.
    seek(t - chapters[i].start > 3 || i === 0 ? chapters[i].start : chapters[i - 1].start);
  }

  function nextChapter() {
    const i = chapterAt(audio.currentTime);
    if (i + 1 < chapters.length) seek(chapters[i + 1].start);
  }

  function savePosition() {
    if (ep) store.set("fm:pos:" + ep.id, String(Math.floor(audio.currentTime)));
  }

  // ── drawing ────────────────────────────────────────────────────────────

  function drawTicks() {
    ui.ticks.replaceChildren();
    const d = duration();
    if (!d) return;
    for (const c of chapters.slice(1)) {
      const i = document.createElement("i");
      i.style.left = (100 * c.start / d) + "%";
      ui.ticks.append(i);
    }
  }

  function update(at) {
    if (!ep) return;
    const t = at ?? pending ?? audio.currentTime, d = duration();
    ui.cur.textContent = fmt(t);
    ui.dur.textContent = fmt(d);
    ui.fill.style.width = d ? Math.min(100, (100 * t) / d) + "%" : "0";
    const c = chapterAt(t);
    ui.sub.textContent = c >= 0 ? chapters[c].title : ep.show;
    highlight(t);
    if (Date.now() - savedAt > 5000) {
      savedAt = Date.now();
      savePosition();
    }
  }

  // paint marks every element of the playing episode, so its buttons show
  // "pause" wherever they are.
  function paint() {
    bar.classList.toggle("is-paused", audio.paused);
    document.querySelectorAll("[data-ep].is-playing").forEach((el) => el.classList.remove("is-playing"));
    if (ep && !audio.paused) {
      document.querySelectorAll(`[data-ep="${CSS.escape(ep.id)}"]`).forEach((el) => el.classList.add("is-playing"));
    }
  }

  // ── the episode page ───────────────────────────────────────────────────

  function scan() {
    const root = document.querySelector("#main [data-view]");
    view = null;
    if (root) {
      const items = (sel) => [...root.querySelectorAll(sel)].map((el) => ({ el, start: Number(el.dataset.seek) }));
      view = {
        id: root.dataset.view,
        rows: items(".chapters tr[data-seek]"),
        cues: items(".cue"),
        box: $("transcript"),
        row: -1, cue: -1, touched: 0,
      };
      if (view.box) {
        const touch = () => { view.touched = Date.now(); };
        view.box.addEventListener("wheel", touch, { passive: true });
        view.box.addEventListener("touchmove", touch, { passive: true });
      }
      const follow = $("follow");
      if (follow) {
        follow.checked = store.get("fm:follow") !== "0";
        follow.addEventListener("change", () => store.set("fm:follow", follow.checked ? "1" : "0"));
      }
      // A link to a moment, ?t=<seconds>, cues the episode there; the
      // browser will not start playing without a click.
      const t = new URLSearchParams(location.search).get("t");
      if (t !== null && (!ep || ep.id !== view.id || audio.paused)) load(describe(root), Number(t), false);
    }
    paint();
    if (ep) highlight(audio.currentTime, true);
  }

  // last returns the index of the last item that starts at or before t.
  function last(list, t) {
    let lo = 0, hi = list.length - 1, at = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (list[mid].start <= t + 0.05) { at = mid; lo = mid + 1; } else hi = mid - 1;
    }
    return at;
  }

  function highlight(t, jump) {
    if (!view || !ep || view.id !== ep.id) return;
    const r = last(view.rows, t);
    if (r !== view.row) {
      view.rows[view.row]?.el.classList.remove("current");
      view.rows[r]?.el.classList.add("current");
      view.row = r;
    }
    const c = last(view.cues, t);
    if (c !== view.cue || jump) {
      view.cues[view.cue]?.el.classList.remove("current");
      view.cues[c]?.el.classList.add("current");
      view.cue = c;
      const follow = $("follow");
      // Someone scrolling the transcript is reading it: leave it alone a while.
      if (c >= 0 && view.box && (!follow || follow.checked) && Date.now() - view.touched > 4000) {
        const el = view.cues[c].el;
        view.box.scrollTo({ top: el.offsetTop - view.box.clientHeight / 3, behavior: jump ? "auto" : "smooth" });
      }
    }
  }

  // ── input ──────────────────────────────────────────────────────────────

  document.addEventListener("click", (e) => {
    if (e.target.closest("a[target], a[download], [data-copy]")) {
      const btn = e.target.closest("[data-copy]");
      if (btn) copy(btn);
      return;
    }
    const play = e.target.closest("[data-play]");
    if (play && play.closest("[data-ep]")) {
      e.preventDefault();
      const next = describe(play);
      if (ep && ep.id === next.id && !audio.paused) audio.pause();
      else load(next, null, true);
      return;
    }
    const at = e.target.closest("[data-seek]");
    if (at && at.closest("[data-ep]") && !String(getSelection())) {
      e.preventDefault();
      load(describe(at), Number(at.dataset.seek), true);
    }
  });

  function copy(btn) {
    const input = $(btn.dataset.copy);
    const done = () => {
      btn.textContent = "Copied";
      setTimeout(() => { btn.textContent = "Copy"; }, 1500);
    };
    // The clipboard API needs a secure context, and a phone on the local
    // network reaches this over plain http.
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(input.value).then(done, () => {});
      return;
    }
    input.select();
    try { if (document.execCommand("copy")) done(); } catch { /* select is enough */ }
  }

  ui.play.addEventListener("click", () => (audio.paused ? audio.play().catch(() => {}) : audio.pause()));
  $("p-back").addEventListener("click", () => skip(-15));
  $("p-fwd").addEventListener("click", () => skip(30));
  $("p-prev").addEventListener("click", prevChapter);
  $("p-next").addEventListener("click", nextChapter);
  ui.speed.addEventListener("click", () => {
    const next = SPEEDS[(SPEEDS.indexOf(audio.playbackRate) + 1) % SPEEDS.length] || 1;
    audio.playbackRate = next;
    store.set("fm:speed", String(next));
  });

  function scrub(e) {
    const r = ui.track.getBoundingClientRect();
    seek(Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)) * duration());
  }
  ui.track.addEventListener("pointerdown", (e) => {
    ui.track.setPointerCapture(e.pointerId);
    scrub(e);
    ui.track.addEventListener("pointermove", scrub);
  });
  ui.track.addEventListener("pointerup", () => ui.track.removeEventListener("pointermove", scrub));

  document.addEventListener("keydown", (e) => {
    if (!ep || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.target.closest("input, textarea, select, button, [contenteditable]")) return;
    const keys = {
      " ": () => (audio.paused ? audio.play().catch(() => {}) : audio.pause()),
      ArrowLeft: () => (e.shiftKey ? prevChapter() : skip(-15)),
      ArrowRight: () => (e.shiftKey ? nextChapter() : skip(30)),
    };
    if (keys[e.key]) {
      e.preventDefault();
      keys[e.key]();
    }
  });

  // ── the audio element ──────────────────────────────────────────────────

  audio.addEventListener("timeupdate", () => update());
  audio.addEventListener("loadedmetadata", () => {
    if (pending !== null) {
      audio.currentTime = pending;
      pending = null;
    }
    drawTicks();
    update();
  });
  audio.addEventListener("seeked", () => update());
  audio.addEventListener("play", paint);
  audio.addEventListener("pause", () => { paint(); savePosition(); });
  audio.addEventListener("ratechange", () => { ui.speed.textContent = audio.playbackRate + "×"; });
  audio.addEventListener("ended", () => { if (ep) store.set("fm:pos:" + ep.id, "0"); });
  // A file moved or deleted since it was last played: say so in the bar.
  audio.addEventListener("error", () => { ui.sub.textContent = "cannot play this file"; });
  addEventListener("pagehide", savePosition);

  function mediaSession(next) {
    if (!("mediaSession" in navigator)) return;
    navigator.mediaSession.metadata = new MediaMetadata({
      title: next.title, artist: next.show,
      artwork: next.art ? [{ src: new URL(next.art, location.href).href }] : [],
    });
    const actions = {
      play: () => audio.play(), pause: () => audio.pause(),
      seekbackward: () => skip(-15), seekforward: () => skip(30),
      previoustrack: prevChapter, nexttrack: nextChapter,
      seekto: (d) => seek(d.seekTime),
    };
    for (const [name, fn] of Object.entries(actions)) {
      try { navigator.mediaSession.setActionHandler(name, fn); } catch { /* unsupported */ }
    }
  }

  // ── start ──────────────────────────────────────────────────────────────

  document.body.addEventListener("htmx:afterSettle", scan);
  document.body.addEventListener("htmx:historyRestore", scan);

  // The episode last played comes back, paused where it was left.
  try {
    const saved = JSON.parse(store.get("fm:last") || "null");
    if (saved && saved.src) load(saved, null, false);
  } catch { /* nothing saved */ }
  scan();
})();
