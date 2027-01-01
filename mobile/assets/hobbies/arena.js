// Shared, bundled practice UI. Native hosts grant only scoped Hobbies operations.
(() => {
  const array = (n, f = (i) => i) => Array.from({ length: n }, (_, i) => f(i));
  const rnd = (n) => Math.floor(Math.random() * n),
    pick = (a) => a[rnd(a.length)];
  const shuffle = (a) => {
    const b = Array.from(a);
    for (let i = b.length - 1; i > 0; --i) {
      let j = rnd(i + 1);
      [b[i], b[j]] = [b[j], b[i]];
    }
    return b;
  };
  const day = (t) => new Date(t).toISOString().slice(0, 10);
  const now = () => Date.now(),
    today = () => day(now()),
    ms = 86400000;
  const cap = (n, l, h) => Math.min(h, Math.max(l, n)),
    pct = (a) => Math.round((a.correct * 100) / a.total);
  // Pure rules are shared by all three clients. No account state is exposed.
  const operators = ["+", "−", "×", "÷"];
  function combine(left, op, right) {
    if (op === "+") return left + right;
    if (op === "−" && left > right) return left - right;
    if (op === "×") return left * right;
    if (op === "÷" && right > 0 && left % right === 0) return left / right;
    return null;
  }
  function mergePair(numbers, i, j, op) {
    if (i === j || !numbers[i] || !numbers[j]) return null;
    const value = combine(numbers[i], op, numbers[j]);
    if (value === null) return null;
    return [...numbers.filter((_, k) => k !== i && k !== j), value];
  }
  function make24(numbers) {
    if (numbers.length === 1) return numbers[0] === 24 ? [] : null;
    for (let i = 0; i < numbers.length; i++)
      for (let j = 0; j < numbers.length; j++) {
        if (i === j) continue;
        for (const op of operators) {
          if (i > j && (op === "+" || op === "×")) continue;
          const next = mergePair(numbers, i, j, op);
          if (!next) continue;
          const steps = make24(next);
          if (steps) return [[i, j, op], ...steps];
        }
      }
    return null;
  }
  const totals = (values) =>
    array(6, (i) => {
      const offset = i < 3 ? i * 3 : i - 3,
        stride = i < 3 ? 1 : 3;
      return (
        values[offset] + values[offset + stride] + values[offset + stride * 2]
      );
    });
  function longestRun(days) {
    let previous = -Infinity,
      best = 0,
      streak = 0;
    for (const day of Object.keys(days)
      .filter((d) => days[d] > 0)
      .sort()) {
      const t = Date.parse(day);
      streak = t - previous === ms ? streak + 1 : 1;
      previous = t;
      best = Math.max(best, streak);
    }
    return best;
  }
  const chronological = (a, b) => a.to < b.from || b.to < a.from;
  const courses = [
    "Make 24",
    "Sum grid",
    "Math relay",
    "Map hunt",
    "Time travel",
  ];
  window.gameTraining = Object.freeze({
    mergePair,
    make24,
    totals,
    longestRun,
    chronological,
  });
  const mobile = window.LifePractice;
  let uid = 0;
  const requests = new Map();
  function bridge(type, body) {
    return new Promise((ok, no) => {
      const id = ++uid;
      requests.set(id, { ok, no });
      mobile.postMessage(JSON.stringify({ id, type, body }));
    });
  }
  window.practiceReply = (id, data, fail) => {
    const p = requests.get(id);
    if (p) {
      requests.delete(id);
      fail ? p.no(Error("Unavailable")) : p.ok(data);
    }
  };
  function node(tag, cls, text) {
    const el = document.createElement(tag);
    if (cls) el.className = cls;
    if (text !== undefined) el.textContent = String(text);
    return el;
  }
  const div = (cls, ...items) => {
    const el = node("div", cls);
    el.append(
      ...items.filter((x) => x !== null && x !== undefined && x !== false),
    );
    return el;
  };
  const row = (...items) => div("bar", ...items),
    small = (text) => node("small", "", text),
    heading = (text) => node("h2", "", text),
    title = (text) => node("strong", "", text),
    cue = (text) => div("cue", text),
    over = (text) => div("over", text);
  function btn(label, fn, cls = "") {
    const b = node("button", cls, label);
    b.type = "button";
    b.onclick = fn;
    return b;
  }
  const main = (label, fn) => btn(label, fn, "prime");
  const progress = (n, max = 100) => {
    const bar = node("progress");
    bar.value = n;
    bar.max = max;
    bar.setAttribute("aria-label", n + " of " + max);
    return bar;
  };
  function select(label, values, value, change) {
    const s = node("select");
    s.setAttribute("aria-label", label);
    for (const x of values) s.append(new Option(x, x));
    s.value = value;
    s.onchange = () => change(s.value);
    return s;
  }
  function input(label, value = "") {
    const i = node("input", "wide");
    i.setAttribute("aria-label", label);
    i.placeholder = label;
    i.autocomplete = "off";
    i.value = value;
    return i;
  }
  function fold(name, ...children) {
    const el = node("details");
    el.append(node("summary", "", name), ...children);
    return el;
  }
  function mat(cols, n, fn) {
    const el = div("mat");
    el.style.gridTemplateColumns = "repeat(" + cols + ",minmax(0,1fr))";
    el.append(...array(n, fn));
    return el;
  }
  // Original vector artwork. Bundling it here keeps the native offline document
  // independent of fonts, image services and WebView file permissions.
  function artwork(view, drawing) {
    const image = node("img", "game-art");
    image.alt = "";
    image.draggable = false;
    image.src =
      "data:image/svg+xml;charset=utf-8," +
      encodeURIComponent(
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' +
          view +
          '">' +
          drawing +
          "</svg>",
      );
    return image;
  }
  const signalScene = () =>
    artwork(
      "360 260",
      `
    <defs>
      <linearGradient id="sun" x2="0" y2="1"><stop stop-color="#fff7ab"/><stop offset="1" stop-color="#ff9c4f"/></linearGradient>
    </defs>
    <circle cx="191" cy="135" r="100" fill="url(#sun)"/>
    <g fill="none" stroke="#fffbd6" opacity=".35">
      <circle cx="191" cy="135" r="113"/><circle cx="191" cy="135" r="127"/>
    </g>
      <path fill="#b85434" d="M0 167L47 132L110 147L231 99L300 146L360 118V260H0Z"/>
      <path fill="#662c36" d="M0 172L72 147L138 176L245 145L303 178L360 166V260H0Z"/>
      <path fill="#281a2a" d="M0 217Q92 203 134 185L201 165L360 205V260H0Z"/>
      <path d="M126 198L162 70L197 198M135 167L182 150L148 128L171 103H156L176 128L141 150L188 167L126 198M135 167L197 198" stroke="#382033" stroke-width="6" stroke-linejoin="round" fill="none"/>
      <circle cx="162" cy="73" r="11" fill="#d84c29"/><circle cx="162" cy="73" r="5" fill="#ffed94"/>
      <path fill="none" stroke="#a44928" stroke-width="5" stroke-linecap="round" d="M146 58Q132 73 146 88M178 58Q192 73 178 88M135 47Q110 73 135 99M189 47Q214 73 189 99"/>
      <path fill="#180f20" d="M0 227L96 200L192 232L287 187L360 200V260H0Z"/>
      <g fill="#ffbe54"><rect x="246" y="149" width="31" height="7" rx="3.5"/><circle cx="287" cy="152" r="4"/><circle cx="300" cy="152" r="4"/></g>
    <path fill="#fffbd0" d="M57 64L60 76L72 79L60 82L57 94L54 82L42 79L54 76ZM280 12L282 20L290 22L282 24L280 32L278 24L270 22L278 20Z"/>
    <g fill="#ffedbd"><circle cx="94" cy="26" r="2"/><circle cx="313" cy="95" r="3"/><circle cx="301" cy="57" r="2"/><circle cx="68" cy="131" r="3"/></g>`,
    );
  const icons = {
    return: "M20 12H4m7-7-7 7 7 7",
    pause: "M8 5v14m8-14v14",
    expand: "M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6",
    brain:
      "M7 5a3 3 0 0 1 5 1v13a3 3 0 0 1-5 0q-5 0-4-6q-3-5 4-8Zm10 0a3 3 0 0 0-5 1v13a3 3 0 0 0 5 0q5 0 4-6q3-5-4-8ZM3 13l4-1m14 1-4-1M7 5l1 3m9-3-1 3M7 19l1-3m9 3-1-3",
    grid: "M3 3h7v7H3ZM14 3h7v7h-7ZM3 14h7v7H3ZM14 14h7v7h-7Z",
    cards: "M7 6l-5 2 4 13 4-1M10 3h11v15H10ZM15.5 8l2 3-2 3-2-3Z",
    signal: "M3 10v4m4-8v12m5-15v18m5-14v10m4-7v4",
    math: "M3 6h7M6.5 2.5v7M14 6h7M4 14l5 5m0-5-5 5m10-4h7m-7 4h7",
    map: "M22 12A10 10 0 1 1 2 12a10 10 0 1 1 20 0Zm-20 0h20M12 2q-9 10 0 20q9-10 0-20Z",
    book: "M12 6Q6 3 2 5v14q5-2 10 1q5-3 10-1V5q-4-2-10 1v14",
    trophy:
      "M7 3h10v6a5 5 0 1 1-10 0ZM7 5H2q0 6 5 6m10-6h5q0 6-5 6m-5 3v6m-5 1h10",
    arrow: "M4 12h16m-6-6 6 6-6 6",
    search: "M18 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0Zm-2 6 5 5",
    play: "M6 4l13 8-13 8Z",
    check: "M4 13l5 5L20 6",
    random:
      "M3 6h2q4 0 7 6t7 6h2m-3-3 3 3-3 3M3 18h2q3 0 4-2m6-8q2-2 4-2h2m-3-3 3 3-3 3",
    flag: "M5 21V3q4-2 8 0t7 0v10q-3 2-7 0t-8 0",
    fire: "M12 2c2 6-5 7-4 12-2-1-3-3-3-4-6 15 18 16 14 1-1-4-4-7-7-9Z",
  };
  function icon(key) {
    const el = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    const path = document.createElementNS(el.namespaceURI, "path");
    el.setAttribute("viewBox", "0 0 24 24");
    el.setAttribute("aria-hidden", "true");
    el.setAttribute("class", "game-icon");
    path.setAttribute("d", icons[key] || icons.grid);
    el.append(path);
    return el;
  }
  function action(text, key, fn, style = "") {
    const b = btn(text, fn, style);
    b.prepend(icon(key));
    return b;
  }
  const labs = [
    "Number memory",
    "Visual memory",
    "Matching pairs",
    "Face and name",
    "Dual n-back",
    "Aim trainer",
    "Typing",
    "Stroop",
    "Visual search",
    "Distraction filter",
    "Sustained attention",
    "Sudoku",
    "Nonogram",
    "Deduction",
    "Sequences",
    "Mental rotation",
    "Maze",
    "Tangrams",
    "Cube nets",
    "Vocabulary",
    "Spelling",
    "Anagrams",
    "Comprehension",
    "Percentages",
    "Fractions",
    "Rapid math",
    "Pitch",
    "Rhythm",
    "Sound sequence",
    "Intervals",
    "Chords",
    "Geography",
    "Speedcubing",
    "Parity",
    "Time zones",
    "Letter span",
    "Change detection",
    "Digit sorting",
    "Minesweeper",
    "Go",
    "Backgammon",
    "Solitaire",
    "Target number",
    "Balance the scales",
    "Common factors",
    "Remainders",
    "Percent change",
    "Square sprint",
    "Pattern lock",
    "Prime hunt",
  ];
  const games = [
    "Signal Rush",
    "Echo",
    "Survival",
    "Falling Letters",
    "Rhythm Match",
    "Memory Chain",
    "Hidden Message",
    "Signal Match",
    "Speed Ladder",
    "Silent Mode",
    "Light Signals",
    "Operator Simulator",
    "Daily Cipher",
    "Household Duel",
  ];
  const areas = ["Home", "Explore", "Challenges", "Stats"];
  // The host owns navigation.
  window.startPractice = (root, data, host = bridge) => {
    root.className = "arena";
    let log = [],
      profile = {},
      page = "Home",
      current = "",
      active = true,
      epoch = 0,
      close = [],
      audio,
      volume = true,
      haptic = true,
      customText = "",
      lastLevel = 1;
    const { morse, sequence } = data;
    let celebrate = true,
      motion = true;
    try {
      const opts = JSON.parse(
        localStorage.getItem("lifeos.games.effects") || "{}",
      );
      volume = opts.volume !== false;
      haptic = opts.haptic !== false;
      celebrate = opts.celebrate !== false;
      motion = opts.motion !== false;
    } catch {}
    function feedbackSettings() {
      root.dataset.motion = String(motion);
      try {
        localStorage.setItem(
          "lifeos.games.effects",
          JSON.stringify({ volume, haptic, celebrate, motion }),
        );
      } catch {}
    }
    feedbackSettings();
    function victory() {
      if (
        !celebrate ||
        !motion ||
        window.matchMedia?.("(prefers-reduced-motion: reduce)").matches
      )
        return;
      const flare = div("games-celebrate");
      flare.setAttribute("aria-hidden", "true");
      for (let i = 0; i < 32; i++) {
        const chip = node("i");
        chip.style.left = 2 + rnd(96) + "%";
        chip.style.background = ["#f7ce7f", "#94e6c7", "#f393ac", "#a0c5ff"][
          i % 4
        ];
        chip.style.animationDelay = rnd(220) + "ms";
        flare.append(chip);
      }
      root.append(flare);
      timers(() => flare.remove(), 1700);
    }
    function keyboard() {
      const keys = div("ref-keys");
      for (const c of "QWERTYUIOPASDFGHJKLZXCVBNM1234567890") {
        if (morse[c]) keys.append(div("ref-key", title(c), small(morse[c])));
      }
      return fold("Morse keyboard", keys);
    }

    const api = (action, body = {}) => host("arena", { action, ...body });
    const history = (name) => log.filter((x) => x.drill === name);
    const level = (name) => {
      const list = history(name).slice(0, 5);
      return list.length
        ? cap(
            list[0].level +
              (pct(list[0]) >= 90 ? 1 : pct(list[0]) < 55 ? -1 : 0),
            1,
            12,
          )
        : 1;
    };

    // One running clock per unlocked practice surface. Paused timers preserve
    // their remaining delay, even when the page is hidden for a long time.
    let pauseStarted = 0,
      pausedMs = 0,
      freezePanel = null,
      wide = false;
    const now = () => Math.round((pauseStarted || Date.now()) - pausedMs);
    const clockTasks = new Set();
    function timers(fn, ms, repeat = false) {
      const task = { remaining: ms, handle: 0, at: 0 };
      function arm() {
        task.at = Date.now();
        task.handle = setTimeout(() => {
          if (!clockTasks.has(task)) return;
          if (!repeat) clockTasks.delete(task);
          else task.remaining = ms;
          fn();
          if (repeat && !pauseStarted && clockTasks.has(task)) arm();
        }, task.remaining);
      }
      task.arm = arm;
      clockTasks.add(task);
      if (!pauseStarted) arm();
      return task.handle;
    }
    function onLeave(fn) {
      close.push(fn);
    }
    function onGameKey(fn) {
      const listen = (e) => {
        if (
          !active ||
          pauseStarted ||
          e.defaultPrevented ||
          e.isComposing ||
          e.metaKey ||
          e.altKey ||
          e.ctrlKey ||
          e.target?.closest?.(
            "input,textarea,select,[contenteditable=true],dialog",
          )
        )
          return;
        if (fn(e) === true) e.preventDefault();
      };
      window.addEventListener("keydown", listen);
      onLeave(() => window.removeEventListener("keydown", listen));
    }
    function immersive(next) {
      if (wide === next) return;
      wide = next;
      if (mobile) void host("immersive", { active: next }).catch(() => {});
    }
    function unfreeze(resume) {
      if (!pauseStarted) return;
      pausedMs += Date.now() - pauseStarted;
      pauseStarted = 0;
      if (freezePanel) {
        freezePanel.close();
        freezePanel.remove();
        freezePanel = null;
      }
      root.classList.remove("is-paused");
      if (resume) {
        for (const t of clockTasks) t.arm();
        if (audio?.state === "suspended") void audio.resume().catch(() => {});
      }
    }
    function pauseGame(configure = false) {
      if (pauseStarted || !root.classList.contains("in-game")) return;
      pauseStarted = Date.now();
      for (const t of clockTasks) {
        clearTimeout(t.handle);
        t.remaining = Math.max(0, t.remaining - (pauseStarted - t.at));
      }
      if (audio) void audio.suspend().catch(() => {});
      const modal = node("dialog", "studio-break");
      freezePanel = modal;
      const closePanel = () => unfreeze(true);
      const sound = btn("", () => {
        volume = !volume;
        update();
      });
      const touch = btn("", () => {
        haptic = !haptic;
        update();
        buzz();
      });
      const wins = btn("", () => {
        celebrate = !celebrate;
        update();
      });
      const animate = btn("", () => {
        motion = !motion;
        update();
      });
      const update = () => {
        feedbackSettings();
        wins.textContent = celebrate ? "Celebrations on" : "Celebrations off";
        animate.textContent = motion ? "Motion on" : "Motion off";
        wins.setAttribute("aria-pressed", String(celebrate));
        animate.setAttribute("aria-pressed", String(motion));
        sound.textContent = volume ? "Sound on" : "Sound off";
        touch.textContent = haptic ? "Haptics on" : "Haptics off";
        sound.setAttribute("aria-pressed", String(volume));
        touch.setAttribute("aria-pressed", String(haptic));
      };
      update();
      const options = fold("Game feedback", row(sound, touch, wins, animate));
      options.open = configure;
      modal.append(
        over("Paused"),
        heading(current),
        main("Resume", closePanel),
        options,
        btn("Leave game", () => {
          closePanel();
          root.querySelector('[aria-label="Return to practice"]')?.click();
        }),
      );
      modal.oncancel = (e) => {
        e.preventDefault();
        closePanel();
      };
      root.append(modal);
      root.classList.add("is-paused");
      modal.showModal();
    }
    function roundKey(label, key, fn) {
      const b = action("", key, fn, "studio-icon");
      b.title = label;
      b.setAttribute("aria-label", label);
      return b;
    }
    const skins = {
      Memory: ["#adabff", "brain"],
      Attention: ["#ff9b86", "fire"],
      Speed: ["#5de0fa", "play"],
      Logic: ["#ffcd7b", "grid"],
      Spatial: ["#84d0ff", "grid"],
      Auditory: ["#f6adff", "signal"],
      Language: ["#b7de80", "book"],
      Mathematics: ["#a79bff", "math"],
      Geography: ["#6edbd6", "map"],
      Table: ["#8fe3bc", "cards"],
      Morse: ["#ffbb5f", "signal"],
    };
    const brainGroups = {
      Memory: [
        "Number memory",
        "Visual memory",
        "Matching pairs",
        "Face and name",
        "Dual n-back",
        "Letter span",
        "Change detection",
        "Digit sorting",
        "Memory palace",
        "Working memory",
        "Sequence",
        "Spatial recall",
      ],
      Speed: [
        "Reaction",
        "Aim trainer",
        "Typing",
        "Rapid math",
        "Speed reading",
        "Arithmetic",
      ],
      Attention: [
        "Stroop",
        "Visual search",
        "Distraction filter",
        "Sustained attention",
        "Parity",
        "Divided attention",
      ],
      Logic: [
        "Sudoku",
        "Nonogram",
        "Deduction",
        "Sequences",
        "Pattern lock",
        "Target number",
        "Estimation",
        "Pattern",
        "Logic",
      ],
      Spatial: [
        "Mental rotation",
        "Maze",
        "Tangrams",
        "Cube nets",
        "Speedcubing",
      ],
      Auditory: [
        "Pitch",
        "Rhythm",
        "Sound sequence",
        "Intervals",
        "Chords",
        "Auditory recall",
      ],
    };
    function family(name, style) {
      if (name === "Brain Training") return "Memory";
      if (
        name === "Simulations" ||
        experiments.includes(name) ||
        extraMath.includes(name)
      )
        return "Mathematics";
      if (
        name === "Household Duel" ||
        games.includes(name) ||
        /morse|koch/i.test(name)
      )
        return "Morse";
      if (labs.slice(38, 42).includes(name)) return "Table";
      if (
        [
          "Geography",
          "Countries",
          "Capitals",
          "Mixed trip",
          "Cities through time",
          "Time zones",
          "Time travel",
          "Map hunt",
          "Flags",
        ].includes(name)
      )
        return "Geography";
      if (labs.slice(19, 23).includes(name)) return "Language";
      if (
        labs.slice(23, 26).includes(name) ||
        labs.slice(42).includes(name) ||
        courses.slice(0, 3).includes(name) ||
        name === "Mathematics"
      )
        return "Mathematics";
      return (
        Object.keys(brainGroups).find((key) =>
          brainGroups[key].includes(name),
        ) || (style === "signal" ? "Morse" : "Memory")
      );
    }
    function chat() {
      leaveSurface();
      if (current === "Morse chat") return;
      clear();
      if (!active) {
        page = "";
        host("open", { name: "Home" });
      }
      current = "Morse chat";
      root.className = "arena morse-chat";
      wire.show();
    }
    const wire = window.createMorse(root, morse, host, chat, () =>
      signals("Learn"),
    );
    function clear() {
      for (const t of clockTasks) clearTimeout(t.handle);
      clockTasks.clear();
      unfreeze(false);
      delete root.dataset.results;
      delete root.dataset.theme;
      if (current === "Morse chat") wire.hide();
      epoch++;
      for (const f of close.splice(0)) f();
      if (audio) {
        audio.close().catch(() => {});
        audio = null;
      }
      root.replaceChildren();
      if (mobile) window.scrollTo(0, 0);
    }
    function open(name) {
      if (
        typeof name === "string" &&
        name &&
        name.length < 80 &&
        name !== "Radio practice"
      )
        void host("activity", { name }).catch(() => {});
      if (pausedGames.has(name)) return pausedGames.get(name)();
      if (name === "Household table") return sharedTable();
      if (name === "Simulations") return experimentsMenu();
      if (experiments.includes(name))
        return experiments.indexOf(name) < 3
          ? experiment(name)
          : workshop(name);
      if (name === "Brain Training") return training();
      if (name === "Koch course") return open("Morse");
      if (["Morse", "Cognitive lab", "Practice log"].includes(name)) {
        host("open", { name });
        return;
      }
      if (name === "Radio practice") {
        host("focus", {});
        return;
      }
      if (name === "Geography") geography();
      else if (name === "Mathematics") mathematics();
      else if (name === "Make 24") targetGame();
      else if (name === "Sum grid") sumGrid();
      else if (name === "Math relay") relayMenu();
      else if (name === "Map hunt" || name === "Time travel") expedition(name);
      else if (playSet.includes(name)) lab(name);
      else if (name === "Morse studio") signals();
      else if (games.includes(name)) signalRound(name);
      else jump("Explore");
    }
    function toast(msg) {
      const p = div("box", msg);
      p.setAttribute("role", "status");
      root.prepend(p);
      timers(() => p.remove(), 5000);
    }
    function tone(hz, duration = 150, wait = 0, force = false) {
      if (!volume && !force) return;
      try {
        audio ??= new AudioContext();
        if (audio.state === "suspended") void audio.resume();
        const a = audio.createOscillator(),
          g = audio.createGain(),
          at = audio.currentTime + wait / 1000,
          end = at + duration / 1000;
        a.frequency.value = hz;
        a.connect(g);
        g.connect(audio.destination);
        g.gain.setValueAtTime(0, at);
        g.gain.linearRampToValueAtTime(0.095, at + 0.006);
        g.gain.setValueAtTime(0.095, Math.max(at + 0.006, end - 0.008));
        g.gain.linearRampToValueAtTime(0, end);
        a.start(at);
        a.stop(end + 0.01);
        return () => {
          try {
            a.stop();
          } catch {}
        };
      } catch {
        return () => {};
      }
    }
    const buzz = (n = 18) => {
      if (haptic) {
        if (mobile) host("buzz", { n });
        else navigator.vibrate?.(n);
      }
    };
    function stage(name, style = "", back = () => home(page)) {
      clear();
      current = name;
      lastLevel = level(name);
      const theme = family(name, style),
        [accent, glyph] = skins[theme];
      root.className = "arena in-game " + style;
      root.dataset.theme = theme;
      root.style.setProperty("--play-accent", accent);
      const field = div("playfield");
      field.dataset.game = name;
      field.tabIndex = -1;
      if (!mobile && active && root.getBoundingClientRect().top < 0)
        root.scrollIntoView({ block: "start" });
      const tools = div("studio-actions");
      const controls = div("studio-caption", icon(glyph), heading(name));
      const backKey = roundKey("Return to practice", "return", back);
      backKey.onclick = () => {
        session = null;
        back();
      };
      root.append(
        div("bar apart game-toolbar", backKey, controls, tools),
        field,
      );
      const competitive = name === "Household Duel" || session?.type === "Duel";
      if (!competitive)
        tools.append(roundKey("Pause", "pause", () => pauseGame(true)));
      if (!mobile && root.requestFullscreen && document.fullscreenEnabled)
        tools.append(
          roundKey("Toggle full screen", "expand", () => {
            if (document.fullscreenElement === root)
              void document.exitFullscreen();
            else
              void root
                .requestFullscreen()
                .catch(() => toast("Full screen is unavailable here."));
          }),
        );
      const hide = () => {
        if (
          !competitive &&
          document.hidden &&
          active &&
          root.dataset.results !== "true"
        )
          pauseGame();
      };
      const key = (e) => {
        if (
          e.key === "Escape" &&
          !pauseStarted &&
          !competitive &&
          !e.defaultPrevented &&
          !e.target.closest?.("dialog,select")
        ) {
          e.preventDefault();
          pauseGame();
        }
      };
      document.addEventListener("visibilitychange", hide);
      window.addEventListener("keydown", key);
      onLeave(() => {
        document.removeEventListener("visibilitychange", hide);
        window.removeEventListener("keydown", key);
      });
      immersive(true);
      return field;
    }
    let responseDevice = "";
    function save(
      topic,
      drill,
      correct,
      total,
      start,
      review = "",
      signal = "",
      l = lastLevel,
    ) {
      host("record", {
        topic,
        drill,
        correct: cap(correct, 0, total),
        total,
        level: cap(l, 1, 30),
        millis: cap(now() - start, 0, 86399999),
        review: review.slice(0, 140),
        ...(signal ? { signal } : {}),
        ...(drill === "Reaction" && responseDevice
          ? { input: responseDevice, timed: true }
          : {}),
      });
    }
    const stats = (name) => {
      const past = history(name);
      if (!past.length) return small("First round");
      return small(
        "Best " +
          Math.max(...past.map(pct)) +
          "% · Recent " +
          past.slice(0, 5).reverse().map(pct).join(" → ") +
          "%",
      );
    };
    function outcome(
      name,
      correct,
      total,
      start,
      review,
      again,
      topic = "Lab",
      l = lastLevel,
    ) {
      resultCard(name, correct, total, start, review, again, topic, l);
      save(topic, name, correct, total, start, review, "", l);
    }
    function tile(name, glyph, note, style = "", go = () => open(name)) {
      const b = btn("", go, "practice-card " + style),
        xp = profile.Skills?.[name] || 0;
      b.append(
        div("glyph", glyph),
        title(name),
        small(note || "Level " + level(name) + " · " + xp + " XP"),
      );
      if (xp) b.append(progress(xp % 100));
      return b;
    }
    // Keep state only in this unlocked arena. Only untimed, synchronous games
    // may park their field. Timers, wire sessions and audio always close.
    const pausedGames = new Map();
    let libraryQuery = "",
      librarySection = "All";
    function checkpoint(name, field, style, back, resumeClock, done) {
      const difficulty = lastLevel;
      pausedGames.delete(name);
      close.push(() => {
        if (done()) return;
        const left = now();
        pausedGames.set(name, () => {
          const mount = stage(name, style, back);
          mount.replaceWith(field);
          resumeClock(now() - left);
          lastLevel = difficulty;
          checkpoint(name, field, style, back, resumeClock, done);
          field.focus({ preventScroll: true });
        });
        if (pausedGames.size > 5)
          pausedGames.delete(pausedGames.keys().next().value);
      });
    }
    function jump(to) {
      if (page === to) home(to);
      else host("open", { name: to });
    }
    let session = null;
    const drills = [...(data.drills || [])];
    const experiments = [
      "Founder",
      "Central bank",
      "Order book",
      "Decisions",
      "Number workshop",
    ];
    const extraMath = [
      "Number pyramid",
      "Equation builder",
      "Probability lab",
      "Factor factory",
      "Geometry lab",
      "Logic circuits",
      "Fermi estimates",
      "Trading floor",
    ];
    const playSet = [...labs, ...drills, ...extraMath];
    const effectiveDay = () => day(Date.now());
    function seeded(text) {
      let state = 2166136261;
      for (const c of text)
        state = Math.imul(state ^ c.charCodeAt(0), 16777619);
      return (n) => {
        state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
        return Math.floor((state / 4294967296) * n);
      };
    }
    // A trail rotates related skills while scaling each drill within its supported levels.
    const clearedStages = new Map();
    function trailBest(name) {
      const key = "Trail · " + name;
      return Math.max(
        clearedStages.get(name) || 0,
        Math.round((profile.Best?.[key] || 0) * 0.3),
        ...history(key).map((x) => x.correct),
      );
    }
    function trailRun(name, step) {
      const variants = [...new Set(playSet)].filter(
        (x) =>
          x !== name &&
          family(x) === family(name) &&
          !labs.slice(38, 42).includes(x) &&
          !experiments.includes(x) &&
          !["Speedcubing", "Geography"].includes(x),
      );
      const spin = seeded(name + "/" + step);
      const chosen = [];
      while (variants.length && chosen.length < 3)
        chosen.push(variants.splice(spin(variants.length), 1)[0]);
      const milestone = step % 5 === 0;
      const list = [
        name,
        ...chosen.slice(0, milestone ? 3 : step >= 12 ? 2 : 1),
        ...(milestone || !chosen.length ? [name] : []),
      ];
      return {
        type: "Trail",
        step,
        list,
        round: 0,
        results: [],
        l: 1 + Math.floor(((step - 1) * 11) / 29),
        goal: step === 30 ? 100 : 55 + Math.floor(step / 5) * 7,
      };
    }
    function trailMap(name, selected = Math.min(30, trailBest(name) + 1)) {
      session = null;
      const field = stage(name),
        best = trailBest(name);
      const map = div("trail-map"),
        preview = div("surface trail-preview");
      const select = (step) => {
        const run = trailRun(name, step);
        for (const [i, b] of Array.from(map.children).entries())
          b.setAttribute("aria-pressed", String(i + 1 === step));
        preview.replaceChildren(
          over("Stage " + step + " / 30 · Level " + run.l),
          heading(run.list.join(" → ")),
          small(
            "Average " +
              run.goal +
              "% across " +
              run.list.length +
              " rounds to pass. Each round counts equally.",
          ),
          main("Play stage " + step, () => {
            session = { ...run, start: now() };
            liveLab(name, run.l);
          }),
        );
      };
      for (let step = 1; step <= 30; step++) {
        const item = btn(
          (step <= best ? "✓ " : step % 5 === 0 ? "✦ " : "") + step,
          () => select(step),
          step % 5 === 0 ? "trail-peak" : "",
        );
        item.disabled = step > best + 1;
        item.title = trailRun(name, step).list.join(" → ");
        map.append(item);
      }
      field.append(
        div(
          "surface trail-card",
          over("Skill trail · " + best + " / 30"),
          heading(name),
          progress((best / 30) * 100),
          map,
        ),
        preview,
        btn("Classic round", () => liveLab(name, level(name))),
      );
      select(selected);
    }
    function trailResult(run) {
      session = null;
      const name = run.list[0],
        field = stage(name),
        score = Math.floor(
          (100 * run.results.reduce((s, x) => s + x.correct / x.total, 0)) /
            run.list.length +
            1e-7,
        );
      const pass = score >= run.goal;
      if (pass && run.step > trailBest(name)) {
        clearedStages.set(name, run.step);
        save(
          "Lab",
          "Trail · " + name,
          run.step,
          30,
          run.start,
          "Trail progress · " + score + "% average",
          "",
          run.l,
        );
      }
      field.append(
        div(
          "surface trail-card",
          over("Stage " + run.step + " · Target " + run.goal + "%"),
          heading(
            pass
              ? run.step === 30
                ? "Trail mastered"
                : "Stage cleared"
              : "Try again",
          ),
          title(score + "% average"),
          progress(score),
          ...run.results.map((x) =>
            div(
              "trail-score",
              title(
                x.name + " · " + Math.round((100 * x.correct) / x.total) + "%",
              ),
              small(x.review),
            ),
          ),
          main(pass ? "Return to trail" : "Retry stage", () => {
            if (pass) return trailMap(name);
            session = { ...trailRun(name, run.step), start: now() };
            liveLab(name, run.l);
          }),
          btn("Choose stage", () => trailMap(name, run.step)),
        ),
      );
    }
    function prepareRound(name, l, type, count = 5, seconds = 60) {
      session =
        type === "Classic"
          ? null
          : {
              type,
              list: Array(count).fill(name),
              round: 0,
              results: [],
              l,
              seconds,
              start: now(),
              lives: 3,
            };
      liveLab(name, l);
    }
    function liveLab(name, l) {
      pausedGames.delete(name);
      lab(name, l);
    }
    function training() {
      session = null;
      const panel = stage("Brain Training", "sky");
      const groups = Object.entries(brainGroups);
      const dayID = effectiveDay();
      const seed = seeded(dayID + "workout");
      const pool = groups
        .map(([category, names]) => {
          const items = names.filter(
            (n) =>
              ![
                "Speedcubing",
                "Sudoku",
                "Nonogram",
                "Tangrams",
                "Typing",
                "Dual n-back",
                "Auditory recall",
                "Memory palace",
                "Logic",
                "Sequence",
                "Arithmetic",
                "Pattern",
                "Rapid math",
                "Rhythm",
                "Chords",
                "Intervals",
                "Aim trainer",
              ].includes(n),
          );
          const weight = (n) => {
            const seen = history(n).slice(0, 4);
            const days = seen.length
              ? (Date.now() - new Date(seen[0].at).getTime()) / ms
              : 14;
            return (
              Math.min(days, 14) * 4 +
              (seen.length
                ? 100 - seen.reduce((a, v) => a + pct(v), 0) / seen.length
                : 30) +
              (seen.some((x) => day(x.at) === dayID) ? -100 : 0)
            );
          };
          const r = items
            .map((n) => ({ n, score: weight(n) + seed(12) }))
            .sort((a, b) => b.score - a.score)[0];
          return { ...r, category };
        })
        .sort((a, b) => b.score - a.score)
        .slice(0, 5);
      const plan = pool.map((x) => x.n);
      const play = () => {
        session = {
          type: "Workout",
          list: plan,
          round: 0,
          results: [],
          start: now(),
          l: level(plan[0]),
        };
        lab(plan[0]);
      };
      const deck = div(
        "brain-top",
        div("brain-waves", ...array(15, (i) => node("i"))),
        over("Your daily workout"),
        node("h1", "", "Five games. One session."),
        small("Picked from your recent scores and time since practice."),
        div("brain-route", ...plan.map((n) => node("span", "", n))),
        action("Start workout", "play", play, "prime"),
      );
      const catalogBox = div("brain-list");
      let category = groups[0][0];
      const tabs = div(
        "brain-tabs",
        ...groups.map(([key, all]) =>
          btn(key, () => {
            category = key;
            render();
          }),
        ),
      );
      const render = () => {
        for (const b of tabs.children)
          b.setAttribute("aria-pressed", String(b.textContent === category));
        catalogBox.replaceChildren(
          ...brainGroups[category].map((name) => {
            const historyList = history(name);
            const mark = historyList.length
              ? "Level " +
                level(name) +
                " · " +
                pct(historyList[0]) +
                "% last time"
              : "Start at level 1";
            const b = gameItem(
              name,
              mark,
              () => open(name),
              skins[category][1],
            );
            b.style.setProperty("--play-accent", skins[category][0]);
            return b;
          }),
        );
      };
      render();
      panel.append(
        deck,
        heading("Practice by skill"),
        tabs,
        catalogBox,
        fold(
          "More ways to train",
          btn("Guided practice", () => open("Cognitive lab")),
        ),
      );
    }
    const duelGames = [
      "Arithmetic",
      "Percentages",
      "Common factors",
      "Remainders",
      "Square sprint",
      "Parity",
      "Pattern lock",
    ];
    function race(name) {
      const duel = (session = { type: "Duel" });
      const modes = () => settingsGame(name, level(name));
      const field = stage(name, "purple", modes);
      const token = epoch,
        mine = node("strong", "cog-label", "You · 0"),
        theirs = node("strong", "cog-meter", "Household duel"),
        clock = node("span", "cog-label", "45 seconds"),
        track = progress(45, 45),
        prompt = node("h2", "cog-prompt", "Finding an opponent…"),
        pads = div("cog-pads"),
        hint = node(
          "div",
          "cog-feedback",
          "Open the same duel on another household account.",
        ),
        actions = div("cog-dock", btn("Leave duel", modes, "cog-soft")),
        panel = div(
          "surface cog cog-memory",
          div("cog-strip", mine, theirs),
          clock,
          track,
          prompt,
          pads,
          hint,
          actions,
        );
      prompt.setAttribute("aria-live", "polite");
      hint.setAttribute("role", "status");
      pads.style.setProperty("--cols", 2);
      track.removeAttribute("value");
      track.setAttribute("aria-label", "Searching for a challenger");
      theirs.style.overflowWrap = "anywhere";
      field.append(panel);
      let id = "",
        waiting = false,
        closed = false,
        done = false,
        pending = null,
        turns = -1,
        nextPoll = 0,
        until = 0,
        ready = 0,
        unlock = null,
        elapsed = 0,
        state = "",
        failures = 0;
      const leave = (key) => {
        if (key)
          void api("race", { id: key, name, move: "leave" }).catch(() => {});
      };
      onLeave(() => {
        closed = true;
        if (session === duel) session = null;
        if (!done) leave(id);
      });
      const freeze = () => {
        for (const b of pads.children) b.disabled = true;
      };
      function choose(i) {
        if (
          done ||
          pending ||
          state !== "playing" ||
          now() >= until ||
          now() < ready
        )
          return;
        pending = { ply: turns, move: String(i) };
        freeze();
        nextPoll = 0;
        void poll();
      }
      onGameKey((e) => {
        if (!/^[1-4]$/.test(e.key) || e.repeat) return false;
        const b = pads.children[Number(e.key) - 1];
        if (!b) return false;
        b.click();
        return true;
      });
      function display(data) {
        if (done || closed || token !== epoch || pending) return;
        turns = data.ply;
        prompt.textContent = data.prompt;
        hint.dataset.state = "";
        hint.textContent = "Correct +1 · Miss −1";
        pads.replaceChildren(
          ...data.choices.map((v, i) => {
            const b = btn(v, () => choose(i), "cog-pad");
            b.style.setProperty(
              "--pad",
              ["#89c6ff", "#90eddb", "#f9cc8e", "#d4adff"][i],
            );
            b.setAttribute("aria-keyshortcuts", String(i + 1));
            b.append(small("Key " + (i + 1)));
            return b;
          }),
        );
      }
      function tick() {
        if (closed || done || token !== epoch) return;
        const t = now();
        if (state === "playing") {
          const ms = Math.max(0, until - t);
          track.value = ms / 1000;
          clock.textContent = Math.ceil(ms / 1000) + " s";
          track.setAttribute(
            "aria-label",
            Math.ceil(ms / 1000) + " seconds left",
          );
          if (!ms) freeze();
          else if (unlock && t >= ready) {
            display(unlock);
            unlock = null;
          }
        } else if (state === "countdown") {
          prompt.textContent =
            until <= t ? "Go" : "Starting in " + Math.ceil((until - t) / 1000);
        }
        if (t >= nextPoll) void poll();
      }
      async function poll() {
        if (waiting || closed || done || token !== epoch) return;
        waiting = true;
        const attempt = pending;
        let data;
        try {
          data = await api("race", { name, id, ...attempt });
        } catch {
          if (closed || token !== epoch) return;
          hint.textContent = "Trying to reconnect…";
          failures++;
          nextPoll = now() + Math.min(3200, 400 * 2 ** failures);
          if (failures >= 4)
            actions.replaceChildren(
              btn(
                "Retry",
                () => {
                  failures = 0;
                  nextPoll = 0;
                },
                "cog-play",
              ),
              btn("Leave duel", modes, "cog-soft"),
            );
          return;
        } finally {
          waiting = false;
        }
        if (closed || token !== epoch) {
          if (!id && data?.id && session?.type !== "Duel") leave(data.id);
          return;
        }
        if (failures) {
          failures = 0;
          hint.textContent = "Connected";
          actions.replaceChildren(btn("Leave duel", modes, "cog-soft"));
        }
        if (attempt) pending = null;
        id = data.id || id;
        state = data.state;
        nextPoll = now() + 900;
        if (state === "waiting") {
          prompt.textContent = "Waiting for a challenger";
          hint.textContent =
            "Ask someone to open " +
            name +
            " → Household duel. The race starts when they join.";
          return;
        }
        if (state === "busy" || state === "ended") {
          done = true;
          clock.textContent = "Household duel";
          track.remove();
          pads.replaceChildren();
          prompt.textContent =
            state === "busy" ? "Already in a duel" : "Duel closed";
          hint.textContent =
            state === "busy"
              ? "You have an open " + data.game + " duel."
              : "The waiting time expired or a player left.";
          actions.replaceChildren(
            btn(
              state === "busy" ? "Resume " + data.game : "Race again",
              () => race(data.game || name),
              "cog-play",
            ),
            btn("Modes", modes, "cog-soft"),
          );
          return;
        }
        mine.textContent = "You · " + data.score;
        theirs.textContent = data.opponent + " · " + data.rival;
        if (state === "finished") {
          done = true;
          track.value = 0;
          track.setAttribute("aria-label", "Race finished");
          pads.replaceChildren();
          clock.textContent = "Time’s up";
          prompt.textContent =
            data.score === data.rival
              ? "Draw"
              : data.score > data.rival
                ? "You won"
                : data.opponent + " won";
          const correct = Math.round((data.ply + data.score) / 2);
          hint.textContent =
            correct + " correct · " + (data.ply - correct) + " missed";
          if (data.ply > 0)
            save(
              "Lab",
              name,
              correct,
              data.ply,
              elapsed || now() - 45000,
              "Household duel · " + data.score + " points",
              "",
              4,
            );
          actions.replaceChildren(
            btn("Rematch", () => race(name), "cog-play"),
            btn("Modes", modes, "cog-soft"),
          );
          return;
        }
        if (state === "countdown") {
          track.value = 45;
          track.setAttribute("aria-label", "Race starting");
          until = now() + data.delay;
          nextPoll = now() + Math.min(800, Math.max(60, data.delay));
          hint.textContent = "Same questions · Correct +1 · Miss −1";
          return;
        }
        until = now() + data.remaining;
        if (!elapsed) elapsed = until - 45000;
        nextPoll = now() + Math.min(1000, Math.max(100, data.remaining));
        if (pending) {
          nextPoll = 0;
          return;
        } // A tap queued while the score poll was in flight.
        if (data.answer !== undefined && attempt) {
          const selected = pads.children[Number(attempt.move)];
          const correct = selected?.firstChild?.textContent === data.answer;
          hint.dataset.state = correct ? "right" : "wrong";
          for (const b of pads.children) {
            if (b.firstChild?.textContent === data.answer)
              b.classList.add("cog-right");
          }
          hint.textContent = correct
            ? "Correct · +1"
            : "Answer · " + data.answer + "   −1";
          if (!correct) selected?.classList.add("cog-wrong");
          tone(correct ? 660 : 155, 92);
        }
        if (data.ply !== turns || attempt) {
          ready = now() + data.delay;
          unlock = data;
        }
      }
      // Only one HTTP request is ever in flight. A queued answer keeps its
      // original turn number across retries, so a lost response can't score twice.
      timers(tick, 100, true);
      void poll();
    }

    function settingsGame(name, l) {
      session = null;
      pausedGames.delete(name);
      const f = stage(name, "purple");
      const chooser = select(
        "Difficulty",
        array(12, (i) => i + 1),
        l,
        () => {},
      );
      const amount = select("Rounds", [3, 5, 10, 15, 20], 5, () => {});
      const time = select("Seconds", [30, 60, 90, 120], 60, () => {});
      const modes = [
        ["Classic", "One adaptive round", "play"],
        ["Practice", "Unscored rounds with instant feedback", "brain"],
        ["Endless", "Keep going until a miss", "fire"],
        ["Time attack", "Complete rounds before the clock runs out", "signal"],
        ["Daily", "The same level and puzzle sequence today", "flag"],
        ["Custom", "Play the selected number of rounds", "grid"],
      ];
      const set = (type) =>
        prepareRound(
          name,
          type === "Daily" ? 4 : +chooser.value,
          type,
          type === "Daily" ? 3 : +amount.value,
          +time.value,
        );
      const opts = div(
        "studio-choice",
        ...modes.map(([name, desc, key]) => {
          const b = btn("", () => set(name));
          b.append(icon(key), div("studio-copy", title(name), small(desc)));
          return b;
        }),
      );
      if (duelGames.includes(name)) {
        const b = btn("", () => race(name));
        b.append(
          icon("trophy"),
          div(
            "studio-copy",
            title("Household duel"),
            small("Race another member on the same questions"),
          ),
        );
        opts.append(b);
      }
      f.append(
        div(
          "surface studio-setup",
          over("Choose a mode"),
          row(
            div("studio-copy", small("Difficulty"), chooser),
            div("studio-copy", small("Custom rounds"), amount),
            div("studio-copy", small("Time attack · sec"), time),
          ),
          opts,
        ),
      );
    }
    function sessionAdvance(name, correct, total, review, start, l) {
      const run = session;
      run.results.push({
        name,
        correct,
        total,
        review,
        level: l,
        duration: now() - start,
      });
      if (run.type !== "Practice")
        save("Lab", name, correct, total, start, review, "", l);
      run.round++;
      const miss = correct < total;
      if (
        (run.type === "Endless" && miss) ||
        (run.type === "Time attack" &&
          now() - run.start >= run.seconds * 1000) ||
        (!["Practice", "Endless", "Time attack"].includes(run.type) &&
          run.round >= run.list.length)
      )
        return finishSeries(run);
      const index = run.round % run.list.length,
        next = run.list[index];
      const proceed = () => {
        if (run.type === "Endless") run.l = Math.min(12, l + 1);
        liveLab(next, run.type === "Workout" ? level(next) : run.l);
      };
      if (run.type === "Time attack" || run.type === "Endless")
        return proceed();
      const field = stage(name);
      field.append(
        div(
          "surface set-recap",
          over(run.type + " · Round " + run.round),
          heading(miss ? "Try this next time" : "Nicely done"),
          title(correct + " / " + total),
          small(review),
          main("Next · " + next, proceed),
          btn("Finish", () => finishSeries(run)),
        ),
      );
    }
    function finishSeries(run) {
      if (run.type === "Trail") return trailResult(run);
      session = null;
      const field = stage(
        run.type === "Workout" ? "Brain Training" : run.list[0],
      );
      const score = run.results.reduce((a, v) => a + v.correct, 0),
        total = run.results.reduce((a, v) => a + v.total, 0);
      const retry = run.results
        .filter((x) => x.correct < x.total)
        .map((x) => x.name);
      const restart = () => {
        session = {
          ...run,
          results: [],
          round: 0,
          start: now(),
          list: retry.length ? retry : run.list,
        };
        lab(session.list[0], run.type === "Workout" ? undefined : run.l);
      };
      root.dataset.results = "true";
      field.append(
        div(
          "surface set-recap",
          over(run.type + " · Session complete"),
          node("h1", "", score + " / " + total),
          small(
            run.results.length +
              " rounds · " +
              ((now() - run.start) / 1000).toFixed(1) +
              " s",
          ),
          main(retry.length ? "Retry missed rounds" : "Play again", restart),
          btn("Brain Training", training),
          ...run.results.map((x) =>
            div(
              "report-line",
              div("studio-copy", title(x.name), small(x.review)),
              title(x.correct + " / " + x.total),
            ),
          ),
        ),
      );
    }
    function panelHUD(field, name, l, body, sessionInfo) {
      const theme = family(name),
        [accent, glyph] = skins[theme];
      field.style.setProperty("--play-accent", accent);
      body.dataset.game = name;
      body.dataset.family = theme;
      const state = sessionInfo
        ? sessionInfo.type +
          " · " +
          (sessionInfo.round + 1) +
          (["Custom", "Daily", "Workout", "Trail"].includes(sessionInfo.type)
            ? "/" + sessionInfo.list.length
            : "")
        : "Classic";
      const tag = div(
        "studio-tag",
        icon(glyph),
        title(state),
        small("Level " + l),
      );
      const menu = action(
        "Mode",
        "grid",
        () => {
          session = null;
          settingsGame(name, l);
        },
        "studio-mode",
      );
      const info = div("studio-info", tag, menu);
      if (
        !sessionInfo &&
        !["Table", "Geography", "Morse"].includes(theme)
      )
        info.insertBefore(
          btn(
            "Trail · " + Math.min(30, trailBest(name) + 1),
            () => trailMap(name),
            "studio-mode",
          ),
          menu,
        );
      if (sessionInfo?.type === "Trail")
        tag.append(
          small(
            "Stage " + sessionInfo.step + " · " + sessionInfo.goal + "% goal",
          ),
        );
      field.prepend(info);
      if (sessionInfo?.type === "Time attack") {
        const clock = title("");
        info.insertBefore(clock, menu);
        const tick = () => {
          const t = Math.max(
            0,
            sessionInfo.seconds * 1000 - (now() - sessionInfo.start),
          );
          clock.textContent = Math.ceil(t / 1000) + "s";
          if (t <= 0 && session === sessionInfo) finishSeries(sessionInfo);
        };
        timers(tick, 150, true);
      }
    }
    function resultCard(name, correct, total, start, review, again, topic, l) {
      const elapsed = now() - start;
      const prev = history(name),
        score = Math.round((100 * correct) / total);
      const best = Math.max(0, ...prev.map(pct)),
        delta = score - (prev[0] ? pct(prev[0]) : 0);
      const personal = prev.length && score > best;
      const attempts = prev.slice(0, 9).reverse().map(pct).concat(score);
      const area = stage(name, topic === "Morse" ? "signal" : "sky");
      root.dataset.results = "true";
      const dial = div(
        "result-dial",
        div("", title(score + "%"), small("Accuracy")),
      );
      dial.style.setProperty("--percent", score + "%");
      const historyBars = div(
        "result-trend",
        ...attempts.map((v, i) => {
          const bar = node("i");
          bar.style.height = Math.max(4, v) + "%";
          bar.title = v + "%";
          return bar;
        }),
      );
      historyBars.setAttribute(
        "aria-label",
        "Last scores " + attempts.join(", "),
      );
      const feedback = div(
        "studio-copy",
        over(
          personal
            ? "Personal best"
            : correct === total
              ? "Perfect round"
              : "Round complete",
        ),
        node("h1", "", correct + " / " + total),
        small("Level " + l + "  ·  " + (elapsed / 1000).toFixed(1) + " s"),
        prev.length
          ? small(
              delta === 0
                ? "Matched your last score"
                : (delta > 0 ? "+" : "") + delta + " percentage points",
            )
          : null,
      );
      area.append(
        div(
          "surface quiz-result studio-recap",
          div("result-head", dial, feedback),
          title(review || "Practice complete"),
          row(
            main("Play again", again),
            btn("Explore", () => jump("Explore")),
          ),
          attempts.length > 1
            ? div(
                "result-strip",
                over("Last " + attempts.length + " rounds"),
                historyBars,
              )
            : null,
        ),
      );
      if (correct === total || personal) victory();
      if (correct === total) {
        tone(523);
        tone(785, 230, 125);
        buzz();
      }
    }

    const sections = [
      ["Morse", "signal", "signal", ["Morse studio", "Koch course", ...games]],
      [
        "Mathematics",
        "math",
        "purple",
        [
          "Mathematics",
          ...courses.slice(0, 3),
          ...extraMath,
          ...labs.slice(42),
          ...labs.slice(23, 26),
        ],
      ],
      [
        "Geography",
        "map",
        "sky",
        ["Geography", ...courses.slice(3), "Time zones"],
      ],
      ["Table games", "cards", "rose", labs.slice(38, 42)],
      ["Simulations", "grid", "sky", ["Simulations", ...experiments]],
      [
        "Memory & attention",
        "brain",
        "purple",
        [
          "Brain Training",
          ...drills,
          ...labs.slice(0, 11),
          "Letter span",
          "Change detection",
          "Digit sorting",
        ],
      ],
      [
        "Logic & space",
        "grid",
        "sky",
        [...labs.slice(11, 19), "Speedcubing", "Parity"],
      ],
      ["Language", "book", "", labs.slice(19, 23)],
      ["Sound & rhythm", "signal", "signal", labs.slice(26, 31)],
    ];
    const catalog = sections.flatMap(([, , , list]) => list);
    function emblem(name, key) {
      const [, glyph, style] =
        sections.find((section) => section[3].includes(name)) || [];
      return div("emblem " + (style || ""), icon(key || glyph || "grid"));
    }
    function gameItem(name, detail = "", launch = () => open(name), key) {
      const b = btn("", launch, "game-item");
      b.append(
        emblem(name, key),
        div("item-copy", title(name), detail && small(detail)),
        icon("arrow"),
      );
      return b;
    }
    function directory() {
      const search = input("Find a game or exercise", libraryQuery);
      search.type = "search";
      const strip = div("genre-strip");
      const result = div("directory-results");
      const headingBar = div(
        "bar apart",
        heading("Explore"),
        action("Surprise me", "random", () => open(pick(visible)), "surprise"),
      );
      let visible = [];
      const chips = ["All", ...sections.map(([section]) => section)].map(
        (section) => {
          const chip = btn(section, () => {
            librarySection = section;
            render();
            chip.scrollIntoView({ inline: "nearest", block: "nearest" });
          });
          strip.append(chip);
          return chip;
        },
      );
      function render() {
        chips.forEach((chip) =>
          chip.setAttribute(
            "aria-pressed",
            String(librarySection === chip.textContent),
          ),
        );
        const words = libraryQuery.trim().toLowerCase().split(/\s+/);
        result.replaceChildren();
        visible = [];
        for (const [label, key, style, list] of sections) {
          if (librarySection !== "All" && label !== librarySection) continue;
          const filtered = list.filter((x) =>
            words.every((word) =>
              (label + " " + x).toLowerCase().includes(word),
            ),
          );
          if (!filtered.length) continue;
          visible.push(...filtered);
          if (!libraryQuery.trim() && librarySection === "All") {
            const [entry] = filtered;
            const hub = [
              "Morse",
              "Geography",
              "Mathematics",
              "Simulations",
            ].includes(label);
            const b = gameItem(
              label,
              filtered.length + " activities · " + (hub ? "Open" : "Explore"),
              () => {
                if (hub) open(entry);
                else {
                  librarySection = label;
                  render();
                }
              },
              key,
            );
            result.append(div("directory-group " + style, b));
            continue;
          }
          result.append(
            div(
              "directory-group " + style,
              heading(label),
              div(
                "game-list",
                ...filtered.map((x) => {
                  const last = history(x)[0];
                  return gameItem(
                    x,
                    pausedGames.has(x)
                      ? "Resume round"
                      : last
                        ? "Level " + level(x) + " · Last " + pct(last) + "%"
                        : "",
                    undefined,
                    key,
                  );
                }),
              ),
            ),
          );
        }
        headingBar.querySelector("button").disabled = !visible.length;
        if (!visible.length)
          result.append(
            div(
              "surface",
              title("No matching games"),
              btn("Clear filters", () => {
                librarySection = "All";
                libraryQuery = search.value = "";
                strip.scrollLeft = 0;
                render();
                search.focus();
              }),
            ),
          );
      }
      search.oninput = () => {
        libraryQuery = search.value;
        render();
      };
      search.onkeydown = (e) => {
        if (e.key === "Enter" && visible.length === 1) open(visible[0]);
      };
      root.append(
        headingBar,
        div("game-search", icon("search"), search),
        strip,
        result,
      );
      render();
      const selected = strip.querySelector('[aria-pressed="true"]');
      if (selected) strip.scrollLeft = Math.max(0, selected.offsetLeft - 12);
    }
    function signalPoster() {
      const panel = div("game-poster radio-poster signal");
      const play = action("Open studio", "play", () => open("Morse studio"), "prime");
      const extra = action("Chat", "signal", chat, "poster-extra");
      panel.append(
        signalScene(),
        div(
          "poster-content",
          over("Signal room"),
          node("h1", "", "Morse"),
          small("Learn the code or play live."),
          row(play, extra),
        ),
      );
      return panel;
    }
    function playerStrip(rank, xp, streak, start, next) {
      const rankIcon = div("rank-icon", icon("trophy"));
      return div(
        "player-strip",
        rankIcon,
        div(
          "rank-copy",
          title("Level " + rank),
          small(xp.toLocaleString() + " XP"),
        ),
        div(
          "rank-track",
          progress(xp - start, next - start),
          small((next - xp).toLocaleString() + " XP to level " + (rank + 1)),
        ),
        div("day-streak", icon("fire"), title(streak + "d"), small("streak")),
      );
    }
    function resumeShelf() {
      const recent = [];
      const seen = new Set(pausedGames.keys());
      for (const item of log) {
        if (recent.length === 3) break;
        const target =
          catalog.includes(item.drill)
            ? item.drill
            : item.topic === "Morse"
              ? "Morse studio"
              : "Brain Training";
        if (seen.has(target)) continue;
        seen.add(target);
        recent.push(
          gameItem(
            target,
            "Last round · " + pct(item) + "%",
            () => open(target),
          ),
        );
      }
      if (pausedGames.size)
        root.append(
          heading("Continue playing"),
          div(
            "game-list",
            ...Array.from(pausedGames.keys())
              .reverse()
              .map((x) => gameItem(x, "Resume round")),
          ),
        );
      if (recent.length)
        root.append(
          div(
            "bar apart",
            heading("Play again"),
            btn("History", () => open("Practice log"), "text-link"),
          ),
          div("game-list", ...recent),
        );
    }
    function collections() {
      return div(
        "game-collections",
        ...[
          ["Mathematics", "Number puzzles", "math", "purple"],
          ["Geography", "Maps & history", "map", "sky"],
          ["Simulations", "Economy, markets & decisions", "grid", ""],
          ["Brain Training", "Your daily workout", "brain", "rose"],
        ].map(([name, subtitle, key, style]) => {
          const b = btn("", () => open(name), "collection-tile " + style);
          b.append(icon(key), title(name), small(subtitle));
          return b;
        }),
      );
    }
    const areasByDay = () =>
      [
        "Typing",
        "Sudoku",
        "Geography",
        "Pitch",
        "Rapid math",
        "Visual search",
        "Echo",
        "Sum grid",
        "Map hunt",
        "Make 24",
        "Time travel",
      ].map((_, i, a) => a[(i + Math.floor(now() / ms)) % a.length]);
    function leaveSurface() {
      session = null;
      immersive(false);
      if (document.fullscreenElement === root)
        void document.exitFullscreen().catch(() => {});
    }
    function personalPlan() {
      const area = stage("Personal practice", "sky");
      const categories = {
        "Mental math": [
          "Arithmetic",
          "Percentages",
          "Math relay",
          "Number workshop",
        ],
        Memory: ["Memory palace", "Dual n-back"],
        "Quick reactions": ["Reaction", "Aim trainer"],
        Morse: ["Echo", "Signal Rush"],
        Geography: ["Map hunt", "Time travel"],
        Logic: ["Sudoku", "Nonogram", "Logic"],
      };
      const key = "game-plan.2.2";
      let selected = Object.keys(categories);
      try {
        const stored = JSON.parse(localStorage.getItem(key));
        if (Array.isArray(stored) && stored.length)
          selected = stored.filter((x) => categories[x]);
      } catch {}
      const choices = div("bar");
      const deck = div("game-list");
      function paint() {
        choices.replaceChildren(
          ...Object.keys(categories).map((skill) => {
            const button = btn(
              skill,
              () => {
                if (selected.includes(skill)) {
                  if (selected.length === 1) return;
                  selected = selected.filter((x) => x !== skill);
                } else selected.push(skill);
                try {
                  localStorage.setItem(key, JSON.stringify(selected));
                } catch {}
                paint();
              },
              selected.includes(skill) ? "prime" : "",
            );
            button.setAttribute(
              "aria-pressed",
              String(selected.includes(skill)),
            );
            return button;
          }),
        );
        const random = seeded(String(effectiveDay()));
        const score = (n) => {
          const last = history(n).slice(0, 4);
          if (!last.length) return 70 + random(10);
          return (
            (day(last[0].at) === today() ? -100 : 0) +
            100 -
            last.reduce((sum, x) => sum + pct(x), 0) / last.length +
            Math.min(35, ((Date.now() - last[0].at) / ms) * 6)
          );
        };
        const plan = selected
          .map((skill) => {
            const best = categories[skill]
              .map((n) => ({ n, w: score(n) }))
              .sort((x, y) => y.w - x.w)[0];
            return { ...best, skill };
          })
          .sort((x, y) => y.w - x.w)
          .slice(0, 4);
        deck.replaceChildren(
          ...plan.map(({ n, skill }) =>
            gameItem(
              n,
              skill +
                " · " +
                (history(n).length
                  ? "Last score " + pct(history(n)[0]) + "%"
                  : "Try a new skill"),
              () => open(n),
            ),
          ),
        );
      }
      area.append(
        div(
          "banner",
          over("Today"),
          heading("Choose your skills"),
          small(
            "This device prioritizes practice gaps and your recent mistakes. Finish a round, then come back for the next pick.",
          ),
          choices,
        ),
        deck,
      );
      paint();
    }

    function sharedTable() {
      const area = stage("Household table", "sky");
      const body = div("stack"),
        status = small("Loading matches…");
      let busy = false;
      area.append(status, body);
      async function load(action = "", payload = {}) {
        if (busy) return;
        busy = true;
        status.textContent = "Refreshing…";
        try {
          const result = action ? await api(action, payload) : {};
          const { players, me, matches, turns } = await api("table");
          if (!area.isConnected) return;
          const who = (id) =>
            id === me ? "You" : players[id] || "Former player";
          const opponents = Object.keys(players).filter((id) => id !== me);
          const player = node("select");
          player.setAttribute("aria-label", "Opponent");
          for (const id of opponents) player.append(new Option(who(id), id));
          const game = select(
            "Choose game",
            ["Arithmetic", "Patterns"],
            "Arithmetic",
            () => {},
          );
          body.replaceChildren(
            div(
              "banner",
              over("Asynchronous · 72 hours per turn"),
              heading("Play together"),
              small(
                "Each player gets five questions. Come back when it’s your turn.",
              ),
              opponents.length
                ? row(
                    player,
                    game,
                    main("Challenge", () =>
                      load("challenge", {
                        name: game.value,
                        opponent: player.value,
                      }),
                    ),
                  )
                : small("No other eligible players yet."),
              row(
                btn("Live Morse duel", () => open("Household Duel")),
                btn("Refresh", () => load()),
              ),
            ),
          );
          status.textContent =
            result.solution != null
              ? result.correct
                ? "Correct!"
                : "Answer · " + result.solution
              : "";
          const active = [],
            history = [];
          for (const { match: m, prompt } of turns) {
            const mine = m.Current === me,
              other = m.Host === me ? m.Guest : m.Host;
            const card = div(
              "surface",
              over(m.Game + " · " + m.State),
              title(
                who(m.Host) +
                  " " +
                  m.Score[0] +
                  " – " +
                  m.Score[1] +
                  " " +
                  who(m.Guest),
              ),
            );
            const submit = (action, move = "") =>
              load(action, { id: m.ID, revision: m.Revision, move });
            if (m.Current) {
              card.append(
                small(
                  (mine ? "Your turn" : "Waiting for " + who(other)) +
                    " · " +
                    new Date(m.Expires).toLocaleString(),
                ),
              );
              if (mine && m.State === "Invited")
                card.append(main("Accept", () => submit("acceptTurn")));
              if (prompt) {
                const field = input("Whole number");
                field.inputMode = "numeric";
                const send = () => {
                  if (/^\d{1,5}$/.test(field.value.trim()))
                    submit("submitTurn", field.value.trim());
                };
                field.onkeydown = (e) => {
                  if (e.key === "Enter") send();
                };
                card.append(heading(prompt), row(field, main("Answer", send)));
              }
              card.append(
                btn(
                  m.State === "Invited"
                    ? mine
                      ? "Decline"
                      : "Withdraw"
                    : "End round",
                  () => submit("closeTurn"),
                ),
              );
              active.push(card);
            } else history.push(card);
          }
          body.append(
            heading("In play"),
            ...(active.length ? active : [small("You are caught up.")]),
            fold("Head to head · " + history.length, ...history),
          );
        } catch (e) {
          status.textContent = e.message || "Refresh to see the latest turn.";
          if (!body.children.length) body.append(btn("Retry", () => load()));
        } finally {
          busy = false;
        }
      }
      load();
    }
    function home(name = "Home") {
      leaveSurface();
      if (!mobile && active && current && root.getBoundingClientRect().top < 0)
        root.scrollIntoView({ block: "start" });
      clear();
      page = name;
      current = "";
      root.className = "arena game-lobby";
      root.style.removeProperty("--play-accent");
      const days = profile.Day || {},
        xp = profile.XP || 0,
        rank = Math.floor(Math.sqrt(xp / 50)) + 1,
        start = 50 * (rank - 1) ** 2,
        next = 50 * rank ** 2;
      let streak = 0,
        offset = days[today()] ? 0 : 1;
      while (days[day(now() - (offset + streak) * ms)]) streak++;
      const todaySet = areasByDay().slice(0, 3);
      const weekly = array(7, (i) => days[day(now() - ms * i)] || 0);
      const challenge = () =>
        div(
          "game-list",
          ...todaySet.map((x) => {
            const complete = history(x).some((t) => day(t.at) === today());
            return gameItem(
              x,
              complete
                ? "Completed today"
                : pausedGames.has(x)
                  ? "Resume challenge"
                  : "Level " + level(x),
              undefined,
              complete ? "check" : undefined,
            );
          }),
        );
      if (name === "Home") {
        root.append(
          div("surface", over("Story mode · five adventures"), heading("Campaigns"), small("Follow an intercepted signal, plan a rescue or solve a case."), main("Open campaigns", () => host("open", {name:"Campaigns"}))),
          div("game-posters", signalPoster()),
          playerStrip(rank, xp, streak, start, next),
          row(
            action("Household table", "trophy", () => open("Household table")),
            action("Personal practice", "arrow", personalPlan),
          ),
        );
        resumeShelf();
        root.append(
          div(
            "bar apart",
            heading("Play by topic"),
            action("All games", "arrow", () => jump("Explore"), "text-link"),
          ),
          collections(),
          div(
            "bar apart",
            heading("Today’s challenges"),
            action("Goals", "trophy", () => jump("Challenges"), "text-link"),
          ),
          challenge(),
          heading("Around the table"),
          div("game-list", ...labs.slice(38, 42).map((x) => gameItem(x))),
        );
      } else if (name === "Explore") {
        directory();
      } else if (name === "Challenges") {
        const q = Math.floor(new Date().getUTCMonth() / 3),
          quarter = Object.entries(days).filter(
            ([d]) =>
              d.slice(0, 4) === today().slice(0, 4) &&
              Math.floor((Number(d.slice(5, 7)) - 1) / 3) === q,
          );
        root.append(
          over("Your daily set"),
          heading("Challenges"),
          challenge(),
          div(
            "surface",
            over("Weekly goal"),
            heading(weekly.filter(Boolean).length + " of 5 practice days"),
            progress(weekly.filter(Boolean).length, 5),
            over("Season " + (q + 1)),
            heading(quarter.length + " of 30 active days"),
            progress(quarter.length, 30),
          ),
        );
        const best = profile.Best || {};
        const mastered = (names) => names.filter((k) => best[k] >= 90).length;
        const badges = [
          ["First steps", xp, 1, "XP"],
          ["On a roll", longestRun(days), 3, "consecutive days"],
          [
            "All rounder",
            Object.values(best).filter((v) => v === 100).length,
            5,
            "perfect scores in different drills",
          ],
          ["Dedicated", xp, 500, "XP"],
          [
            "Number sense",
            mastered([...labs.slice(42), ...courses.slice(0, 3)]),
            6,
            "math games at 90%",
          ],
          [
            "Explorer",
            mastered(["Geography", ...courses.slice(3)]),
            3,
            "geography games at 90%",
          ],
        ];
        root.append(
          heading(
            "Achievements · " +
              badges.filter(([, n, goal]) => n >= goal).length +
              "/" +
              badges.length,
          ),
          div(
            "cards",
            ...badges.map(([label, n, goal, unit]) =>
              div(
                n >= goal ? "box medal earned" : "box medal",
                over(n >= goal ? "◆ Earned" : "In progress"),
                title(label),
                progress(Math.min(n, goal), goal),
                small(Math.min(n, goal) + " / " + goal + " " + unit),
              ),
            ),
          ),
        );
        root.append(heading("Skill paths"));
        for (const [name, steps] of [
          [
            "Recall",
            ["Number memory", "Visual memory", "Matching pairs", "Dual n-back"],
          ],
          ["Spatial", ["Maze", "Mental rotation", "Tangrams", "Cube nets"]],
          ["Music", ["Pitch", "Rhythm", "Intervals", "Chords"]],
          ["Numbers", ["Rapid math", "Percentages", "Fractions", "Sequences"]],
          [
            "Algebra",
            [
              "Target number",
              "Balance the scales",
              "Percent change",
              "Pattern lock",
            ],
          ],
          [
            "Number theory",
            ["Common factors", "Remainders", "Square sprint", "Prime hunt"],
          ],
          ["Language", ["Typing", "Spelling", "Anagrams", "Comprehension"]],
        ]) {
          const ready = steps.filter(
            (k) => (profile.Best?.[k] || 0) >= 90,
          ).length;
          const next = steps.find((k) => (profile.Best?.[k] || 0) < 90);
          const unlocked = ready === steps.length;
          const path = fold(
            name + " · " + (unlocked ? "Final unlocked" : ready + "/4"),
            small(
              "Score 90% in each exercise to unlock the final. Practice any step in Explore.",
            ),
            ...steps.map((k) =>
              div(
                "bar apart",
                btn(k, () => lab(k)),
                small(
                  (profile.Best?.[k] || 0) +
                    "% " +
                    (k === next ? "· Next" : ""),
                ),
              ),
            ),
          );
          if (unlocked)
            path.append(
              main("Start final · Level 8", () => lab(steps[0], 8, steps)),
            );
          root.append(path);
        }
        const hour = select(
          "Practice hour",
          array(24, (i) => i + ":00"),
          "18:00",
          () => {},
        );
        const reminder = async (value) => {
          try {
            await api("remind", {
              ply: value,
              name: Intl.DateTimeFormat().resolvedOptions().timeZone,
            });
            toast(value < 0 ? "Reminder off" : "Practice reminder saved");
          } catch {
            toast("Reconnect to update reminders.");
          }
        };
        root.append(
          fold(
            "Daily practice reminder",
            row(
              hour,
              main("Schedule", () => reminder(parseInt(hour.value))),
              btn("Turn off", () => reminder(-1)),
            ),
          ),
        );
        const panel = div("surface");
        root.append(panel);
        async function ranks(action) {
          try {
            const { scores } = await api(action);
            const me = scores.some((s) => s.me);
            panel.replaceChildren(
              heading("Household league"),
              small("Share only your name and total XP."),
              btn(me ? "Leave league" : "Join league", () =>
                ranks(me ? "hide" : "share"),
              ),
              ...scores.map((s) =>
                div("bar apart", title(s.name), s.xp + " XP"),
              ),
            );
          } catch {
            panel.replaceChildren(small("League unavailable offline"));
          }
        }
        void ranks("board");
      } else {
        const past = log.filter((x) => day(x.at) >= day(now() - 6 * ms));
        const previousXP = array(
          7,
          (i) => days[day(now() - (7 + i) * ms)] || 0,
        ).reduce((a, b) => a + b, 0);
        const changeXP = weekly.reduce((a, b) => a + b, 0) - previousXP;
        const recentNames = [...new Set(past.map((x) => x.drill))];
        const retry = recentNames.find(
          (x) =>
            (labs.includes(x) || courses.includes(x)) &&
            pct(history(x)[0]) < 90,
        );
        root.append(
          heading("Your progress"),
          div(
            "surface",
            over("Last seven days"),
            heading(
              weekly.reduce((a, b) => a + b) +
                " XP · " +
                weekly.filter(Boolean).length +
                " days",
            ),
            small(
              (changeXP > 0 ? "+" : "") +
                changeXP +
                " XP from the previous week · " +
                recentNames.length +
                " activities",
            ),
            retry
              ? row(
                  btn("Practice again · " + retry, () => open(retry)),
                  small("Last score " + pct(history(retry)[0]) + "%"),
                )
              : null,
            small(
              past.length +
                " recent rounds · " +
                Math.round(past.reduce((a, b) => a + b.millis, 0) / 60000) +
                " minutes",
            ),
            div(
              "heat",
              ...array(84, (i) => {
                const k = day(now() - (83 - i) * ms),
                  x = node("span");
                x.title = k + " · " + (days[k] || 0) + " XP";
                if (days[k])
                  x.style.background =
                    "rgba(169,234,149," + (0.3 + days[k] / 260) + ")";
                return x;
              }),
            ),
          ),
          row(
            heading("Skill progress"),
            btn("Practice log", () => open("Practice log")),
          ),
        );
        for (const [k, v] of Object.entries(profile.Skills || {}).sort(
          (a, b) => b[1] - a[1],
        ))
          root.append(
            div(
              "box",
              div(
                "bar apart",
                title(k),
                small("Lv " + (1 + Math.floor(v / 100)) + " · " + v + " XP"),
              ),
              progress(v % 100),
              stats(k),
            ),
          );
      }
    }

    function experimentsMenu() {
      stage("Simulations", "sky").append(
        div(
          "banner",
          over("Decision lab"),
          heading("A new scenario each day"),
          small(
            "Practise with fictional companies and synthetic markets. Replay the same conditions to compare choices.",
          ),
        ),
        div(
          "cards",
          ...experiments.map((name, i) =>
            tile(
              name,
              ["▦", "◎", "⇆", "?", "∑"][i],
              [
                "Price a product and grow a team",
                "Balance jobs and inflation",
                "Trade against a changing spread",
                "Probability, auctions and risk",
                "Puzzles and mental shortcuts",
              ][i],
              i % 2 ? "purple" : "sky",
            ),
          ),
        ),
      );
    }
    function experiment(name, seed = effectiveDay(), options = {}) {
      const random = seeded(name + seed),
        area = stage(name, "sky", experimentsMenu),
        body = div("sim-body"),
        start = now();
      const company = name === "Founder",
        bank = name === "Central bank",
        trading = name === "Order book";
      const settings = [
        "Steady growth",
        "Supply squeeze",
        "Boom & bust",
        "Long recession",
        "Uncharted",
      ];
      const scenario = options.scenario || settings[0];
      const difficulty = options.difficulty || Math.min(8, level(name));
      const rounds = options.rounds || 12;
      const journal = [];
      const target = Math.ceil(rounds * (0.5 + difficulty * 0.025));
      const initial = company ? 4500 : 10000;
      const plan = { scenario, difficulty, rounds };
      const restart = (change) =>
        experiment(name, seed, { ...plan, ...change });
      const peak = () => Math.max(...trace);
      const trough = () => Math.min(...trace);
      const events = [
        ["Quiet quarter", 0, 0, 0],
        ["Transport strike", -1, 2, 1],
        ["New infrastructure", 2, -1, 0],
        ["Fuel shortage", -2, 3, 2],
        ["Hiring wave", 1, 1, 0],
        ["Export surge", 3, 0, 0],
        ["Credit freeze", -3, 2, 2],
        ["Efficiency gains", 1, -2, -1],
      ];
      const choices = company
        ? [
            ["Team", 1, 12, 4],
            ["Unit price", 8, 30, 17],
            ["Product research", 0, 350, 100],
          ]
        : bank
          ? [
              ["Interest rate", 0, 12, 4],
              ["Tax rate", 10, 35, 21],
              ["Public spending", 10, 35, 22],
              ["Import tariff", 0, 20, 5],
            ]
          : [["Orders · sell / buy", -25, 25, 0]];
      let t = 0,
        net = company ? 4500 : 10000,
        price = 100,
        shares = 0,
        inflation = 5,
        jobs = 94,
        debt = 50,
        tech = 1,
        points = 0;
      const trace = [bank ? jobs : net];
      area.append(body);
      function chart() {
        const lo = Math.min(...trace) - 1,
          hi = Math.max(...trace) + 1;
        const svg = document.createElementNS(
          "http://www.w3.org/2000/svg",
          "svg",
        );
        svg.setAttribute("viewBox", "0 0 600 97");
        svg.setAttribute("class", "sim-trace");
        svg.setAttribute(
          "aria-label",
          (bank ? "Employment" : "Net assets") +
            " by round " +
            trace.map((x) => x.toFixed(1)).join(", "),
        );
        const line = document.createElementNS(svg.namespaceURI, "polyline");
        line.setAttribute("fill", "none");
        line.setAttribute("stroke", "#7ff8cb");
        line.setAttribute("stroke-width", "4");
        line.setAttribute(
          "points",
          trace
            .map(
              (v, i) =>
                8 +
                (i * 584) / rounds +
                "," +
                (85 - (72 * (v - lo)) / (hi - lo)),
            )
            .join(" "),
        );
        svg.append(line);
        return svg;
      }
      function turn(report = "") {
        const final = t === rounds;
        const data = company
          ? { Capital: net, Quality: tech, Capacity: choices[0][3] * 30 }
          : bank
            ? { "Inflation %": inflation, "Employment %": jobs, "Debt %": debt }
            : {
                Cash: net,
                Shares: shares,
                Price: price,
                Assets: net + shares * price,
              };
        body.replaceChildren(
          row(over("Scenario " + seed), small(t + " / " + rounds), stats(name)),
          progress(t, rounds),
          div(
            "sim-values",
            ...Object.entries(data).map(([k, v]) =>
              div("", small(k), title(String(Math.round(v * 10) / 10))),
            ),
          ),
          chart(),
        );
        const checkpoint = Math.floor(t / 4);
        if (!t) {
          body.prepend(
            div(
              "sim-brief",
              over("Choose a campaign"),
              row(
                select("Scenario", settings, scenario, (v) =>
                  restart({ scenario: v }),
                ),
                select(
                  "Length",
                  [8, 12, 18, 24, 36].map((n) => n + " rounds"),
                  rounds + " rounds",
                  (v) => restart({ rounds: parseInt(v) }),
                ),
                select(
                  "Difficulty",
                  array(12, (i) => "Level " + (i + 1)),
                  "Level " + difficulty,
                  (v) => restart({ difficulty: +v.slice(6) }),
                ),
              ),
              small(
                "Win " +
                  target +
                  " rounds. Every four rounds, a new event changes the rules. Replay to test a different strategy.",
              ),
            ),
          );
        } else {
          body.prepend(
            row(
              title(scenario),
              over(
                "Level " +
                  difficulty +
                  " · " +
                  points +
                  " / " +
                  target +
                  " wins",
              ),
            ),
          );
          body.append(
            fold(
              "Decision log · " + t + " rounds",
              ...journal
                .slice()
                .reverse()
                .map((note) => div("sim-log", note)),
            ),
          );
        }
        if (report) body.append(div("sim-feedback", report));
        if (final) {
          save(
            "Lab",
            name,
            points,
            rounds,
            start,
            scenario + " · " + report,
            "",
            difficulty,
          );
          body.append(
            div(
              "sim-card",
              over("Results"),
              heading(points + " successful rounds"),
              small(
                (points >= target
                  ? "Target reached. "
                  : "Target missed by " + (target - points) + " rounds. ") +
                  (bank
                    ? "Employment range " +
                      trough().toFixed(1) +
                      "–" +
                      peak().toFixed(1) +
                      "%"
                    : "Return " +
                      ((trace.at(-1) / initial - 1) * 100).toFixed(1) +
                      "% · Peak " +
                      peak().toFixed(0) +
                      " · Low " +
                      trough().toFixed(0)),
              ),
              main("Next campaign", () =>
                experiment(name, seed, {
                  ...plan,
                  scenario:
                    settings[
                      (settings.indexOf(scenario) + 1) % settings.length
                    ],
                  difficulty: Math.min(12, difficulty + 1),
                }),
              ),
              row(
                main("Try again", () => restart({})),
                btn("Another scenario", () =>
                  experiment(name, String(now()), plan),
                ),
              ),
            ),
          );
          if (points >= target) victory();
          return;
        }
        const eventRng = seeded(name + seed + "phase" + checkpoint);
        const event =
          events[
            scenario === "Steady growth"
              ? [0, 2, 4, 7][checkpoint % 4]
              : scenario === "Supply squeeze"
                ? [1, 3, 4, 7][checkpoint % 4]
                : scenario === "Boom & bust"
                  ? [5, 4, 6, 3][checkpoint % 4]
                  : scenario === "Long recession"
                    ? [6, 3, 1, 0][checkpoint % 4]
                    : eventRng(events.length)
          ];
        const costPerUnit = 7 + event[2];
        const spread = Math.max(1, 1 + event[3] + Math.floor(difficulty / 7));
        const shock = random(7) - 3 + event[1],
          climate =
            shock > 0 ? "Expansion" : shock < 0 ? "Slowdown" : "Neutral",
          rival = 13 + random(10);
        const bid = price - spread,
          ask = price + spread,
          depth = Math.max(2, 5 + random(16) - event[3] * 3),
          fee = 0.005;
        const field = div(
          "sim-card",
          over("Round " + (t + 1) + " · " + event[0]),
          small(
            (company
              ? "Unit cost " + costPerUnit
              : bank
                ? "Supply pressure " + (event[2] * 0.25).toFixed(2) + " pp"
                : "Spread " + spread * 2) +
              " · Next event in " +
              Math.min(rounds - t, 4 - (t % 4)) +
              " rounds",
          ),
          heading(
            company
              ? climate + " · competitor price " + rival
              : bank
                ? climate + " · trade shock " + shock
                : climate + " · news signal " + shock,
          ),
          small(
            company
              ? "Grow capital. Each person makes 30 units and costs 170. Production costs change with events. Research improves demand from next round."
              : bank
                ? "Keep inflation between 1–4%, employment above 92% and debt below 70%. Higher rates cool demand, higher spending stimulates it."
                : "Grow net assets. Each 5 units beyond displayed depth adds one to slippage. Fees are 0.5%. No short sales.",
          ),
        );
        if (trading)
          field.append(
            div(
              "sim-values",
              div("", small("Bids · funds"), title(depth + " × " + bid)),
              div("", small("Offers · dealers"), title(depth + " × " + ask)),
            ),
          );
        const preview = small("");
        function quote() {
          const order = choices[0][3],
            side = Math.sign(order),
            count = Math.abs(order),
            slip = Math.ceil(Math.max(0, count - depth) / 5);
          const unit = price + side * (spread + slip),
            cost = unit * order + unit * count * fee;
          if (trading)
            preview.textContent = count
              ? "Fill " +
                count +
                " × " +
                unit +
                " · fees " +
                (unit * count * fee).toFixed(2)
              : "Hold this round";
          return [order, cost];
        }
        for (const opt of choices) {
          const label = title(""),
            slider = node("input");
          slider.type = "range";
          slider.min = opt[1];
          slider.max = opt[2];
          slider.value = opt[3];
          slider.setAttribute("aria-label", opt[0]);
          slider.oninput = () => {
            opt[3] = Number(slider.value);
            label.textContent = opt[0] + " · " + opt[3];
            if (trading) quote();
          };
          slider.oninput();
          field.append(div("sim-slider", label, slider));
        }
        field.append(
          preview,
          main("Advance round", () => {
            const [a, b, c, d] = choices.map((x) => x[3]);
            let summary, win;
            if (company) {
              const demand = Math.max(
                0,
                Math.round(
                  85 +
                    8 * (rival - b) +
                    9 * shock +
                    15 * tech +
                    random(20) -
                    difficulty * 4,
                ),
              );
              const sold = Math.min(a * 30, demand),
                margin = sold * (b - costPerUnit),
                profit = margin - 170 * a - c;
              net += profit;
              tech += Math.sqrt(c) / 30;
              summary =
                sold +
                " of " +
                demand +
                " orders filled. Margin " +
                margin +
                " − payroll " +
                170 * a +
                " − research " +
                c +
                " = " +
                profit +
                ". " +
                (sold < demand
                  ? "Capacity constrained sales."
                  : "Watch for idle capacity.");
              win = profit > 0 && net > 0;
            } else if (bank) {
              const demand =
                0.24 * (c - b) + 0.35 * (4 - a) + 0.3 * shock - 0.04 * d;
              inflation = cap(
                0.73 * inflation +
                  0.66 +
                  demand +
                  0.04 * d +
                  event[2] * 0.25 +
                  (random(7) - 3) * difficulty * 0.08,
                -6,
                30,
              );
              jobs = cap(jobs * 0.8 + 18.8 + demand, 70, 99.8);
              debt = cap(debt + c - b + 0.004 * a * debt - 0.08 * d, 0, 200);
              summary =
                "Demand impulse " +
                demand.toFixed(2) +
                ". " +
                (inflation > 4
                  ? "Cool demand by raising rates."
                  : jobs < 92
                    ? "Consider a larger stimulus."
                    : debt >= 70
                      ? "Reduce the spending gap."
                      : "Keep price pressure contained.");
              win = inflation >= 1 && inflation <= 4 && jobs >= 92 && debt < 70;
            } else {
              const [order, cost] = quote();
              if (shares + order < 0 || cost > net) {
                preview.textContent = "Order exceeds holdings or cash.";
                return;
              }
              const previous = net + shares * price;
              shares += order;
              net -= cost;
              choices[0][3] = 0;
              const delta =
                2 * shock + random(7 + difficulty * 2) - 3 - difficulty;
              price = Math.max(10, price + delta);
              const gain = net + shares * price - previous;
              summary =
                "Order flow moved the price by " +
                delta +
                ". Change after spread and fees " +
                gain.toFixed(2) +
                ".";
              win = gain > 0 || (shares === 0 && order === 0 && delta < 0);
            }
            journal.push(
              t +
                1 +
                " · " +
                event[0] +
                " · " +
                [a, b, c, d]
                  .filter((v) => v !== undefined)
                  .map((v, i) => choices[i][0] + " " + v)
                  .join(" · ") +
                " — " +
                summary,
            );
            if (win) points++;
            trace.push(bank ? jobs : net + (trading ? shares * price : 0));
            t++;
            turn(summary);
          }),
        );
        body.append(field);
      }
      turn();
    }
    function workshop(name, seed = effectiveDay()) {
      const area = stage(name, "purple", mathematics),
        body = div("sim-body"),
        rng = seeded(seed + name),
        start = now();
      let hits = 0,
        index = 0;
      area.append(body);
      const mathMode = name === "Number workshop";
      function next() {
        const n = 3 + rng(6),
          a = 2 + rng(4),
          b = 7 + rng(10),
          k = 1 + rng(3),
          u = n + 2,
          p = 10 * (1 + rng(6));
        const deck = mathMode
          ? [
              [
                "Pairs",
                "How many pairs from " + u + " people?",
                (u * (u - 1)) / 2,
                "Choose one of " +
                  u +
                  ", then one of " +
                  (u - 1) +
                  ". Divide by 2 to remove duplicates.",
              ],
              [
                "Count back",
                "Starting at " +
                  b * 10 +
                  ", take " +
                  n +
                  " steps of −" +
                  a +
                  ".",
                b * 10 - n * a,
                "Group " + n + " × " + a + " before subtracting.",
              ],
              [
                "Compound growth",
                "100 grows by " + p + "% twice. Final value?",
                (10 + p / 10) ** 2,
                "Multiply by " +
                  (1 + p / 100) +
                  " twice. The second gain includes the first.",
              ],
              [
                "Magic square",
                "Each line totals " +
                  15 * k +
                  ". Top row " +
                  8 * k +
                  " · ? · " +
                  6 * k,
                k,
                "Subtract both known entries from the magic constant. Every row, column and diagonal must match.",
              ],
              [
                "Roots",
                "Square root of " + b * b + "?",
                b,
                "Find the positive integer whose square equals " + b * b + ".",
              ],
              [
                "Ratios",
                "Split " +
                  (a + b) * n +
                  " in the ratio " +
                  a +
                  " : " +
                  b +
                  ". Smaller share?",
                a * n,
                "One part is " + n + ". Multiply it by " + a + ".",
              ],
              [
                "Powers",
                "How much is " + a + " cubed?",
                a ** 3,
                "Multiply " + a + " by itself twice more.",
              ],
              [
                "Prime test",
                "Which number is prime?",
                [11, 17, 19][k - 1],
                "Eliminate multiples of 2, 3 and 5. No larger prime factors need checking here.",
                [12, 21, 25],
              ],
              [
                "Missing sign",
                "Complete " + a + " ? " + b + " = " + a * b,
                "×",
                "Multiplication creates " + a + " groups of " + b + ".",
                ["+", "−", "÷"],
              ],
              [
                "Arithmetic crossing",
                "One number fills both blanks. Across □ + " +
                  a +
                  " = " +
                  (a + b) +
                  " · Down □ × " +
                  n +
                  " = " +
                  n * b,
                b,
                "Solve across by subtraction. Check down by multiplication.",
              ],
            ]
          : [
              [
                "Monty Hall",
                "From " +
                  u +
                  " doors you choose one. The host opens " +
                  (u - 2) +
                  " empty doors. Chance of winning by switching, nearest %?",
                Math.round((100 * (u - 1)) / u),
                "You began with a 1/" +
                  u +
                  " chance. The host knows the prize and always leaves one alternative. Switching wins whenever your first guess was wrong.",
              ],
              [
                "Bayes",
                "Of 100 signals, " +
                  n +
                  " are real. All real signals and " +
                  a +
                  " false alarms turn green. Given green, chance it is real, nearest %?",
                Math.round((100 * n) / (a + n)),
                "Count green signals first. " +
                  n +
                  " of " +
                  (n + a) +
                  " are real. Divide and multiply by 100.",
              ],
              [
                "Expected value",
                "Win 100 with " +
                  p +
                  "% probability, otherwise win zero. Entry costs " +
                  b +
                  ". Expected profit?",
                p - b,
                "Gross value is " +
                  p +
                  " per attempt. Subtract the fee every time.",
              ],
              [
                "Auction",
                "In a sealed second-price auction your private value is " +
                  b * 10 +
                  ". What is the truthful bid?",
                b * 10,
                "The highest bidder pays the next highest bid. Overbidding risks a loss. Underbidding risks missing a gain.",
              ],
              [
                "Portfolio",
                "Hold " +
                  p +
                  "% in a fund gaining 10%, the rest flat. Portfolio return in %?",
                p / 10,
                "Multiply the fund return by its weight. Only the invested fraction earns a return.",
              ],
              [
                "Risk limit",
                "Maximum loss " +
                  b * n +
                  ". Each unit risks " +
                  n +
                  ". Maximum units?",
                b,
                "Divide your loss budget by the potential loss per unit.",
              ],
              [
                "Median",
                "Median of 1, " + a + ", " + n * 2 + ", " + b * 4 + ", 200?",
                n * 2,
                "The third sorted value is insensitive to the extreme observation.",
              ],
              [
                "Game theory",
                "Choose a guaranteed " +
                  a +
                  " or a payoff between " +
                  -n +
                  " and " +
                  b +
                  ". Which payoff can you guarantee at best?",
                a,
                "Compare the worst cases. The uncertain strategy may lose " +
                  n +
                  ".",
              ],
              [
                "Conditional probability",
                "A bag holds " +
                  n +
                  " blue and " +
                  a +
                  " red. One red has already been removed. Chance the next is blue, nearest %?",
                Math.round((100 * n) / (n + a - 1)),
                "Only " +
                  (n + a - 1) +
                  " balls remain, including every blue ball.",
              ],
              [
                "Market maker",
                "You buy " +
                  n +
                  " units at " +
                  b +
                  " and sell at " +
                  (b + a) +
                  ". Total fees 2. Profit?",
                n * a - 2,
                "Each round trip earns " +
                  a +
                  " before costs. Multiply by " +
                  n +
                  ", then deduct fees.",
              ],
            ];
        if (mathMode) {
          deck.push(
            [
              "Grid paths",
              "You must move " +
                n +
                " steps east and 2 north. How many shortest routes?",
              ((n + 2) * (n + 1)) / 2,
              "Choose the two northward steps among " + (n + 2) + " positions.",
            ],
            [
              "Weighted mean",
              "Three tests averaged " +
                b * 4 +
                ". After a fourth the mean is " +
                (b * 4 + a) +
                ". Last result?",
              b * 4 + a * 4,
              "Subtract the earlier total from four times the final average.",
            ],
            [
              "Work rate",
              n +
                " pumps fill a tank in " +
                a * n +
                " hours. How long would " +
                n * a +
                " identical pumps need?",
              n,
              "Multiplying the number of pumps by " +
                a +
                " divides the time by " +
                a +
                ".",
            ],
          );
        } else {
          deck.push(
            [
              "Break-even",
              "Fixed costs are " +
                b * n +
                ". Each unit sells for " +
                (a + n) +
                " and costs " +
                a +
                ". Units to break even?",
              b,
              "Each sale contributes " + n + " toward fixed costs.",
            ],
            [
              "Decision tree",
              "A trial costs " +
                n +
                ". Success pays " +
                b * 10 +
                " with probability " +
                p +
                "%. Failure pays zero. Expected net result?",
              (b * p) / 10 - n,
              "Weight the payoff by its probability and deduct the cost of every trial.",
            ],
            [
              "Reorder point",
              "You sell " +
                n +
                " units a day. Deliveries take " +
                a +
                " days. Keep " +
                b +
                " units as safety stock. When should you order?",
              n * a + b,
              "Cover demand during the delivery window plus the safety reserve.",
            ],
            [
              "Opportunity cost",
              "Choose a project paying " +
                n * b +
                " instead of a guaranteed " +
                (a + b) +
                " or " +
                b +
                ". What is the value of the best forgone alternative?",
              a + b,
              "The larger alternative is the opportunity cost, not the sum of both.",
            ],
          );
        }
        const [topic, prompt, answer, why, alternates] = deck[index];
        const options = [
          answer,
          ...(alternates || [answer + 1, answer - a, answer + n + 1]),
        ];
        for (let i = 3; i > 0; i--) {
          const j = rng(i + 1);
          [options[i], options[j]] = [options[j], options[i]];
        }
        const buttons = div("sim-choice");
        body.replaceChildren(
          row(over(topic), small(index + 1 + " / " + deck.length)),
          progress(index, deck.length),
          heading(prompt),
          buttons,
        );
        for (const x of options)
          buttons.append(
            btn(String(x), () => {
              if (x === answer) hits++;
              for (const b of buttons.children) {
                b.disabled = true;
                if (b.textContent === String(answer)) b.classList.add("prime");
              }
              body.append(
                div(
                  "sim-card",
                  over(x === answer ? "Correct" : "Answer · " + answer),
                  div("sim-feedback", why),
                  main(++index === deck.length ? "Results" : "Next", () =>
                    index < deck.length
                      ? next()
                      : outcome(
                          name,
                          hits,
                          deck.length,
                          start,
                          hits === deck.length
                            ? ""
                            : "Try the missed steps again.",
                          () => workshop(name, String(now())),
                        ),
                  ),
                ),
              );
            }),
          );
      }
      next();
    }

    function mathematics() {
      const area = stage("Mathematics", "sky");
      const path = [...courses.slice(0, 3), ...extraMath, ...labs.slice(42)];
      const solved = path.filter((k) => profile.Best?.[k] >= 90);
      const next = path.find((k) => !solved.includes(k));
      area.append(
        div(
          "banner",
          over("Number studio"),
          heading(solved.length + " of " + path.length + " mastered"),
          progress(solved.length, path.length),
          small(
            "Earn 90% in each game. Hints are available throughout practice.",
          ),
          next && row(main("Try " + next, () => open(next))),
        ),
        div(
          "cards",
          tile("Decisions", "%", "Bayes, risk and auctions"),
          tile("Number workshop", "∑", "Powers, primes and ratios", "purple"),
          tile("Simulations", "↗", "Company, economy and trading", "sky"),
          tile("Make 24", "24", "Combine four numbers into 24"),
          tile("Sum grid", "▦", "Match row and column totals", "sky"),
          tile("Math relay", "↯", "Timed or relaxed · six topics", "signal"),
        ),
        heading("New challenges"),
        div(
          "cards",
          ...extraMath.map((name, i) =>
            tile(
              name,
              ["△", "±", "%", "÷", "◩", "⊕", "≈", "↗"][i],
              [
                "Build to the top",
                "Arrange the tiles",
                "Draw without replacement",
                "Split a composite",
                "Measure the shape",
                "Switch on the light",
                "Think in powers of ten",
                "Simulate a trade",
              ][i],
              "purple",
            ),
          ),
        ),
        heading("Practice by skill"),
        div(
          "cards",
          ...labs
            .slice(42)
            .map((name, i) =>
              tile(
                name,
                ["◎", "=", "∩", "%", "Δ", "²", "…", "P"][i],
                "",
                "sky",
              ),
            ),
        ),
      );
    }
    function targetGame() {
      const name = "Make 24",
        area = stage(name, "purple", mathematics),
        l = level(name);
      let hand = [1, 2, 3, 4];
      for (let i = 0; i < 30; i++) {
        const sample = array(4, () => 1 + rnd(Math.min(12, 5 + l)));
        if (make24(sample)) {
          hand = sample;
          break;
        }
      }
      let start = now();
      const stack = [],
        steps = [];
      let numbers = hand,
        chosen = -1,
        op = "",
        helped = false,
        finished = false;
      checkpoint(
        name,
        area,
        "purple",
        mathematics,
        (elapsed) => {
          start += elapsed;
        },
        () => finished,
      );
      function render(note = "") {
        const cards = div("number-hand");
        numbers.forEach((n, i) => {
          const b = btn(n, () => {
            if (finished) return;
            if (chosen === i) {
              chosen = -1;
              op = "";
            } else if (chosen < 0 || !op) chosen = i;
            else {
              const values = mergePair(numbers, chosen, i, op);
              if (!values)
                return render(
                  "Use only positive whole numbers. Try the other order.",
                );
              stack.push(numbers);
              steps.push(
                numbers[chosen] + " " + op + " " + n + " = " + values.at(-1),
              );
              numbers = values;
              chosen = -1;
              op = "";
              if (numbers.length === 1 && numbers[0] === 24) {
                finished = true;
                return outcome(
                  name,
                  helped ? 3 : 4,
                  4,
                  start,
                  steps.join(" · ") + (helped ? " · With help" : ""),
                  targetGame,
                );
              }
            }
            render();
          });
          b.setAttribute("aria-pressed", String(chosen === i));
          cards.append(b);
        });
        const actions = operators.map((symbol) => {
          const b = btn(symbol, () => {
            op = symbol;
            render();
          });
          b.disabled = chosen < 0;
          b.setAttribute("aria-pressed", String(op === symbol));
          return b;
        });
        const undo = btn("Undo", () => {
          numbers = stack.pop();
          steps.pop();
          chosen = -1;
          op = "";
          render();
        });
        undo.disabled = !stack.length;
        const hint = btn("Hint", () => {
          helped = true;
          const solution = make24(numbers);
          if (!solution)
            return render("This path cannot reach 24. Undo the last step.");
          const [i, j, symbol] = solution[0];
          chosen = i;
          op = symbol;
          render("Try " + numbers[i] + " " + symbol + " " + numbers[j] + ".");
        });
        const feedback = title(
          note ||
            (numbers.length === 1
              ? "Try a different path. Undo to keep playing."
              : chosen < 0
                ? "Pick your first number."
                : !op
                  ? "Choose an operation."
                  : "Pick a second number."),
        );
        feedback.setAttribute("role", "status");
        area.replaceChildren(
          div(
            "surface math-room",
            over("Level " + l + " · Target 24"),
            small(
              "Use each number once. Keep every result a positive whole number.",
            ),
            cards,
            div("number-hand", ...actions),
            feedback,
            row(undo, hint, btn("New hand", targetGame)),
            ...steps.map((s) => small(s)),
          ),
        );
      }
      render();
    }
    function sumGrid() {
      const name = "Sum grid",
        area = stage(name, "sky", mathematics),
        l = level(name);
      const solution = shuffle(array(9, (i) => i + 1)),
        goal = totals(solution);
      let values = solution.slice(),
        selected = -1,
        helped = false,
        finished = false;
      const swap = (i, j) => {
        [values[i], values[j]] = [values[j], values[i]];
      };
      for (let i = 0; i < Math.min(9, l + 2); i++) swap(rnd(9), rnd(9));
      if (totals(values).every((n, i) => n === goal[i])) swap(0, 1);
      let start = now();
      const moves = [];
      checkpoint(
        name,
        area,
        "sky",
        mathematics,
        (elapsed) => {
          start += elapsed;
        },
        () => finished,
      );
      const draw = (note = "") => {
        const sums = totals(values);
        const count = sums.filter((n, i) => n === goal[i]).length;
        if (count === 6) {
          if (finished) return;
          finished = true;
          return outcome(
            name,
            helped ? 5 : 6,
            6,
            start,
            "All six sums matched · " +
              moves.length +
              " swaps" +
              (helped ? " · With help" : ""),
            sumGrid,
          );
        }
        const tiles = div("sum-grid");
        for (let n = 0; n < 16; n++) {
          const r = Math.floor(n / 4),
            c = n % 4;
          if (r === 3 || c === 3) {
            if (n === 15) {
              tiles.append(title(count + "/6"));
              continue;
            }
            const k = r === 3 ? c + 3 : r;
            const text = div(
              sums[k] === goal[k] ? "sum matched" : "sum",
              title(goal[k]),
              small("Now " + sums[k]),
            );
            text.setAttribute(
              "aria-label",
              (r === 3 ? "Column " + (c + 1) : "Row " + (r + 1)) +
                " requires " +
                goal[k] +
                ", current sum " +
                sums[k],
            );
            tiles.append(text);
            continue;
          }
          const i = r * 3 + c;
          const b = btn(values[i], () => {
            if (selected < 0) selected = i;
            else {
              if (selected !== i) {
                moves.push([selected, i]);
                swap(selected, i);
              }
              selected = -1;
            }
            draw();
          });
          b.setAttribute("aria-pressed", String(selected === i));
          b.setAttribute(
            "aria-label",
            "Row " + (r + 1) + ", column " + (c + 1) + ", " + values[i],
          );
          tiles.append(b);
        }
        const undo = btn("Undo", () => {
          swap(...moves.pop());
          selected = -1;
          draw();
        });
        undo.disabled = !moves.length;
        const hint = btn("Hint", () => {
          helped = true;
          const i = values.findIndex((v, k) => v !== solution[k]);
          selected = i;
          draw(
            "One solution puts " + solution[i] + " in the highlighted square.",
          );
        });
        area.replaceChildren(
          div(
            "surface math-room",
            over("Level " + l + " · " + moves.length + " swaps"),
            small(
              "Swap two numbers. Match the six totals along the edges in any arrangement.",
            ),
            tiles,
            title(
              note ||
                (selected < 0
                  ? "Choose a square."
                  : "Select another square to swap."),
            ),
            row(undo, hint, btn("New grid", sumGrid)),
          ),
        );
      };
      draw();
    }
    function relayMenu() {
      const area = stage("Math relay", "signal", mathematics);
      const topics = [
        "Mix",
        "Rates",
        "Percentages",
        "Algebra",
        "Roots",
        "Counting",
        "Sequences",
      ];
      const picker = select("Topic", topics, topics[0], () => {});
      area.append(
        div(
          "banner",
          over("Eight questions · Level " + level("Math relay")),
          heading("Find your rhythm"),
          small(
            "Study each solution as you go, or race the clock and review mistakes afterwards.",
          ),
          picker,
          row(
            main("Practice", () => relay(topics, picker.value, false)),
            btn("60 seconds", () => relay(topics, picker.value, true)),
          ),
          stats("Math relay"),
        ),
      );
    }
    function relay(topics, topic, timed, retry) {
      const name = "Math relay",
        area = stage(name, "signal", relayMenu),
        l = level(name);
      const deck =
        retry ||
        array(8, (i) => {
          const kind =
            topic === "Mix" ? topics[(i % (topics.length - 1)) + 1] : topic;
          const a = 2 + rnd(5 + l),
            b = 2 + rnd(4 + l),
            c = 1 + rnd(4 + l);
          const base = 10 * a,
            percent = 10 * (1 + rnd(9));
          switch (kind) {
            case "Rates":
              return [
                kind,
                a * b +
                  " km in " +
                  a +
                  " hours. How far in " +
                  (a + c) +
                  " hours at the same speed?",
                b * (a + c),
                "Speed is " + b + " km/h. Multiply by " + (a + c) + ".",
              ];
            case "Percentages":
              return [
                kind,
                "Increase " + base + " by " + percent + "%.",
                base + (a * percent) / 10,
                "Add " + (a * percent) / 10 + " to the original " + base + ".",
              ];
            case "Algebra":
              return [
                kind,
                a + "x + " + c + " = " + (a * b + c) + ". Find x.",
                b,
                "Subtract " + c + ", then divide " + a * b + " by " + a + ".",
              ];
            case "Roots":
              return [
                kind,
                "Which whole number is just below √" +
                  (a * a + (c % (2 * a)) + 1) +
                  "?",
                a,
                "The value under the root lies between " +
                  a +
                  "² and " +
                  (a + 1) +
                  "².",
              ];
            case "Counting":
              return [
                kind,
                "A bag has " +
                  a +
                  " red and " +
                  b +
                  " blue balls. How many red–blue pairs are possible?",
                a * b,
                "Each of " +
                  a +
                  " red balls can pair with any of " +
                  b +
                  " blue balls.",
              ];
            default:
              return [
                kind,
                "Constant second difference · " +
                  array(4, (i) => a + i * b + i * i * c).join(", ") +
                  ", ?",
                a + 4 * b + 16 * c,
                "The gaps grow by " +
                  2 * c +
                  " each time. Add " +
                  (b + 7 * c) +
                  " next.",
              ];
          }
        });
      const errors = [],
        start = now(),
        clock = title("");
      let index = 0,
        hits = 0,
        finished = false;
      function finish() {
        if (finished) return;
        finished = true;
        errors.push(...deck.slice(index));
        outcome(
          name,
          hits,
          deck.length,
          start,
          topic + " · " + (timed ? "60-second relay" : "Practice"),
          relayMenu,
        );
        if (errors.length)
          root.querySelector(".surface").append(
            main("Practice missed", () => relay(topics, topic, false, errors)),
            fold(
              "Worked solutions",
              ...errors.map(([, q, a, note]) =>
                div("box", title(q), small("Answer · " + a + " · " + note)),
              ),
            ),
          );
      }
      function draw() {
        if (index === deck.length) return finish();
        const [kind, q, a, note] = deck[index],
          buttons = div("geo-choices");
        let answered = false;
        const pool = shuffle(
          [1, 2, 3, 4, 5, -1, -2, -3, -4, -5].filter((x) => x + a > 0),
        ).slice(0, 3);
        for (const option of shuffle([a, ...pool.map((n) => a + n)])) {
          const b = btn(option, () => {
            if (answered || finished) return;
            if (timed && now() - start >= 60000) return finish();
            answered = true;
            if (a === option) hits++;
            else errors.push(deck[index]);
            index++;
            if (timed) return draw();
            for (const item of buttons.children) {
              item.disabled = true;
              if (+item.textContent === a) item.classList.add("right");
              else if (item === b) item.classList.add("miss");
            }
            area.append(
              div(
                "surface",
                over(option === a ? "Correct" : "Answer · " + a),
                title(note),
                main(index === deck.length ? "Results" : "Continue", draw),
              ),
            );
          });
          buttons.append(b);
        }
        area.replaceChildren(
          row(
            over(kind + " · " + (index + 1) + " / " + deck.length),
            timed ? clock : null,
          ),
          progress(index, deck.length),
          div("surface math-room", heading(q), buttons),
        );
      }
      if (timed) {
        clock.textContent = "60 s";
        timers(
          () => {
            const remain = Math.ceil(60 - (now() - start) / 1000);
            if (remain <= 0) return finish();
            clock.textContent = remain + " s";
          },
          250,
          true,
        );
      }
      draw();
    }

    const places = [
      "Egypt|Cairo|EG",
      "Kenya|Nairobi|KE",
      "Algeria|Algiers|DZ",
      "Tunisia|Tunis|TN",
      "Morocco|Rabat|MA",
      "Ghana|Accra|GH",
      "Libya|Tripoli|LY",
      "Nigeria|Abuja|NG",
      "Senegal|Dakar|SN",
      "Uganda|Kampala|UG",
      "Rwanda|Kigali|RW",
      "Ethiopia|Addis Ababa|ET",
      "Angola|Luanda|AO",
      "Namibia|Windhoek|NA",
      "Mali|Bamako|ML",
      "Chad|N’Djamena|TD",
      "France|Paris|FR",
      "Spain|Madrid|ES",
      "Germany|Berlin|DE",
      "Italy|Rome|IT",
      "Greece|Athens|GR",
      "Norway|Oslo|NO",
      "United Kingdom|London|GB",
      "Ireland|Dublin|IE",
      "Sweden|Stockholm|SE",
      "Poland|Warsaw|PL",
      "Finland|Helsinki|FI",
      "Portugal|Lisbon|PT",
      "Belgium|Brussels|BE",
      "Austria|Vienna|AT",
      "Hungary|Budapest|HU",
      "Iceland|Reykjavík|IS",
      "Japan|Tokyo|JP",
      "Jordan|Amman|JO",
      "Saudi Arabia|Riyadh|SA",
      "South Korea|Seoul|KR",
      "Thailand|Bangkok|TH",
      "Vietnam|Hanoi|VN",
      "Türkiye|Ankara|TR",
      "India|New Delhi|IN",
      "China|Beijing|CN",
      "Iraq|Baghdad|IQ",
      "Lebanon|Beirut|LB",
      "United Arab Emirates|Abu Dhabi|AE",
      "Oman|Muscat|OM",
      "Qatar|Doha|QA",
      "Nepal|Kathmandu|NP",
      "Indonesia|Jakarta|ID",
      "Brazil|Brasília|BR",
      "Canada|Ottawa|CA",
      "Argentina|Buenos Aires|AR",
      "Mexico|Mexico City|MX",
      "Peru|Lima|PE",
      "Chile|Santiago|CL",
      "Colombia|Bogotá|CO",
      "Jamaica|Kingston|JM",
      "Ecuador|Quito|EC",
      "Uruguay|Montevideo|UY",
      "United States|Washington, D.C.|US",
      "Cuba|Havana|CU",
      "Paraguay|Asunción|PY",
      "Haiti|Port-au-Prince|HT",
      "Belize|Belmopan|BZ",
      "Costa Rica|San José|CR",
      "Australia|Canberra|AU",
      "New Zealand|Wellington|NZ",
      "Fiji|Suva|FJ",
      "Papua New Guinea|Port Moresby|PG",
      "Samoa|Apia|WS",
      "Tonga|Nukuʻalofa|TO",
      "Vanuatu|Port Vila|VU",
      "Solomon Islands|Honiara|SB",
    ].map((x) => x.split("|"));
    const historyPlaces = [
      [
        "Memphis",
        "A royal capital near the head of the Nile Delta, opposite the pyramid fields.",
      ],
      [
        "Alexandria",
        "A Mediterranean port on the western side of the Nile Delta, famous for its lighthouse and library.",
      ],
      ["Cairo", "A Fatimid capital built north of Fustat."],
      ["Athens", "The Acropolis towers over this city in Attica."],
      [
        "Istanbul",
        "A port on the Bosporus that became an imperial capital of the Romans.",
      ],
      [
        "Xi’an",
        "The Han and Tang capital at the eastern end of major routes across Asia.",
      ],
      [
        "Dunhuang",
        "A desert crossroads known for paintings and manuscripts preserved in nearby caves.",
      ],
      [
        "Samarkand",
        "A trading center in the Zarafshan valley in present-day Uzbekistan.",
      ],
      ["Gao", "Capital of the Songhai Empire on the Niger River."],
      [
        "Timbuktu",
        "This center of learning near the Sahara traded books, grain and salt.",
      ],
    ];
    function flagImage(code) {
      const flags = window.practiceFlags;
      const img = node("img", "geo-flag");
      img.src = "data:image/svg+xml;base64," + flags[code];
      img.alt = "Identify this flag";
      return img;
    }
    function geography() {
      const area = stage("Geography", "sky");
      const regions = [
        "World",
        "Africa",
        "Europe",
        "Asia",
        "Americas",
        "Oceania",
      ];
      let region = "World";
      const picker = select("Region", regions, region, (x) => (region = x));
      area.append(
        div(
          "banner",
          over("Field guide"),
          heading("Explore the world"),
          small(
            places.length +
              " capitals · " +
              data.atlasPractice.sites.length +
              " historical places",
          ),
          stats("Geography"),
          row(btn("Explore historical maps", () => host("atlas", {}))),
        ),
        row(heading("Practice"), picker),
        tile(
          "Expedition",
          "⌖",
          "Risk points at each crossing. Save your clues for recall.",
          "signal",
          expedition,
        ),

        div(
          "cards",
          tile("Flags", "⚑", "Read the flag", "sky", () => round("Flags")),
          tile("Capitals", "◎", "Name the capital", "sky", () =>
            round("Capitals"),
          ),
          tile("Countries", "◉", "Identify the country", "", () =>
            round("Countries"),
          ),
          tile("Mixed trip", "↔", "Switch between both", "purple", () =>
            round("Mixed trip"),
          ),
        ),
        heading("Historical geography"),
        div(
          "cards",
          tile("Map hunt", "⌖", "Identify places on a world map", "sky"),
          tile("Time travel", "◷", "Which story happened first?", "purple"),
        ),
        tile(
          "Cities through time",
          "◷",
          "Follow clues from the historical map collection",
          "signal",
          () => round("Cities through time"),
        ),
      );
      function expedition() {
        const pane = stage("Expedition", "sky", geography);
        const origin = regions.indexOf(region) - 1;
        const pool =
          origin < 0 ? places : places.slice(16 * origin, 16 * origin + 16);
        const normalize = (text) =>
          text
            .normalize("NFD")
            .replace(/[\u0300-\u036f]/g, "")
            .toLowerCase()
            .replace(/[^a-z0-9]/g, "");
        const ranks = ["Guided", "Explorer", "Navigator", "Cartographer"];
        const adaptive = Math.floor((level("Geography") - 1) / 3);
        let rank = adaptive;
        const detail = small("");
        function describe() {
          detail.textContent = [
            "Match a flag, country or capital. Three hints and four choices.",
            "Spot similar names and neighbors. Two hints, then recall at the finish.",
            "Six close choices, two hints and free recall every third crossing.",
            "Recall every answer from memory. One hint for the entire journey.",
          ][rank];
        }
        describe();
        pane.append(
          div(
            "banner",
            over("Expedition · " + region),
            heading("Bank your discoveries"),
            select("Expedition level", ranks, ranks[rank], (x) => {
              rank = ranks.indexOf(x);
              describe();
            }),
            detail,
            small(
              "Bank what you earn, or risk your unbanked points to build a streak. An error costs the unbanked points. Your practice record always reflects accuracy.",
            ),
            main("Depart", begin),
          ),
        );
        function begin() {
          const deck = shuffle(pool).slice(0, 8 + rank * 2);
          const missed = [];
          const start = now();
          let clues = [3, 2, 2, 1][rank],
            bank = 0,
            stake = 0,
            streak = 0,
            index = 0;
          function cross() {
            const place = deck[index],
              [country, capital, code] = place;
            const mode = index % 4;
            const prompt =
              mode === 0 || mode === 3
                ? flagImage(code)
                : cue(mode === 1 ? capital : country);
            const key = mode > 1 ? 1 : 0;
            const correct = place[key];
            const recall =
              rank === 3 ||
              (rank === 2 && index % 3 === 2) ||
              (rank > 0 && index === deck.length - 1);
            const field = input(key ? "Capital" : "Country");
            const nearby = (x) =>
              Number(
                Math.floor(places.indexOf(x) / 16) ===
                  Math.floor(places.indexOf(place) / 16),
              ) +
              2 * Number(normalize(x[key])[0] === normalize(correct)[0]);
            const poolAnswers = shuffle(pool.filter((x) => x !== place));
            if (rank) poolAnswers.sort((a, b) => nearby(b) - nearby(a));
            const guesses = shuffle([
              correct,
              ...poolAnswers.slice(0, rank > 1 ? 5 : 3).map((x) => x[key]),
            ]);
            const choices = div("geo-choices");
            const hint = small(""),
              result = div("box");
            let locked = false,
              helped = false;
            const supply = btn("Clue · " + clues, () => {
              if (locked || !clues || helped) return;
              clues--;
              helped = supply.disabled = true;
              supply.textContent = "Clue · " + clues;
              if (recall)
                hint.textContent =
                  correct[0] + " · " + normalize(correct).length + " letters";
              else
                Array.from(choices.children)
                  .filter((x) => x.textContent !== correct)
                  .slice(0, 2)
                  .forEach((b) => (b.disabled = true));
            });
            supply.disabled = !clues;
            const guess = (text) => {
              if (locked || !normalize(text)) return;
              locked = true;
              const entered = normalize(text);
              const match =
                entered === normalize(correct) ||
                (code === "US" &&
                  (key
                    ? ["washington", "washingtondc"]
                    : ["usa", "us", "unitedstatesofamerica"]
                  ).includes(entered)) ||
                (code === "GB" && !key && entered === "uk") ||
                (code === "TR" && !key && entered === "turkey");
              if (match) {
                streak++;
                stake +=
                  (helped ? 5 : 10) * Math.min(streak, 5) * (recall ? 2 : 1);
                buzz();
              } else {
                missed.push(place);
                stake = streak = 0;
              }
              index++;
              const done = index === deck.length;
              if (done) {
                bank += stake;
                save(
                  "Lab",
                  "Geography",
                  index - missed.length,
                  index,
                  start,
                  "Expedition · " +
                    region +
                    " · " +
                    ranks[rank] +
                    " · " +
                    bank +
                    " points",
                  "",
                  rank * 3 + 1 + (missed.length <= 1 ? 2 : 0),
                );
              }
              choices.remove();
              supply.remove();
              hint.remove();
              result.setAttribute("role", "status");
              result.append(
                over(match ? "Correct" : "Remember this crossing"),
                title(country + " · " + capital),
                small(
                  done
                    ? bank +
                        " points · " +
                        (index - missed.length) +
                        " / " +
                        index +
                        " correct"
                    : bank + " safe · " + stake + " at risk",
                ),
                done
                  ? row(
                      main("New trip", expedition),
                      missed.length
                        ? btn("Review missed", () =>
                            round("Mixed trip", missed),
                          )
                        : null,
                      btn("Finish", geography),
                    )
                  : row(
                      main(stake ? "Press on" : "Next", cross),
                      stake
                        ? btn("Bank " + stake, () => {
                            bank += stake;
                            stake = streak = 0;
                            cross();
                          })
                        : null,
                    ),
              );
              pane.append(result);
            };
            if (recall) {
              field.onkeydown = (e) => {
                if (e.key === "Enter") guess(field.value);
              };
              choices.append(
                field,
                main("Check", () => guess(field.value)),
                btn("Reveal", () => guess("unknown")),
              );
            } else
              choices.append(...guesses.map((x) => btn(x, () => guess(x))));
            pane.replaceChildren(
              row(
                over(region + " · " + ranks[rank]),
                small(index + 1 + " / " + deck.length),
              ),
              progress(index, deck.length),
              div(
                "surface",
                over(key ? "Which capital?" : "Which country?"),
                prompt,
                choices,
                row(supply, hint),
              ),
              small(
                bank +
                  " banked · " +
                  stake +
                  " at risk · ×" +
                  Math.min(streak + 1, 5) +
                  " next",
              ),
            );
            if (recall && !mobile) field.focus({ preventScroll: true });
          }
          cross();
        }
      }
      function round(mode, missed) {
        const historical = mode === "Cities through time",
          regionId = regions.indexOf(region) - 1;
        const source = historical
          ? historyPlaces
          : regionId < 0
            ? places
            : places.slice(regionId * 16, regionId * 16 + 16);
        const deck = shuffle(missed || source).slice(0, 8);
        const start = now(),
          errors = [];
        let index = 0;
        const area = stage(mode, "sky", geography);
        function render() {
          const [country, capital, code] = deck[index];
          const reverse =
            historical ||
            mode === "Flags" ||
            mode === "Countries" ||
            (mode === "Mixed trip" && index % 2);
          const answer = reverse ? country : capital;
          const pool = source
            .map((x) => x[reverse ? 0 : 1])
            .filter((x) => x !== answer);
          const prompt = historical
            ? "Which historical place?"
            : reverse
              ? "Which country?"
              : "Which capital?";
          const choices = div("geo-choices"),
            result = div("surface");
          let locked = false;
          for (const option of shuffle([
            answer,
            ...shuffle(pool).slice(0, 3),
          ])) {
            const button = btn(option, () => {
              if (locked) return;
              locked = true;
              const hit = option === answer;
              if (!hit) errors.push(deck[index]);
              for (const b of choices.children) {
                b.disabled = true;
                if (b.textContent === answer) b.classList.add("right");
                else if (b === button) b.classList.add("miss");
              }
              index++;
              const score = index - errors.length;
              result.replaceChildren(
                over(hit ? "Correct" : "Remember this one"),
                title(
                  historical
                    ? country
                    : country + " · " + capital + " (" + code + ")",
                ),
                index === deck.length
                  ? main("See results", finish)
                  : main("Next question", render),
              );
              result.setAttribute("role", "status");
              area.append(result);
              if (index === deck.length)
                save(
                  "Lab",
                  "Geography",
                  score,
                  index,
                  start,
                  mode + " · " + (historical ? "History" : region),
                  "",
                  level("Geography"),
                );
              if (hit) buzz();
            });
            choices.append(button);
          }
          area.replaceChildren(
            row(over(prompt), small(index + 1 + " / " + deck.length)),
            progress(index, deck.length),
            div(
              "surface",
              historical
                ? title(capital)
                : mode === "Flags"
                  ? flagImage(code)
                  : cue(reverse ? capital : country),
              choices,
            ),
          );
        }
        function finish() {
          area.replaceChildren(
            div(
              "banner",
              over("Round complete"),
              heading(deck.length - errors.length + " / " + deck.length),
              progress(deck.length - errors.length, deck.length),
              row(
                errors.length
                  ? main("Retry missed", () => round(mode, errors))
                  : null,
                btn("New round", () => round(mode)),
                btn("Other modes", geography),
              ),
            ),
          );
          if (errors.length)
            area.append(
              heading("Review"),
              ...errors.map(([place, detail]) =>
                div("box", title(place), small(detail)),
              ),
            );
        }
        render();
      }
    }

    // Natural Earth land geometry follows the same projection as the Atlas viewer.
    function fieldMap(site) {
      const shape = (name, attrs) => {
        const el = document.createElementNS("http://www.w3.org/2000/svg", name);
        for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
        return el;
      };
      const point = { cx: site.x, cy: site.y };
      const location =
        Math.abs(90 - site.y).toFixed(1) +
        "° " +
        (site.y > 90 ? "S" : "N") +
        " · " +
        Math.abs(site.x - 180).toFixed(1) +
        "° " +
        (site.x > 180 ? "E" : "W");
      const map = shape("svg", {
        viewBox: "0 0 360 180",
        class: "field-map",
        role: "img",
        "aria-label": "World map with marker at " + location,
      });
      map.append(
        shape("path", {
          d: data.atlasPractice.land,
          fill: "#4a786e",
          "fill-rule": "evenodd",
        }),
        shape("circle", {
          ...point,
          r: 6,
          stroke: "#fff4bd",
          "stroke-width": 1,
          fill: "#f9ae3733",
        }),
        shape("circle", {
          ...point,
          r: 2.8,
          fill: "#ffcd6c",
          stroke: "#50391e",
          "stroke-width": 0.6,
        }),
      );
      return div("atlas-location", map, small(location));
    }
    function expedition(name, retry) {
      const map = name === "Map hunt";
      const area = stage(name, map ? "sky" : "purple", geography);
      const { sites } = data.atlasPractice;
      const events = sites.flatMap((site) =>
        site.events.map((event) => ({ ...event, place: site.name })),
      );
      const stamp = (n) => Math.abs(n) + (n < 0 ? " BCE" : " CE");
      const date = (e) =>
        (e.approx ? "c. " : "") +
        stamp(e.from) +
        (e.to !== e.from ? " – " + stamp(e.to) : "");
      const levelNow = level(name);
      const pool = map ? sites : events;
      const deck =
        retry ||
        shuffle(pool)
          .slice(0, 6)
          .map((item) => {
            if (map) {
              const distance = (x) => Math.hypot(x.x - item.x, x.y - item.y);
              const others = shuffle(
                sites.filter(
                  (x) => distance(x) > Math.max(7, 26 - levelNow * 2),
                ),
              );
              if (levelNow > 4)
                others.sort((a, b) => distance(a) - distance(b));
              return { item, choices: [item, ...others.slice(0, 3)] };
            }
            const candidates = shuffle(
              events.filter(
                (e) => e.place !== item.place && chronological(item, e),
              ),
            );
            const choices = [item, pick(candidates)].sort(
              (a, b) => a.from - b.from,
            );
            return { item: choices[0], choices };
          });
      const mistakes = [],
        start = now();
      let index = 0;
      const draw = () => {
        const { item, choices } = deck[index];
        const options = div("geo-choices");
        let locked = false,
          answerButton;
        for (const x of shuffle(choices)) {
          const b = btn(map ? x.name : x.place + " · " + x.title, () => {
            if (locked) return;
            locked = true;
            const hit = x === item;
            if (!hit) mistakes.push(deck[index]);
            for (const option of options.children) {
              option.disabled = true;
              if (option === answerButton) option.classList.add("right");
              else if (option === b) option.classList.add("miss");
            }
            index++;
            const done = index === deck.length;
            const notes = map ? item.events : choices;
            const panel = div(
              "surface",
              over(hit ? "Correct" : "Remember this one"),
              ...notes.map((e) =>
                div(
                  "timeline-note",
                  over(date(e)),
                  title((map ? item.name : e.place) + " · " + e.title),
                  small(e.detail),
                ),
              ),
            );
            panel.setAttribute("role", "status");
            if (done) {
              const score = index - mistakes.length;
              save(
                "Lab",
                name,
                score,
                index,
                start,
                map ? "Historical landmarks" : "Compare eras",
                "",
                levelNow,
              );
              panel.append(
                heading(score + " / " + index),
                row(
                  mistakes.length
                    ? main("Retry missed", () => expedition(name, mistakes))
                    : null,
                  btn("New round", () => expedition(name)),
                  btn("Geography", geography),
                ),
              );
            } else panel.append(main("Next", draw));
            area.append(panel);
            if (hit) buzz();
          });
          if (x === item) answerButton = b;
          options.append(b);
        }
        area.replaceChildren(
          row(
            over("Level " + levelNow),
            small(index + 1 + " / " + deck.length),
          ),
          progress(index, deck.length),
          div(
            "surface",
            heading(map ? "Which place is marked?" : "Which happened first?"),
            map ? fieldMap(item) : null,
            options,
          ),
        );
      };
      draw();
    }

    const vocabulary = [
      "rhythm|A recurring pattern in time",
      "meticulous|Extremely careful about detail",
      "resilient|Quick to recover",
      "lucid|Easy to understand",
      "transient|Short lived",
      "accommodate|Make room for",
      "ambiguous|Open to more than one reading",
      "privilege|A special right",
      "necessary|Required",
      "separate|Divide into parts",
      "persevere|Keep trying despite difficulty",
      "embarrass|Make someone feel self-conscious",
      "conscience|A sense of right and wrong",
      "calendar|A chart of dates",
      "curious|Eager to know",
      "language|A system of communication",
      "equilibrium|A state of balance",
      "ephemeral|Lasting a very short time",
      "parallel|Lines that stay the same distance apart",
      "precision|Exactness",
    ].map((x) => x.split("|"));
    function lab(name, forced, path) {
      const field = stage(
        name,
        [
          "Typing",
          "Pitch",
          "Rhythm",
          "Intervals",
          "Chords",
          "Sound sequence",
        ].includes(name)
          ? "signal"
          : "purple",
      );
      let l = forced || level(name),
        start = now(),
        n = Math.min(9, l + 3),
        again = () => lab(name),
        finished = false;
      const intro = div("round-tools"),
        body = div("surface");
      field.append(intro, body);
      if (!path) {
        intro.remove();
        panelHUD(field, name, l, body, session);
      }
      const rng =
        session?.type === "Trail"
          ? seeded(
              session.list[0] +
                "/" +
                session.step +
                "/" +
                name +
                "/" +
                session.round,
            )
          : session?.type === "Daily"
            ? seeded(effectiveDay() + name + session.round)
            : (n) => Math.floor(Math.random() * n);
      const rnd = rng,
        pick = (a) => a[rnd(a.length)],
        shuffle = (a) => {
          const v = Array.from(a);
          for (let i = v.length - 1; i > 0; i--) {
            const j = rnd(i + 1);
            [v[i], v[j]] = [v[j], v[i]];
          }
          return v;
        };
      if (
        !path &&
        !session &&
        [
          "Sudoku",
          "Nonogram",
          "Maze",
          "Tangrams",
          ...labs.slice(38, 42),
        ].includes(name)
      ) {
        checkpoint(
          name,
          field,
          "purple",
          () => home(page),
          (elapsed) => {
            start += elapsed;
          },
          () => finished,
        );
      }
      const reset = () => lab(name, l, path);
      intro.append(
        path
          ? over("Final · " + (path.indexOf(name) + 1) + "/4 · Level 8")
          : row(
              over("Level " + l),
              select(
                "Difficulty",
                array(12, (i) => i + 1),
                l,
                (x) => lab(name, +x),
              ),
            ),
        stats(name),
      );
      function done(hit, note = "", total = 1) {
        if (finished) return;
        finished = true;
        if (session && !path)
          return sessionAdvance(name, +hit, total, note, start, l);
        outcome(
          name,
          +hit,
          total,
          start,
          note,
          path ? () => lab(name, l, path) : again,
          "Lab",
          l,
        );
        if (path) {
          const next = path[path.indexOf(name) + 1];
          const passed = +hit / total >= 0.9;
          const end = root.querySelector(".surface");
          if (passed && next)
            end.append(main("Continue · " + next, () => lab(next, 8, path)));
          else if (passed) {
            save(
              "Lab",
              path[0] + " · Final",
              4,
              4,
              start,
              "Level 8 final complete",
              "",
              8,
            );
            end.append(heading("Final complete · 4/4"));
          } else end.append(small("Earn 90% to continue this path."));
        }
      }
      const grade = (v, answer, hint = "") => {
        const ok =
          String(v).trim().toLowerCase() === String(answer).toLowerCase();
        done(
          ok,
          (ok ? "Correct" : "Answer · " + answer) + (hint ? " · " + hint : ""),
        );
      };
      const options = (text, a, others, hint = "") => {
        const choices = row(
          ...shuffle([
            a,
            ...shuffle([...new Set(others)].filter((x) => x !== a)).slice(0, 3),
          ]).map((x) => btn(String(x), () => grade(x, a, hint), "wide")),
        );
        body.append(cue(text), choices);
      };
      const answer = (prompt, a, hint = "", numeric = false) => {
        const t = input("Your answer");
        if (numeric) return numericEntry(prompt, (v) => grade(+v, a, hint));
        const send = () => grade(t.value, a, hint);
        t.onkeydown = (e) => {
          if (e.key === "Enter") send();
        };
        body.append(cue(prompt), row(t, main("Check", send)));
      };
      const digits = array(n, () => rnd(10)),
        chars = "ABCDEFGHJKLMNPQRSTUVWXYZ";
      const reveal = (el, fn) => {
        body.append(
          main("Start", () => {
            start = now();
            body.replaceChildren(el);
            timers(
              () => {
                body.replaceChildren();
                fn();
              },
              Math.max(900, 2600 - l * 100),
            );
          }),
        );
      };
      const a = rnd(10 * l) + 2,
        b = rnd(8 * l) + 3,
        k = pick([2, 3, 4, 5, 6, 7, 8, 9]);

      // Tiny round controller shared by the memory, attention, language and listening games.
      // Everything lives for exactly one lab session, including keyboard bindings.
      function studio(theme, caption, rule) {
        body.classList.add("cog", "cog-" + theme);
        const eyebrow = node("span", "cog-label", caption),
          count = node("span", "cog-meter"),
          prompt = node("h2", "cog-prompt", rule),
          panel = div("cog-panel"),
          feedback = node("div", "cog-feedback"),
          dock = div("cog-dock");
        feedback.setAttribute("role", "status");
        prompt.setAttribute("aria-live", "polite");
        body.append(
          div("cog-strip", eyebrow, count),
          prompt,
          panel,
          feedback,
          dock,
        );
        let key,
          closed = false;
        onLeave(() => {
          closed = true;
          key = null;
        });
        onGameKey((e) => {
          if (
            closed ||
            !key ||
            e.altKey ||
            e.ctrlKey ||
            e.metaKey ||
            e.repeat ||
            e.isComposing ||
            e.target?.closest?.("input,textarea,select,[contenteditable=true]")
          )
            return false;
          if (
            (e.key === "Enter" || e.key === " ") &&
            e.target?.matches?.("button") &&
            !body.contains(e.target)
          )
            return false;
          return key(e.key) === true;
        });
        const step = (i, max) => (count.textContent = i + " / " + max);
        const note = (message = "", good = null) => {
          feedback.textContent = message;
          feedback.dataset.state = good == null ? "" : good ? "right" : "wrong";
        };
        const keys = (fn) => {
          key = fn;
        };
        const grid = (cols, ...cells) => {
          const grid = div("cog-grid", ...cells);
          grid.style.setProperty("--cols", cols);
          return grid;
        };
        const choiceKeys = (buttons, aliases = []) =>
          keys((k) => {
            const i = aliases.includes(k.toLowerCase())
              ? aliases.indexOf(k.toLowerCase())
              : Number(k) - 1;
            if (!Number.isInteger(i) || !buttons[i]) return false;
            buttons[i].click();
            return true;
          });
        const launch = (label, fn) => {
          const go = btn(
            label,
            () => {
              keys(null);
              dock.replaceChildren();
              note();
              start = now();
              fn();
            },
            "cog-play",
          );
          dock.replaceChildren(go);
          keys((k) => {
            if (k !== "Enter" && k !== " ") return false;
            go.click();
            return true;
          });
        };
        const mark = (b, correct) => {
          b.classList.add(correct ? "cog-right" : "cog-wrong");
          tone(correct ? 668 : 167, 85);
          if (!correct) buzz(22);
        };
        const finish = (hit, summary, total = 1, wait = 600) => {
          keys(null);
          for (const b of body.querySelectorAll("button")) b.disabled = true;
          timers(() => {
            if (!closed) done(hit, summary, total);
          }, wait);
        };
        // Arrow keys move the current roving stop, Enter or Space activates it.
        const navigate = (buttons, cols) => {
          let selected = 0;
          buttons.forEach((button, index) => {
            button.tabIndex = index === 0 ? 0 : -1;
            button.addEventListener("focus", () => {
              buttons[selected].tabIndex = -1;
              selected = index;
              buttons[selected].tabIndex = 0;
            });
          });
          keys((k) => {
            const delta = {
              ArrowUp: -cols,
              ArrowDown: cols,
              ArrowLeft: -1,
              ArrowRight: 1,
            }[k];
            if (!delta) return false;
            const next = (selected + delta + buttons.length) % buttons.length;
            buttons[next].focus();
            return true;
          });
        };
        return {
          count,
          prompt,
          panel,
          feedback,
          dock,
          step,
          note,
          keys,
          grid,
          choiceKeys,
          launch,
          mark,
          finish,
          navigate,
        };
      }

      function numericEntry(prompt, accept, box = body) {
        const readout = node("output", "calc-screen");
        readout.setAttribute("aria-live", "polite");
        let number = "";
        function key(c) {
          if (c === "Enter") {
            if (number) {
              const value = number;
              number = "";
              readout.textContent = "";
              accept(value);
            }
          } else if (c === "Backspace") number = number.slice(0, -1);
          else if (/^\d$/.test(c) && number.length < 9) number += c;
          else return false;
          readout.textContent = number || "·";
          return true;
        }
        const pad = div(
          "calc-grid",
          ...[
            "1",
            "2",
            "3",
            "4",
            "5",
            "6",
            "7",
            "8",
            "9",
            "Backspace",
            "0",
            "Enter",
          ].map((v) => {
            const b = btn(
              v === "Backspace" ? "⌫" : v === "Enter" ? "✓" : v,
              () => key(v),
              v === "Enter" ? "prime" : "",
            );
            b.setAttribute("aria-label", v);
            return b;
          }),
        );
        onGameKey((e) => key(e.key));
        readout.textContent = "·";
        box.append(
          div(
            "calculator",
            typeof prompt === "string" ? cue(prompt) : prompt,
            readout,
            pad,
          ),
        );
      }
      switch (name) {
        case "Number pyramid": {
          const layers = [array(3 + Math.floor(l / 5), () => 1 + rnd(3 + l))];
          while (layers.at(-1).length > 1) {
            const r = layers.at(-1);
            layers.push(r.slice(1).map((v, i) => v + r[i]));
          }
          const tower = div("pyramid");
          let y = 1,
            x = 0;
          const draw = () =>
            tower.replaceChildren(
              ...layers
                .map((r, j) =>
                  div(
                    "pyramid-row",
                    ...r.map((v, i) => {
                      const live = j === y && x === i,
                        pair = j === y - 1 && (i === x || i === x + 1);
                      return node(
                        "b",
                        live ? "ask" : pair ? "pair" : "",
                        live ? "?" : j < y || (j === y && i < x) ? v : "",
                      );
                    }),
                  ),
                )
                .reverse(),
            );
          draw();
          body.append(over("Add the two highlighted neighbours"));
          numericEntry(tower, (value) => {
            const row = layers[y];
            if (+value !== row[x])
              return done(
                false,
                layers[y - 1][x] +
                  " + " +
                  layers[y - 1][x + 1] +
                  " = " +
                  row[x],
              );
            if (++x === row.length) {
              y++;
              x = 0;
            }
            if (y === layers.length)
              return done(true, "Peak reached · " + value);
            draw();
            tone(420 + y * 45, 90);
          });
          break;
        }
        case "Equation builder": {
          const values = shuffle([a, k, b]),
            goal = a * k + b;
          let order = [];
          function draw() {
            const slot = (i) => {
              const c = btn(
                i < order.length ? String(values[order[i]]) : "?",
                () => {
                  order.splice(i, 1);
                  draw();
                },
                "eq-slot",
              );
              c.ondragover = (e) => e.preventDefault();
              c.ondrop = (e) => {
                e.preventDefault();
                const ix = Number(e.dataTransfer.getData("text/plain"));
                if (values[ix] !== undefined) {
                  order = order.filter((x) => x !== ix);
                  order.splice(i, 0, ix);
                  draw();
                }
              };
              return c;
            };
            const tiles = values.map((v, i) => {
              const b = btn(
                String(v),
                () => {
                  order.push(i);
                  draw();
                },
                "eq-tile",
              );
              b.disabled = order.includes(i);
              b.draggable = true;
              b.ondragstart = (e) =>
                e.dataTransfer.setData("text/plain", String(i));
              return b;
            });
            body.replaceChildren(
              over("Tap or drag numbers into the equation"),
              cue("Target " + goal),
              div("eq-row", slot(0), "×", slot(1), "+", slot(2)),
              div("eq-row", ...tiles),
            );
            if (order.length === 3) {
              const [x, y, z] = order.map((i) => values[i]);
              body.append(
                main("Submit equation", () =>
                  done(
                    x * y + z === goal,
                    x * y + z === goal
                      ? "Solved · " + goal
                      : "One way · " + a + " × " + k + " + " + b,
                  ),
                ),
              );
            }
          }
          draw();
          break;
        }
        case "Factor factory": {
          const primes = [2, 3, 5, 7, 11, 13],
            factors = array(2 + Math.floor(l / 4), () =>
              pick(primes.slice(0, 3 + Math.floor(l / 4))),
            );
          let left = factors.reduce((x, y) => x * y),
            picked = [];
          const screen = cue(String(left)),
            chain = div("eq-row");
          body.append(
            over("Divide by a prime until only 1 remains"),
            screen,
            chain,
            div(
              "calc-grid",
              ...primes.map((v) =>
                btn(v, () => {
                  if (left % v)
                    return done(
                      false,
                      left +
                        " is not divisible by " +
                        v +
                        ". Try " +
                        primes.find((x) => left % x === 0) +
                        ".",
                    );
                  left /= v;
                  picked.push(v);
                  chain.textContent = picked.join(" × ");
                  screen.textContent = left;
                  if (left === 1) done(true, picked.join(" × "));
                }),
              ),
            ),
          );
          break;
        }
        case "Logic circuits": {
          const input = [0, 0, 0],
            gates = ["AND", "OR", "XOR"];
          const g = pick(gates),
            h = pick(gates),
            gate = (op, x, y) =>
              op === "AND" ? x & y : op === "OR" ? x | y : x ^ y;
          const solve = () => gate(h, gate(g, input[0], input[1]), input[2]);
          const draw = () => {
            const left = gate(g, input[0], input[1]);
            const board = div(
              "circuit",
              div(
                "switch-bank",
                ...input.map((v, i) =>
                  btn(
                    "ABC"[i] + " · " + v,
                    () => {
                      input[i] ^= 1;
                      draw();
                    },
                    v ? "prime" : "",
                  ),
                ),
              ),
              div(
                "switch-bank",
                title(g + " → " + left),
                title(h + " → " + solve()),
              ),
              div(solve() ? "bulb lit" : "bulb", icon("fire")),
            );
            body.replaceChildren(
              over("Light the bulb"),
              small("(A " + g + " B) " + h + " C"),
              board,
              small(
                "AND needs both. OR needs at least one. XOR needs exactly one.",
              ),
              main("Test circuit", () =>
                done(
                  solve(),
                  "(" +
                    input[0] +
                    " " +
                    g +
                    " " +
                    input[1] +
                    ") " +
                    h +
                    " " +
                    input[2] +
                    " = " +
                    solve(),
                ),
              ),
            );
          };
          draw();
          break;
        }
        case "Geometry lab": {
          const x = 4 + rnd(8 + l),
            y = 2 * k,
            triangle = rnd(2);
          const shape = artwork(
            "250 134",
            '<path fill="#9984ff44" stroke="#bdadff" stroke-width="2" d="M40 108H210V18' +
              (triangle ? "" : "H40") +
              'Z"/><g fill="#fff" font-size="15"><text x="115" y="128">' +
              x +
              '</text><text x="218" y="68">' +
              y +
              "</text></g>",
          );
          shape.classList.add("geo-shape");
          body.append(over("Find the area in square units"));
          numericEntry(shape, (v) =>
            grade(
              +v,
              triangle ? (x * y) / 2 : x * y,
              triangle ? "Base × height ÷ 2" : "Width × height",
            ),
          );
          break;
        }
        case "Probability lab": {
          const red = k,
            blue = 2 + rnd(l + 3),
            size = red + blue;
          const v = Math.round((100 * red * (red - 1)) / (size * (size - 1)));
          body.append(
            over("Two draws · no replacement"),
            div(
              "marbles",
              ...shuffle(array(size, (i) => node("i", i < red ? "coral" : ""))),
            ),
            title(red + " coral · " + blue + " blue"),
          );
          options(
            "Both coral? Nearest %",
            v + "%",
            array(10, (i) => Math.max(0, Math.min(100, v - 5 + i)) + "%"),
            red + "/" + size + " × " + (red - 1) + "/" + (size - 1),
          );
          break;
        }
        case "Fermi estimates": {
          const [q, u, v] = pick([
            ["Heartbeats in 24 hours at " + (60 + k) + " bpm", 60 + k, 1440],
            ["Seconds in " + a + " days", a, 86400],
            ["Steps for " + a + " km at 0.8 m per step", a, 1250],
            ["Pixels in " + k + " HD frames at 1280 × 720", k, 1280 * 720],
            ["Millilitres in " + a + " pools of 2500 m³", a, 2500000000],
          ]);
          const power = Math.round(Math.log10(u * v));
          body.append(over("Nearest power of ten · logarithmic scale"));
          options(
            q,
            "10^" + power,
            [-2, -1, 1, 2].map((d) => "10^" + (power + d)),
            (u * v).toLocaleString(),
          );
          break;
        }
        case "Trading floor": {
          const buy = 10 + a,
            shares = k + 2,
            price = buy + 1 + rnd(b),
            fee = k;
          body.append(
            over("Simulated trades · net gain"),
            div(
              "report-line",
              title("Buy " + shares + " @ " + buy),
              title("Sell @ " + price),
            ),
            small("Total fees " + fee),
          );
          numericEntry("Profit after fees?", (v) =>
            grade(
              +v,
              (price - buy) * shares - fee,
              "(Sell − buy) × shares − fees",
            ),
          );
          break;
        }
        case "Balance the scales": {
          let value = 0;
          const dial = node("input");
          dial.type = "range";
          dial.min = 0;
          dial.max = 2 * a + rnd(5) + 2;
          dial.value = 0;
          dial.setAttribute("aria-label", "Set x");
          const beam = div(
              "scale-beam",
              title(k + "x + " + b),
              title(a * k + b),
            ),
            label = cue("x = 0");
          const update = () => {
            value = +dial.value;
            beam.style.transform =
              "rotate(" + cap((a - value) * 2, -11, 11) + "deg)";
            label.textContent = "x = " + value;
          };
          dial.oninput = update;
          update();
          body.append(
            over("Balance both sides"),
            beam,
            label,
            dial,
            main("Weigh", () =>
              grade(value, a, "Subtract " + b + ", then divide by " + k),
            ),
          );
          break;
        }
        case "Fractions": {
          if (l >= 5) {
            const d = 2 + rnd(l),
              m = 2 + rnd(l >= 9 ? 5 : 2),
              a = 1 + rnd(d - 1),
              b = 1 + rnd(d * m - 1),
              sub = l >= 9 && a * m > b;
            numericEntry(
              a +
                "/" +
                d +
                (sub ? " − " : " + ") +
                b +
                "/" +
                d * m +
                " = ?/" +
                d * m,
              (v) =>
                grade(
                  +v,
                  a * m + (sub ? -b : b),
                  "Scale the first numerator by " + m + " before combining.",
                ),
            );
            break;
          }
          const count = k + 2,
            first = 1 + rnd(count - 1),
            second = 1 + rnd(count - first);
          const strip = (m) =>
            div(
              "slice-bar",
              ...array(count, (i) => node("i", i < m ? "paint" : "")),
            );
          body.append(
            over("How many shaded parts in total?"),
            strip(first),
            strip(second),
          );
          numericEntry(
            first +
              "/" +
              count +
              " + " +
              second +
              "/" +
              count +
              " = ?/" +
              count,
            (v) => grade(+v, first + second, "Keep the denominator"),
          );
          break;
        }
        case "Rapid math": {
          let hits = 0,
            turn = 0,
            x,
            y;
          const display = cue(""),
            clock = title("");
          const next = () => {
            x = 2 + rnd(9 + l);
            y = 2 + rnd(6 + l);
            const z = 1 + rnd(10 + l);
            const mode = rnd(l >= 9 ? 4 : l >= 5 ? 3 : 1);
            const [prompt, value] = [
              [x + " × " + y, x * y],
              [x * y + " ÷ " + y, x],
              [x + " × " + y + " + " + z, x * y + z],
              ["(" + x + " + " + z + ") × " + y, (x + z) * y],
            ][mode];
            display.textContent = prompt;
            display.dataset.answer = String(value);
          };
          next();
          body.append(clock);
          const limit =
            session?.type === "Time attack"
              ? Math.max(
                  1,
                  session.seconds * 1000 - (now() - session.start) - 200,
                )
              : 60000;
          numericEntry(display, (v) => {
            turn++;
            if (+v === Number(display.dataset.answer)) {
              hits++;
              tone(650, 65);
            } else tone(180, 120);
            next();
          });
          timers(
            () => {
              const t = limit - (now() - start);
              clock.textContent =
                hits + " correct · " + Math.ceil(t / 1000) + "s";
              if (t <= 0)
                done(
                  hits,
                  hits + " correct in " + Math.round(limit / 1000) + " seconds",
                  Math.max(1, turn),
                );
            },
            100,
            true,
          );
          break;
        }
        case "Time zones": {
          const hour = a % 24,
            face = div("clock-face", node("i"));
          face.firstChild.style.transform = "rotate(" + hour * 30 + "deg)";
          body.append(over("UTC " + hour + ":00"), face);
          numericEntry("Hour at UTC+" + k + "?", (v) =>
            grade(+v, (hour + k) % 24, "Wrap at 24"),
          );
          break;
        }
        case "Percentages":
          body.append(
            div(
              "slice-bar",
              ...array(20, (i) => node("i", i < k ? "paint" : "")),
            ),
          );
          numericEntry(k * 5 + "% of " + a * 20, (v) =>
            grade(+v, k * a, "Each segment is 5%"),
          );
          break;

        case "Reaction": {
          const u = studio(
            "reaction",
            "Reaction time",
            "Wait for the green signal, then tap.",
          );
          const pad = btn("Ready", () => {}, "reflex-pad");
          let lit = false,
            armed = false;
          const tap = (source) => {
            if (!armed) return;
            armed = false;
            const elapsed = now() - start;
            responseDevice = source;
            if (!lit) start = now();
            done(
              lit,
              lit ? elapsed + " ms · " + source : "Too soon · wait for green",
            );
          };
          pad.onpointerdown = (e) => {
            e.preventDefault();
            tap(e.pointerType || "other");
          };
          pad.onclick = () => tap("keyboard");
          u.panel.append(pad);
          u.launch("Begin", () => {
            u.keys((key) => {
              if (key !== " " && key !== "Enter") return false;
              tap("keyboard");
              return true;
            });
            armed = true;
            pad.textContent = "Wait…";
            pad.classList.add("waiting");
            timers(
              () => {
                if (!armed) return;
                pad.textContent = "Tap!";
                pad.className = "reflex-pad ready";
                lit = true;
                start = now();
              },
              1200 + rnd(3100),
            );
          });
          break;
        }
        case "Sequence":
        case "Spatial recall":
        case "Memory palace":
        case "Auditory recall": {
          const sound = name === "Auditory recall",
            palace = name === "Memory palace",
            spatial = name === "Spatial recall";
          const u = studio(
            "recall",
            name,
            sound
              ? "Repeat the notes in order."
              : spatial
                ? "Remember all the lit tiles, in any order."
                : palace
                  ? "Follow the route through the rooms."
                  : "Repeat the path in order.",
          );
          if (l >= 9)
            u.prompt.textContent = spatial
              ? "Rotate the pattern 180° before tapping."
              : "Reproduce the sequence backwards.";
          const labels = palace
            ? [
                "Hall",
                "Living",
                "Study",
                "Kitchen",
                "Garden",
                "Attic",
                "Library",
                "Office",
                "Patio",
              ]
            : null;
          const count = sound ? 4 : spatial ? 16 : 9,
            cols = sound || spatial ? 4 : 3;
          const pattern = spatial
            ? shuffle(array(count)).slice(0, n)
            : array(n, () => rnd(count));
          const notes = [330, 392, 494, 587];
          let live = false,
            index = 0;
          const pulse = (i, listen = false) => {
            if (sound) tone(notes[i], 270);
            if (!listen) {
              tiles[i].classList.add("recall-flash");
              timers(() => tiles[i].classList.remove("recall-flash"), 300);
            }
          };
          const selectTile = (i) => {
            if (!live) return;
            const ok = spatial
              ? pattern.includes(l >= 9 ? count - 1 - i : i)
              : pattern[l >= 9 ? n - index - 1 : index] === i;
            if (!ok) {
              live = false;
              u.mark(tiles[i], false);
              u.finish(
                index,
                "Sequence · " +
                  pattern.map((i) => (labels ? labels[i] : i + 1)).join(" → "),
                n,
              );
              return;
            }
            if (spatial) {
              tiles[i].disabled = true;
              tiles[i].classList.add("recall-flash");
            } else pulse(i);
            u.step(++index, n);
            if (index === n) {
              live = false;
              u.finish(index, "All " + n + " remembered", n);
            }
          };
          const tiles = array(count, (i) =>
            btn(labels ? labels[i] : i + 1, () => selectTile(i), "recall-tile"),
          );
          u.panel.append(u.grid(cols, ...tiles));
          u.launch(sound ? "Listen" : "Watch", () => {
            const duration = Math.max(420, 760 - l * 26);
            if (spatial)
              for (const ix of pattern) tiles[ix].classList.add("recall-flash");
            else
              pattern.forEach((ix, i) =>
                timers(() => pulse(ix, sound), i * duration),
              );
            timers(
              () => {
                tiles.forEach((t) => t.classList.remove("recall-flash"));
                u.prompt.textContent =
                  l >= 9
                    ? spatial
                      ? "Rotate 180°"
                      : "Reverse order"
                    : "Your turn";
                live = true;
                u.step(0, n);
                if (count < 10) u.choiceKeys(tiles);
                else u.navigate(tiles, cols);
              },
              spatial ? Math.max(950, 2400 - l * 100) : n * duration,
            );
          });
          break;
        }
        case "Working memory": {
          const values = array(n, () => 1 + rnd(8)),
            display = cue("·");
          body.append(
            over("Add each number to the running total"),
            display,
            main("Start", () => {
              start = now();
              body.lastChild.remove();
              const step = cap(1400 - l * 65, 530, 1400);
              values.forEach((v, i) => {
                timers(() => (display.textContent = "+" + v), i * step);
                timers(() => (display.textContent = "·"), (i + 0.8) * step);
              });
              timers(() => {
                body.replaceChildren();
                numericEntry("Total?", (v) =>
                  grade(
                    +v,
                    values.reduce((x, y) => x + y),
                    values.join(" + "),
                  ),
                );
              }, step * n);
            }),
          );
          break;
        }
        case "Divided attention": {
          const u = studio(
            "split",
            "Split focus",
            "Count circles on the left and plus signs on the right.",
          );
          let left = 0,
            right = 0;
          const pairs = array(6 + l, () => [rnd(2), rnd(2)]);
          u.launch("Begin", () => {
            const step = 1050 - 45 * l;
            pairs.forEach(([x, y], i) => {
              timers(() => {
                left += x;
                right += y;
                u.panel.replaceChildren(
                  div("eq-row", cue(x ? "●" : "■"), cue(y ? "+" : "×")),
                );
                u.step(i + 1, pairs.length);
              }, step * i);
              timers(() => u.panel.replaceChildren(), step * (i + 0.85));
            });
            timers(() => {
              body.replaceChildren();
              const target = left + " / " + right;
              options("Circles / plus signs?", target, [
                left + 1 + " / " + right,
                left + " / " + (right + 1),
                Math.abs(left - 1) + " / " + (right + 1),
                right + " / " + left,
              ]);
            }, step * pairs.length);
          });
          break;
        }
        case "Speed reading": {
          const who = pick(["Eli", "Sami", "Nora", "Lena"]),
            where = pick(["Oslo", "Cairo", "Lima", "Paris"]),
            hour = pick(["six", "seven", "eight", "nine"]);
          const line = (
            who +
            " waited until " +
            hour +
            " to take the train to " +
            where +
            " with a bag of oranges and a blue coat."
          ).split(" ");
          const display = cue("Ready?"),
            speed = 170 + 25 * l;
          body.append(
            over(speed + " words per minute"),
            display,
            main("Start reading", () => {
              body.lastChild.remove();
              start = now();
              line.forEach((v, i) =>
                timers(() => (display.textContent = v), (i * 60000) / speed),
              );
              timers(
                () => {
                  body.replaceChildren();
                  const q = pick([
                    ["Which city?", where, ["Lima", "Paris", "Oslo", "Cairo"]],
                    ["What time?", hour, ["six", "seven", "eight", "nine"]],
                    [
                      "Who was travelling?",
                      who,
                      ["Eli", "Sami", "Nora", "Lena"],
                    ],
                  ]);
                  options(...q, line.join(" "));
                },
                (line.length * 60000) / speed,
              );
            }),
          );
          break;
        }
        case "Pattern": {
          const tokens = ["◆", "●", "▲", "■"],
            pattern = shuffle(tokens).slice(0, 2 + rnd(3)),
            len = pattern.length * 2 + rnd(2);
          const visuals = div(
            "eq-row pattern-row",
            ...array(len, (i) => node("b", "", pattern[i % pattern.length])),
            title("?"),
          );
          body.append(
            over("Continue the repeating pattern"),
            visuals,
            div(
              "eq-row",
              ...tokens.map((x) =>
                btn(
                  x,
                  () => grade(x, pattern[len % pattern.length]),
                  "eq-tile",
                ),
              ),
            ),
          );
          break;
        }
        case "Logic": {
          const order = shuffle(["Pearl", "Ruby", "Jade", "Opal"]);
          const clues = shuffle(
            order
              .slice(0, 3)
              .map((name, i) =>
                title(name + " finished before " + order[i + 1] + "."),
              ),
          );
          const ix = rnd(4);
          body.append(
            over("Order the finishers"),
            div("studio-copy", ...clues),
          );
          options(
            "Who was " + ["first", "second", "third", "last"][ix] + "?",
            order[ix],
            order,
            order.join(" → "),
          );
          break;
        }
        case "Estimation": {
          const amount = 15 + 3 * l + rnd(10),
            chip = div("estimate-set", ...array(amount, () => node("i")));
          body.append(
            over("Estimate how many dots you see"),
            main("Reveal", () => {
              body.replaceChildren(chip);
              timers(() => {
                body.replaceChildren();
                numericEntry("How many dots?", (v) =>
                  done(
                    Math.abs(+v - amount) <= Math.ceil(amount * 0.1),
                    "You estimated " + v + " · actual " + amount,
                  ),
                );
              }, 1450);
            }),
          );
          break;
        }
        case "Arithmetic": {
          const op = rnd(3);
          numericEntry(
            op === 0
              ? a + " + " + b
              : op === 1
                ? a + b + " − " + a
                : a + " × " + k,
            (v) => grade(+v, [a + b, b, a * k][op]),
          );
          break;
        }

        case "Target number": {
          // Generate from a legal path so there is always at least one solution.
          const hand = [k, rnd(4 + l) + 1, rnd(8 + l) + 1, rnd(5 + l) + 1];
          const target = (hand[0] + hand[1]) * hand[2] + hand[3];
          const path = [];
          let operation = "+";
          const view = () => {
            const used = new Set(path.map((step) => step.i));
            const value = path.at(-1)?.value || 0;
            const add = (i) => {
              const x = hand[i];
              const v = !path.length
                ? x
                : operation === "+"
                  ? value + x
                  : operation === "−"
                    ? value - x
                    : operation === "×"
                      ? value * x
                      : value / x;
              path.push({ i, value: v, sign: path.length ? operation : "" });
              view();
            };
            body.replaceChildren(
              over("Make " + target + " · Use every tile once"),
              cue(path.length ? String(value) : "Choose a tile"),
              small("Apply one operation at a time, from left to right."),
              row(
                ...hand.map((v, i) => {
                  const key = btn(String(v), () => add(i), "wide");
                  key.disabled =
                    used.has(i) ||
                    (operation === "÷" && !!path.length && value % v !== 0);
                  return key;
                }),
              ),
              row(
                ...["+", "−", "×", "÷"].map((sign) => {
                  const key = btn(
                    sign,
                    () => {
                      operation = sign;
                      view();
                    },
                    operation === sign ? "prime" : "",
                  );
                  key.setAttribute("aria-pressed", String(operation === sign));
                  return key;
                }),
              ),
              small(
                path.map((step) => step.sign + " " + hand[step.i]).join(" "),
              ),
              row(
                btn("Undo", () => {
                  path.pop();
                  view();
                }),
                btn("Show solution", () =>
                  done(
                    false,
                    "(" +
                      hand[0] +
                      " + " +
                      hand[1] +
                      ") × " +
                      hand[2] +
                      " + " +
                      hand[3] +
                      " = " +
                      target,
                  ),
                ),
              ),
            );
            if (path.length === 4) {
              if (value === target) done(true, "Target reached · " + target);
              else body.append(small("Try rearranging your tiles."));
            }
          };
          view();
          break;
        }
        case "Common factors": {
          let x = a * k,
            y = b * k;
          while (y) [x, y] = [y, x % y];
          answer(
            "Greatest common factor of " + a * k + " and " + b * k,
            x,
            "Divide the larger by the smaller and repeat with the remainder until zero.",
            true,
          );
          break;
        }
        case "Remainders": {
          const value = a * b + 1;
          answer(
            "Remainder of " + value + " ÷ " + k,
            value % k,
            "The nearest lower multiple is " + Math.floor(value / k) * k,
            true,
          );
          break;
        }
        case "Percent change": {
          const increase = k * 5,
            base = a * 20;
          answer(
            "From " + base + " to " + (base + a * k) + " · increase in %",
            increase,
            "Divide the difference by the starting value and multiply by 100.",
            true,
          );
          break;
        }
        case "Square sprint": {
          const x = 5 + rnd(5 + 4 * l);
          answer(
            x + "²",
            x * x,
            "Try (" + (x - 1) + " × " + (x + 1) + ") + 1",
            true,
          );
          break;
        }
        case "Pattern lock": {
          const sequence = array(5, (i) => a + b * i + (k * i * (i + 1)) / 2);
          answer(
            sequence.slice(0, 4).join(" · ") + " · ?",
            sequence[4],
            "Each gap grows by " + k + ".",
            true,
          );
          break;
        }
        case "Prime hunt": {
          const pool = [
            3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53, 59, 61, 67,
            71, 73, 79, 83, 89, 97, 101, 103, 107, 109, 113, 127, 131, 137, 139,
            149, 151, 157, 163, 167, 173,
          ];
          const prime = pick(pool.slice(2 * l, 2 * l + 8));
          options(
            "Find the prime number",
            prime,
            [
              9, 15, 21, 25, 27, 33, 35, 39, 45, 49, 51, 55, 57, 63, 65, 77, 81,
              85, 91, 99, 119, 121, 133, 143, 153, 161, 169,
            ].filter((v) => Math.abs(v - prime) < 45),
            "Check divisors through " + Math.floor(Math.sqrt(prime)) + ".",
          );
          break;
        }
        case "Number memory":
        case "Letter span":
        case "Digit sorting": {
          const alpha = name === "Letter span",
            sort = name === "Digit sorting",
            series = alpha ? array(n, () => pick(chars)) : digits.map(String),
            reverse = l >= 8,
            target = sort
              ? reverse
                ? [...series].sort().reverse()
                : [...series].sort()
              : reverse
                ? [...series].reverse()
                : series,
            play = studio(
              "memory",
              sort ? "Sort" : alpha ? "Letters" : "Digits",
              sort
                ? "Remember the digits, then sort them"
                : reverse
                  ? "Recall in reverse"
                  : "Remember the sequence",
            ),
            cells = array(n, () => node("span", "cog-digit")),
            strip = div("cog-digits", ...cells),
            rail = div("cog-fuse", node("i")),
            duration = cap(1800 + 120 * n - l * 78, 1500, 2800);
          play.count.textContent = n + (alpha ? " letters" : " digits");
          play.panel.append(strip, rail);
          play.note(
            sort
              ? reverse
                ? "Largest first. Keep repeated digits."
                : "Smallest first. Keep repeated digits."
              : reverse
                ? "Enter the last symbol first."
                : "Read from left to right.",
          );
          play.launch("Reveal sequence", () => {
            cells.forEach((c, i) => {
              c.textContent = series[i];
              c.classList.add("live");
            });
            rail.firstChild.style.animationDuration = duration + "ms";
            rail.classList.add("running");
            timers(() => {
              strip.style.opacity = 0;
              timers(recall, 240);
            }, duration);
          });
          function recall() {
            const entered = [];
            rail.remove();
            strip.style.opacity = 1;
            play.prompt.textContent = sort
              ? reverse
                ? "Enter in descending order"
                : "Enter in ascending order"
              : reverse
                ? "Reverse the sequence"
                : "Repeat the sequence";
            play.note("Tap or use your keyboard.");
            const pad = alpha
              ? shuffle([
                  ...new Set([...target, ...shuffle(chars).slice(0, 8)]),
                ])
              : Array.from("1234567890");
            const back = btn("Erase", () => edit("Backspace")),
              check = btn("Check", () => edit("Enter"), "cog-play");
            const paint = () => {
              play.step(entered.length, n);
              cells.forEach((c, i) => {
                c.textContent = entered[i] ?? "";
                c.classList.toggle("live", i < entered.length);
                c.classList.toggle("cursor", i === entered.length);
              });
              back.disabled = entered.length === 0;
              check.disabled = entered.length !== n;
            };
            let locked = false;
            function edit(k) {
              if (locked) return false;
              if (k === "Backspace") entered.pop();
              else if (k === "Enter") {
                if (entered.length !== n) return true;
                locked = true;
                const hits = target.filter((v, i) => v === entered[i]).length;
                cells.forEach((c, i) =>
                  c.classList.add(
                    target[i] === entered[i] ? "cog-right" : "cog-wrong",
                  ),
                );
                play.note(
                  hits === n ? "Exact recall" : "Answer   " + target.join(" "),
                  hits === n,
                );
                play.finish(
                  hits,
                  "Sequence · " + target.join(" "),
                  n,
                  hits === n ? 650 : 1550,
                );
                return true;
              } else if (!pad.includes(k.toUpperCase())) return false;
              else if (entered.length < n) {
                entered.push(k.toUpperCase());
                tone(470 + entered.length * 32, 55);
              }
              paint();
              return true;
            }
            const keyboard = play.grid(
              alpha ? 5 : 3,
              ...pad.map((v) => btn(v, () => edit(v))),
            );
            keyboard.classList.add("cog-keypad");
            if (!alpha) keyboard.lastChild.style.gridColumn = 2;
            play.dock.append(keyboard, div("cog-actions", back, check));
            play.keys(edit);
            paint();
          }
          break;
        }
        case "Visual memory":
        case "Change detection": {
          const delta = name === "Change detection",
            size = l < 4 ? 4 : l < 9 ? 5 : 6,
            order = shuffle(array(size * size)),
            source = order.slice(0, n),
            extra = order[n],
            play = studio(
              "memory",
              "Light grid",
              delta ? "Watch for a new light" : "Remember the glowing tiles",
            ),
            chosen = new Set();
          let phase = "ready";
          const cells = array(size * size, (i) => {
            const tile = btn("", () => guess(i), "cog-tile");
            tile.setAttribute(
              "aria-label",
              "Row " +
                (Math.floor(i / size) + 1) +
                ", column " +
                ((i % size) + 1),
            );
            tile.setAttribute("aria-pressed", "false");
            tile.tabIndex = -1;
            return tile;
          });
          const board = play.grid(size, ...cells);
          board.classList.add("cog-tiles");
          play.panel.append(board);
          play.count.textContent = n + " lights";
          const illuminate = (i, lit) => {
            cells[i].classList.toggle("live", lit);
            cells[i].setAttribute("aria-pressed", String(lit));
          };
          function guess(i) {
            if (
              phase !== "recall" ||
              (delta && !cells[i].classList.contains("live"))
            )
              return;
            if (delta) {
              phase = "ended";
              const ok = i === extra;
              play.mark(cells[i], ok);
              cells[extra].classList.add("cog-right");
              play.note(
                ok ? "Found it" : "The new light is highlighted in green.",
                ok,
              );
              play.finish(
                +ok,
                "New light · row " +
                  (Math.floor(extra / size) + 1) +
                  ", column " +
                  ((extra % size) + 1),
                1,
                1100,
              );
              return;
            }
            if (chosen.has(i)) chosen.delete(i);
            else chosen.add(i);
            illuminate(i, chosen.has(i));
            tone(360 + chosen.size * 44, 65);
            play.step(chosen.size, n);
            if (chosen.size === n) {
              phase = "ended";
              const hits = source.filter((x) => chosen.has(x)).length;
              for (const j of chosen)
                cells[j].classList.add(
                  source.includes(j) ? "cog-right" : "cog-wrong",
                );
              for (const j of source)
                if (!chosen.has(j)) cells[j].classList.add("missed");
              play.note(
                hits === n ? "All lights found" : "Dashed tiles were missed.",
                hits === n,
              );
              play.finish(
                hits,
                hits === n
                  ? "Perfect recall"
                  : n -
                      hits +
                      " missed · " +
                      source
                        .filter((j) => !chosen.has(j))
                        .slice(0, 4)
                        .map(
                          (j) =>
                            "R" +
                            (Math.floor(j / size) + 1) +
                            " C" +
                            ((j % size) + 1),
                        )
                        .join(" · "),
                n,
                hits === n ? 650 : 1650,
              );
            }
          }
          play.launch("Light up", () => {
            phase = "study";
            source.forEach((j, i) => timers(() => illuminate(j, true), i * 72));
            timers(
              () => {
                source.forEach((j) => illuminate(j, false));
                timers(() => {
                  phase = "recall";
                  play.navigate(cells, size);
                  if (delta) {
                    for (const j of [...source, extra]) illuminate(j, true);
                    play.prompt.textContent = "Which light is new?";
                  } else {
                    play.prompt.textContent = "Recreate the pattern";
                    play.note("Tap a tile again to undo it.");
                    play.step(0, n);
                  }
                }, 550);
              },
              n * 72 + Math.max(1150, 2200 - l * 85),
            );
          });
          break;
        }
        case "Matching pairs": {
          // Nested layers give every card a front, an engraved reverse and a genuine flip.
          const stamps = [
            [
              "Sun",
              "#ffc778",
              '<circle r="13"/>' +
                array(
                  8,
                  (j) =>
                    '<path transform="rotate(' + j * 45 + ')" d="M0-18V-23"/>',
                ).join(""),
            ],
            [
              "Moon",
              "#d3b5ff",
              '<path d="M5-21A21 21 0 1 0 21 6A17 17 0 0 1 5-21Z"/><path d="M14-18v10M9-13h10"/>',
            ],
            [
              "Gem",
              "#76e3ff",
              '<path d="M-22-5L-12-17H12L22-5 0 19ZM-22-5H22M0 19L-8-5 0-17 8-5Z"/>',
            ],
            [
              "Leaf",
              "#a4ee9b",
              '<path d="M-16 14Q-30-12 18-20Q22 23-16 14ZM-21 21L9-11M-7 6V-5M1-2H10"/>',
            ],
            [
              "Planet",
              "#fd9e9c",
              '<circle r="16"/><ellipse rx="26" ry="7" fill="none" transform="rotate(-30)"/>',
            ],
            [
              "Mountains",
              "#8db9ff",
              '<path d="M-24 16L-7-17 10 16ZM0-5L8-15 23 16H10M-12-6L-7-2-1-6"/>',
            ],
            [
              "Droplet",
              "#68efdd",
              '<path d="M0-22Q-30 10 0 21Q30 10 0-22ZM-7 6L-3 11"/>',
            ],
            [
              "Flower",
              "#ff9cd5",
              array(
                6,
                (j) =>
                  '<ellipse rx="6" ry="11" cy="-11" transform="rotate(' +
                  j * 60 +
                  ')"/>',
              ).join("") + '<circle r="5"/>',
            ],
            [
              "Crown",
              "#ffe799",
              '<path d="M-20-13L-9-3 0-18 9-3 20-13 15 13H-15ZM-13 19H13"/>',
            ],
          ];
          const pool = shuffle(stamps).slice(0, n);
          const pack = shuffle([...pool, ...pool]),
            play = studio("pairs", "Pairs", "Find matching symbols"),
            cols = n === 9 ? 6 : 4;
          let first = -1,
            blocked = false,
            turns = 0,
            hits = 0;
          const cards = pack.map(([label, color, shape], i) => {
            const b = btn("", () => flip(i), "cog-card");
            b.setAttribute("aria-label", "Card " + (i + 1) + ", face down");
            b.style.setProperty("--card-accent", color);
            b.append(
              div(
                "cog-flip",
                div(
                  "cog-back",
                  artwork(
                    "64 64",
                    '<path fill="none" stroke="#cbc8ff" stroke-width="2.5" d="M32 9L49 32 32 55 15 32ZM32 22L39 32 32 42 25 32Z"/>',
                  ),
                ),
                div(
                  "cog-front",
                  artwork(
                    "64 64",
                    '<g transform="translate(32 32)" fill="' +
                      color +
                      '" fill-opacity=".24" stroke="' +
                      color +
                      '" stroke-width="3.1" stroke-linejoin="round" stroke-linecap="round">' +
                      shape +
                      "</g>",
                  ),
                ),
              ),
            );
            return b;
          });
          const pile = play.grid(cols, ...cards);
          pile.classList.add("cog-pile");
          if (cols === 6) pile.classList.add("cog-large-pile");
          play.panel.append(pile);
          play.step(0, n);
          play.note("Take a look under any card.");
          play.navigate(cards, cols);
          function flip(i) {
            const b = cards[i];
            if (blocked || b.classList.contains("up")) return;
            if (first < 0 && !turns) start = now();
            b.classList.add("up");
            b.setAttribute("aria-label", "Card " + (i + 1) + ", " + pack[i][0]);
            tone(310, 65);
            if (first === -1) {
              first = i;
              return;
            }
            const j = first;
            first = -1;
            blocked = true;
            turns++;
            const ok = pack[j] === pack[i];
            timers(
              () => {
                if (ok) {
                  hits++;
                  play.step(hits, n);
                  tone(580, 90);
                  for (const k of [i, j]) {
                    cards[k].classList.add("paired");
                    cards[k].setAttribute(
                      "aria-label",
                      pack[k][0] + ", matched",
                    );
                  }
                } else
                  for (const k of [i, j]) {
                    cards[k].classList.remove("up");
                    cards[k].setAttribute(
                      "aria-label",
                      "Card " + (k + 1) + ", face down",
                    );
                  }
                play.note(
                  turns +
                    (turns === 1 ? " turn" : " turns") +
                    " · " +
                    (n - hits) +
                    " pairs left",
                );
                if (hits === n)
                  play.finish(
                    hits,
                    n + " pairs in " + turns + " turns",
                    Math.min(1000, turns),
                  );
                else blocked = false;
              },
              ok ? 270 : 740,
            );
          }
          break;
        }
        case "Face and name": {
          // All portraits are assembled from the same original set of vector features.
          const skins = ["#f0af84", "#b86c49", "#734734", "#ffd5af", "#d38a65"],
            hair = ["#273043", "#734133", "#351f23", "#ddd5cd", "#ba5134"],
            coats = [
              "#6bcbb1",
              "#ec9759",
              "#9a92ee",
              "#e57f9c",
              "#7dafeb",
              "#c8cf72",
            ],
            cuts = [
              "M23 44Q12 28 29 24Q33 6 51 15Q65 7 74 25Q87 27 76 46L69 32Q50 45 30 32L27 46Z",
              "M23 44Q15 12 45 13Q76 4 77 44L71 38Q64 32 63 23Q56 37 27 36Z",
              "M24 46Q11 20 38 15L34 8L49 14Q68 5 77 25L74 46L66 30L29 31Z",
              "M23 47Q17 10 47 13Q80 8 77 47L71 36Q65 28 50 30Q33 26 29 40Z",
              "M24 42Q13 28 25 21Q20 9 39 14Q49 4 61 14Q85 12 78 41Q65 26 54 34Q31 28 24 42Z",
              "M21 56Q11 12 45 10Q84 8 78 52L68 37L56 25L56 36L33 29L27 43Z",
            ];
          function portrait(person) {
            const [skin, ink, coat, cut, glasses, beard] = person;
            const hairBack =
              cut === 1 || cut === 5
                ? '<path d="M22 44Q19 0 55 11Q80 9 80 48V84H20Z" fill="' +
                  ink +
                  '"/>'
                : "";
            const glassesArt = glasses
              ? '<g fill="none" stroke="#243752" stroke-width="2.5"><circle cx="39" cy="49" r="8"/><circle cx="61" cy="49" r="8"/><path d="M47 48Q50 46 53 48"/></g>'
              : "";
            const stubble = beard
              ? '<path d="M27 54Q33 61 40 61Q50 53 60 61Q70 60 73 54Q69 78 50 78Q32 78 27 54" fill="' +
                ink +
                '"/>'
              : "";
            return artwork(
              "100 100",
              '<rect width="100" height="100" rx="24" fill="' +
                coat +
                '" opacity=".24"/><circle cx="50" cy="49" r="40" fill="' +
                coat +
                '" opacity=".35"/>' +
                hairBack +
                '<path fill="' +
                coat +
                '" d="M11 100Q15 78 49 78Q84 78 89 100Z"/><path fill="' +
                skin +
                '" d="M41 64H59V82Q50 93 41 82Z"/><path fill="#000" opacity=".14" d="M41 65H59V76L41 82Z"/>' +
                '<g fill="' +
                skin +
                '"><circle cx="26" cy="51" r="6"/><circle cx="74" cy="51" r="6"/><rect x="25" y="20" width="50" height="55" rx="' +
                (cut % 2 ? 20 : 24) +
                '"/></g>' +
                '<path fill="' +
                ink +
                '" d="' +
                cuts[cut] +
                '"/><g stroke="#30242a" stroke-width="2.4" stroke-linecap="round" fill="none"><path d="M35 40Q39 38 43 40M57 40Q61 38 65 40"/><path opacity=".38" d="M49 49L47 55H51"/></g>' +
                '<g fill="#27243a"><circle cx="39" cy="48" r="2.4"/><circle cx="61" cy="48" r="2.4"/></g>' +
                glassesArt +
                stubble +
                '<path d="M44 62Q50 68 56 62" fill="none" stroke="' +
                (beard ? "#fff3e5" : "#782b26") +
                '" stroke-width="2.6" stroke-linecap="round"/>',
            );
          }
          const play = studio("faces", "Introductions", "Meet the team"),
            count = Math.min(8, 3 + Math.floor(l / 2)),
            names = shuffle([
              "Omar",
              "Maryam",
              "Sam",
              "Laila",
              "Ali",
              "Salma",
              "Nour",
              "Amir",
              "Hana",
              "Fady",
              "Rana",
              "Ziad",
              "Maya",
              "Tarek",
              "Eve",
              "Leo",
            ]),
            jobs = shuffle([
              "Illustrator",
              "Baker",
              "Editor",
              "Engineer",
              "Pilot",
              "Doctor",
              "Chef",
              "Architect",
              "Tailor",
              "Teacher",
              "Musician",
              "Florist",
            ]),
            cutsOrder = shuffle([0, 1, 2, 3, 4, 5]),
            indices = shuffle(array(count)),
            people = array(count, (i) => {
              const cut = cutsOrder[i % 6];
              return [
                skins[(cut + i) % skins.length],
                pick(hair),
                coats[(cut + Math.floor(i / 6) * 3) % 6],
                cut,
                i % 3 === 2,
                cut === 2 || cut === 3,
              ];
            });
          play.count.textContent = count + " people";
          const deck = play.grid(
            count < 5 ? count : Math.ceil(count / 2),
            ...array(count, (i) =>
              div(
                "cog-portrait",
                portrait(people[i]),
                title(names[i]),
                small(jobs[i]),
              ),
            ),
          );
          deck.classList.add("cog-idcards");
          play.panel.append(deck);
          play.note("Remember each face and name. The jobs are clues.");
          let round = 0,
            points = 0;
          const missed = [];
          function quiz() {
            const id = indices[round];
            play.step(round + 1, count);
            play.prompt.textContent = "Who is this?";
            play.note(
              l <= 4
                ? "Works as " +
                    (/^[AEIOU]/.test(jobs[id]) ? "an " : "a ") +
                    jobs[id].toLowerCase()
                : "",
            );
            play.panel.replaceChildren(div("cog-avatar", portrait(people[id])));
            let locked = false;
            const buttons = shuffle([
              id,
              ...shuffle(indices.filter((j) => j !== id)).slice(0, 3),
            ]).map((i) =>
              btn(names[i], () => {
                if (locked) return;
                locked = true;
                const ok = id === i;
                if (ok) points++;
                else missed.push(names[id]);
                play.mark(
                  buttons.find((b) => b.textContent === names[i]),
                  ok,
                );
                buttons
                  .find((b) => b.textContent === names[id])
                  .classList.add("cog-right");
                play.note(names[id] + " · " + jobs[id], ok);
                if (++round === count)
                  play.finish(
                    points,
                    missed.length
                      ? "Review · " + missed.join(", ")
                      : "Every face remembered",
                    count,
                    950,
                  );
                else timers(quiz, 950);
              }),
            );
            play.dock.replaceChildren(play.grid(2, ...buttons));
            play.choiceKeys(buttons);
          }
          play.launch("Ready for names", quiz);
          break;
        }
        case "Dual n-back": {
          const lag = Math.min(3, Math.ceil(l / 4)),
            list = [],
            length = 8 + lag,
            play = studio(
              "memory",
              lag + "-back",
              "Match the position and tone",
            ),
            lights = array(9, () => div("cog-tile")),
            grid = play.grid(3, ...lights),
            labels = ["Neither", "Position", "Tone", "Both"],
            pitch = [300, 420, 580, 770],
            order = shuffle([1, 2, 3, 0, 0, 1, 2, 0]);
          let score = 0,
            places = 0,
            sounds = 0,
            open = false,
            correct,
            currentTone;
          const voice = () => tone(currentTone, 370, 0, true);
          grid.classList.add("cog-tiles", "cog-nback");
          play.panel.append(grid);
          play.count.textContent = length + " signals";
          play.note(
            "Compare each signal to " +
              lag +
              " step" +
              (lag === 1 ? "" : "s") +
              " ago. Listen for the pitch and watch the lit square.",
          );
          function next() {
            const prev = list.at(-lag);
            correct = prev ? order[list.length - lag] : null;
            const pos = prev
              ? correct & 1
                ? prev[0]
                : (prev[0] + 1 + rnd(8)) % 9
              : rnd(9);
            const sound = prev
              ? correct & 2
                ? prev[1]
                : (prev[1] + 1 + rnd(3)) % 4
              : rnd(4);
            list.push([pos, sound]);
            currentTone = pitch[sound];
            voice();
            lights.forEach((b, i) => b.classList.toggle("live", i === pos));
            grid.setAttribute(
              "aria-label",
              "Row " +
                (Math.floor(pos / 3) + 1) +
                ", column " +
                ((pos % 3) + 1),
            );
            play.step(list.length, length);
            play.prompt.textContent = prev
              ? "What matches " + lag + " back?"
              : "Remember this signal";
            play.note(
              prev ? "Choose the matching parts." : "This is a practice cue.",
            );
            open = true;
            const choices = prev
              ? labels.map((str, i) =>
                  btn(str, () => {
                    if (!open) return;
                    open = false;
                    if (i === correct) score++;
                    if ((i & 1) === (correct & 1)) places++;
                    if ((i & 2) === (correct & 2)) sounds++;
                    play.mark(choices[i], i === correct);
                    choices[correct].classList.add("cog-right");
                    play.note(
                      i === correct ? "Correct" : "Answer · " + labels[correct],
                      i === correct,
                    );
                    timers(() => {
                      if (list.length === length) {
                        play.finish(
                          score,
                          "Position " + places + "/8 · Tone " + sounds + "/8",
                          8,
                          0,
                        );
                        return;
                      }
                      lights[pos].classList.remove("live");
                      timers(next, 260);
                    }, 500);
                  }),
                )
              : [
                  btn(
                    "Next signal",
                    () => {
                      if (!open) return;
                      open = false;
                      lights[pos].classList.remove("live");
                      timers(next, 280);
                    },
                    "cog-play",
                  ),
                ];
            play.dock.replaceChildren(
              play.grid(prev ? 2 : 1, ...choices),
              btn(
                "Replay tone",
                () => {
                  if (open) voice();
                },
                "cog-soft",
              ),
            );
            play.choiceKeys(choices);
          }
          play.launch("Start with audio", next);
          break;
        }
        case "Aim trainer": {
          const play = studio("aim", "Accuracy", "Hit the 12 targets"),
            field = div("cog-range"),
            dot = btn("", () => {}, "cog-bullseye"),
            meter = div("cog-splits", ...array(12, () => node("i"))),
            misses = array(9, () => 0),
            split = [];
          play.count.textContent = "12 targets";
          dot.setAttribute("aria-label", "Target");
          dot.style.setProperty("--target", Math.max(34, 62 - 2 * l) + "px");
          let last = 0,
            hits = 0,
            shots = 0,
            roundActive = false,
            steady;
          play.panel.append(field, meter);
          play.note("Every miss counts. Aim for the center.");
          function place() {
            let x, y;
            do {
              x = 14 + rnd(72);
              y = 14 + rnd(72);
            } while (steady && Math.hypot(x - steady.x, y - steady.y) < 24);
            steady = { x, y };
            dot.style.left = x + "%";
            dot.style.top = y + "%";
            dot.style.setProperty(
              "--drift",
              l > 5 ? Math.min(8, l - 4) + "px" : "0px",
            );
            last = now();
            play.step(hits, 12);
          }
          function shot(hit, x, y) {
            if (!roundActive) return;
            shots = Math.min(1000, shots + 1);
            const spark = div("cog-impact");
            spark.style.left = x + "%";
            spark.style.top = y + "%";
            field.append(spark);
            timers(() => spark.remove(), 320);
            if (!hit) {
              spark.classList.add("off");
              misses[
                cap(Math.floor(y * 0.03), 0, 2) * 3 +
                  cap(Math.floor(x * 0.03), 0, 2)
              ]++;
              tone(146, 60);
              play.note(
                "Miss · " + Math.round((100 * hits) / shots) + "% accuracy",
                false,
              );
              return;
            }
            const elapsed = now() - last;
            split.push(elapsed);
            meter.children[hits].classList.add("hit");
            hits++;
            tone(580 + hits * 18, 55);
            play.note(
              elapsed +
                " ms · " +
                Math.round((100 * hits) / shots) +
                "% accuracy",
              true,
            );
            if (hits < 12) {
              place();
              return;
            }
            roundActive = false;
            play.step(hits, 12);
            dot.remove();
            const average = Math.round((now() - start) / 12);
            const tiles = misses.map((m) => {
              const tag = node("div", "cog-heat", m || "–");
              tag.style.backgroundColor =
                "rgba(255,107,102," +
                (m ? 0.16 + 0.5 * (m / Math.max(...misses)) : 0.06) +
                ")";
              return tag;
            });
            const heat = play.grid(3, ...tiles);
            heat.classList.add("cog-heatmap");
            field.replaceChildren(
              div(
                "cog-review",
                title(shots === 12 ? "No missed targets" : "Misses by area"),
                heat,
                small("Fastest hit · " + Math.min(...split) + " ms"),
              ),
            );
            play.prompt.textContent = average + " ms per target";
            play.note("Accuracy · " + Math.round(1200 / shots) + "%");
            play.finish(
              12,
              average +
                " ms average · " +
                Math.min(...split) +
                " ms fastest · " +
                (shots - 12) +
                " missed",
              shots,
              2200,
            );
          }
          field.addEventListener("pointerdown", (e) => {
            if (e.button !== 0 || !e.isPrimary) return;
            const rect = field.getBoundingClientRect();
            shot(
              dot.contains(e.target),
              (100 * (e.clientX - rect.left)) / rect.width,
              (100 * (e.clientY - rect.top)) / rect.height,
            );
          });
          dot.onclick = (e) => {
            if (!e.detail && e.pointerType !== "touch")
              shot(true, steady.x, steady.y);
          };
          play.launch("Begin", () => {
            roundActive = true;
            field.append(dot);
            place();
          });
          break;
        }
        case "Typing": {
          const play = studio("type", "Typewriter", "Find a steady pace"),
            passage = input("Custom passage", customText),
            lines = shuffle([
              "Take a quiet walk along the river before dawn.",
              "The last train crossed the bridge at midnight.",
              "Past the orchard, the narrow road bends west.",
              "In the corner of the room, a blue light flickered.",
              "A tiny finch landed on the lip of the fountain.",
              "At 8:45, our flight began its climb above the clouds.",
              "Who left the telescope on the wooden deck?",
              "Grandma kept her copper keys in an old jam jar.",
              "A breeze moved across the dunes like silk.",
              "She turned the brass dial until a voice came through.",
            ]);
          passage.maxLength = 900;
          const preview = node("div", "cog-passage");
          let source = customText || lines.slice(0, Math.ceil(l / 4)).join(" ");
          function read() {
            preview.textContent = source;
            play.count.textContent = source.split(/\s+/).length + " words";
          }
          read();
          passage.oninput = () => {
            source = passage.value.trim() || lines[0];
            read();
          };
          play.panel.append(preview, fold("Use my own text", passage));
          play.note("Timing starts on your first character.");
          play.launch("Start typing", () => {
            customText = passage.value.trim();
            const typed = node("textarea", "cog-copy"),
              metrics = div("cog-type-metrics"),
              letters = Array.from(source),
              spans = letters.map((c) => node("span", "", c)),
              finish = btn("Finish", () => paint(true), "cog-play");
            let t0 = null;
            typed.rows = 3;
            typed.maxLength = 900;
            typed.spellcheck = false;
            typed.autocomplete = "off";
            typed.setAttribute("autocorrect", "off");
            typed.setAttribute("autocapitalize", "off");
            typed.setAttribute("aria-label", "Type the passage");
            typed.onpaste = (e) => e.preventDefault();
            typed.ondrop = (e) => e.preventDefault();
            preview.replaceChildren(...spans);
            play.prompt.textContent = "Follow the cursor";
            play.panel.replaceChildren(preview, typed);
            play.dock.append(metrics, finish);
            function paint(ending = false) {
              const keys = Array.from(typed.value);
              if (keys.length && t0 === null) t0 = start = now();
              const weak = new Map();
              let hits = 0;
              spans.forEach((el, i) => {
                const good = keys[i] === letters[i];
                if (good) hits++;
                else if (i < keys.length)
                  weak.set(letters[i], (weak.get(letters[i]) || 0) + 1);
                el.className = good
                  ? "typed"
                  : i < keys.length
                    ? "typo"
                    : i === keys.length
                      ? "cursor"
                      : "";
              });
              const cursor = spans[Math.min(keys.length, spans.length - 1)];
              if (cursor)
                preview.scrollTop =
                  cursor.offsetTop - preview.clientHeight * 0.38;
              const elapsed = t0 === null ? 0 : Math.max(500, now() - t0),
                wpm = elapsed ? Math.round((12000 * hits) / elapsed) : 0,
                size = Math.max(letters.length, keys.length),
                accuracy = keys.length
                  ? Math.round((100 * hits) / keys.length)
                  : 100,
                review = [...weak]
                  .sort((a, b) => b[1] - a[1])
                  .slice(0, 5)
                  .map(([c]) => (c === " " ? "space" : c))
                  .join(" ");
              play.step(keys.length, letters.length);
              finish.disabled = !keys.length;
              metrics.replaceChildren(
                title(wpm + " WPM"),
                title(accuracy + "% accuracy"),
              );
              play.note(review ? "Review · " + review : "");
              if (ending || hits === size) {
                typed.disabled = true;
                play.finish(
                  hits,
                  wpm +
                    " WPM · " +
                    accuracy +
                    "% accuracy" +
                    (review ? " · Review " + review : ""),
                  size,
                  440,
                );
              }
            }
            typed.oninput = (e) => {
              if (!e.isComposing) paint();
            };
            paint();
            typed.focus();
          });
          break;
        }
        case "Stroop": {
          const play = studio("instinct", "Ink test", "Choose the ink color"),
            palette = ["#ff848b", "#82bbff", "#7eeabe", "#ffe182"],
            names = ["Red", "Blue", "Green", "Yellow"],
            count = 8 + Math.floor(l / 3),
            track = div("cog-splits", ...array(count, () => node("i"))),
            word = div("cog-ink"),
            board = div("cog-inkboard", word),
            buttons = names.map((c, i) => {
              const b = btn(c, () => choose(i), "cog-swatch");
              b.style.setProperty("--swatch", palette[i]);
              b.setAttribute("aria-keyshortcuts", String(i + 1));
              return b;
            });
          let at = 0,
            correct = 0,
            streak = 0,
            longest = 0,
            shown,
            ink,
            began,
            responding = false,
            time = 0;
          play.panel.append(board, track);
          word.textContent = "Blue";
          word.style.color = palette[0];
          play.count.textContent = count + " rounds";
          play.note("Here the word is blue, but the ink is red. Choose Red.");
          function next() {
            for (const b of buttons)
              b.classList.remove("cog-right", "cog-wrong");
            play.step(at + 1, count);
            const prev = ink;
            ink = rnd(4);
            shown = rnd(6) ? (ink + 1 + rnd(3)) % 4 : ink;
            if (prev === ink && shown === names.indexOf(word.textContent))
              shown = (shown + 1) % 4;
            word.textContent = names[shown];
            word.style.color = palette[ink];
            word.style.opacity = 1;
            play.note("Tap or press 1–4.");
            began = now();
            responding = true;
          }
          function choose(i) {
            if (!responding) return;
            responding = false;
            const elapsed = now() - began,
              ok = i === ink;
            time += elapsed;
            if (ok) {
              correct++;
              streak++;
              longest = Math.max(longest, streak);
            } else streak = 0;
            play.mark(buttons[i], ok);
            buttons[ink].classList.add("cog-right");
            track.children[at].classList.add(ok ? "hit" : "miss");
            play.note(
              ok
                ? elapsed + " ms · " + streak + " in a row"
                : "Ink · " + names[ink],
              ok,
            );
            if (++at === count)
              play.finish(
                correct,
                Math.round(time / count) +
                  " ms average · " +
                  longest +
                  " best streak",
                count,
                680,
              );
            else
              timers(
                () => {
                  word.style.opacity = 0;
                  timers(next, 100);
                },
                ok ? 185 : 505,
              );
          }
          play.launch("Begin", () => {
            play.dock.replaceChildren(play.grid(2, ...buttons));
            play.choiceKeys(buttons);
            next();
          });
          break;
        }
        case "Visual search":
        case "Distraction filter": {
          const flank = name === "Distraction filter",
            play = studio(
              "search",
              flank ? "Distraction filter" : "Search",
              flank ? "Find the blue left arrow" : "Find the odd one out",
            ),
            size = l < 4 ? 4 : l < 9 ? 5 : 6,
            total = 4 + Math.floor(l / 4),
            odd = [
              "QO",
              "EF",
              "MN",
              "85",
              "bp",
              "RP",
              "BD",
              "UV",
              "63",
              "79",
              "HN",
              "XK",
            ],
            times = [];
          let round = 0,
            hits = 0;
          function next() {
            const pair = pick(odd),
              index = rnd(size * size),
              dir = pick(["←", "↑", "↓", "→"]);
            let open = true;
            play.step(round + 1, total);
            play.prompt.textContent = flank
              ? "Find the blue " + dir
              : "Find " + pair[0];
            play.note("Tap the target or use the arrow keys and Enter.");
            const tiles = array(size * size, (i) => {
              const blue = i === index || rnd(2) === 1,
                label = flank
                  ? i === index
                    ? dir
                    : pick(
                        ["←", "↑", "↓", "→"].filter((x) => !blue || x !== dir),
                      )
                  : i === index
                    ? pair[0]
                    : pair[1],
                b = btn(
                  label,
                  () => {
                    if (!open) return;
                    open = false;
                    const ok = i === index;
                    const elapsed = now() - began;
                    if (ok) {
                      hits++;
                      times.push(elapsed);
                    }
                    play.mark(b, ok);
                    tiles[index].classList.add("cog-right");
                    play.note(
                      ok
                        ? elapsed + " ms"
                        : "Row " +
                            (Math.floor(index / size) + 1) +
                            " · Column " +
                            ((index % size) + 1),
                      ok,
                    );
                    if (++round === total) {
                      const mean = times.length
                        ? Math.round(
                            times.reduce((a, b) => a + b, 0) / times.length,
                          )
                        : 0;
                      play.finish(
                        hits,
                        mean
                          ? mean + " ms per correct find"
                          : "Try scanning one row at a time.",
                        total,
                        920,
                      );
                    } else timers(next, ok ? 390 : 920);
                  },
                  "cog-find",
                );
              if (flank) {
                b.classList.add(blue ? "blue" : "coral");
                b.setAttribute(
                  "aria-label",
                  (blue ? "Blue " : "Coral ") + label,
                );
              }
              return b;
            });
            const board = play.grid(size, ...tiles);
            board.classList.add("cog-searchboard");
            play.panel.replaceChildren(board);
            play.navigate(tiles, size);
            const began = now();
          }
          next();
          break;
        }
        case "Sustained attention":
        case "Parity": {
          const parity = name === "Parity",
            play = studio(
              "instinct",
              "Signal watch",
              parity ? "Tap only on even numbers" : "Tap only when 7 appears",
            ),
            duration = Math.max(465, 1080 - l * 48),
            rounds = 20,
            pattern = shuffle(array(rounds, (i) => i < (parity ? 10 : 5))),
            display = node("span", "cog-signal", "–"),
            halo = div("cog-halo", display),
            track = div("cog-splits", ...array(rounds, () => node("i"))),
            key = btn("Tap · Space", respond, "cog-play cog-tap");
          let i = 0,
            score = 0,
            hits = 0,
            misses = 0,
            accidents = 0,
            waiting = false;
          play.panel.append(halo, track);
          play.note("Tap or press Space. Let every other number pass.");
          play.count.textContent = rounds + " signals";
          function respond() {
            if (!waiting) return;
            waiting = false;
            halo.classList.add(pattern[i] ? "registered" : "fault");
            if (pattern[i]) {
              hits++;
              score++;
              tone(630, 70);
            } else {
              accidents++;
              buzz(20);
            }
          }
          function next() {
            if (i === rounds) {
              play.finish(
                score,
                hits +
                  " hits · " +
                  misses +
                  " missed · " +
                  accidents +
                  " false alarms",
                rounds,
                250,
              );
              return;
            }
            waiting = true;
            play.step(i + 1, rounds);
            halo.classList.remove("registered", "fault");
            display.textContent = parity
              ? 2 * rnd(5) + Number(!pattern[i])
              : pattern[i]
                ? 7
                : pick("012345689");
            display.style.opacity = 1;
            timers(() => (display.style.opacity = 0), duration - 150);
            timers(() => {
              if (waiting) {
                if (pattern[i]) misses++;
                else score++;
              }
              track.children[i].classList.add(
                waiting !== pattern[i] ? "hit" : "miss",
              );
              waiting = false;
              i++;
              next();
            }, duration);
          }
          play.launch("Start", () => {
            play.dock.replaceChildren(key);
            play.keys((k) => {
              if (k !== " ") return false;
              respond();
              return true;
            });
            next();
          });
          break;
        }

        case "Sudoku": {
          const block = l < 4 ? 2 : 3,
            size = block * block,
            count = size * size;
          const units = () =>
            shuffle(array(block)).flatMap((g) =>
              shuffle(array(block, (i) => g * block + i)),
            );
          const rs = units(),
            cs = units(),
            vals = shuffle(array(size, (i) => i + 1));
          const rowOf = (i) => Math.floor(i / size),
            colOf = (i) => i % size;
          const box = (i) =>
            Math.floor(rowOf(i) / block) * block + Math.floor(colOf(i) / block);
          const peers = array(count, (i) =>
            array(count).filter(
              (j) =>
                i !== j &&
                (rowOf(i) === rowOf(j) ||
                  colOf(i) === colOf(j) ||
                  box(i) === box(j)),
            ),
          );
          const answerKey = array(
            count,
            (i) =>
              vals[
                (rs[rowOf(i)] * block +
                  Math.floor(rs[rowOf(i)] / block) +
                  cs[colOf(i)]) %
                  size
              ],
          );
          let grid = answerKey.slice(),
            notes = array(count, () => 0),
            chosen,
            pencil = false,
            hints = 0;
          const undo = [],
            editable = new Set();
          const candidates = (i) =>
            vals.filter((x) => !peers[i].some((j) => grid[j] === x));
          // Each removed clue can be recovered as a naked single in reverse order.
          for (const i of shuffle(array(count))) {
            if (editable.size >= Math.min(Math.floor(count * 0.62), 5 + l * 4))
              break;
            grid[i] = 0;
            if (candidates(i).length === 1) editable.add(i);
            else grid[i] = answerKey[i];
          }
          const ui = tableSurface(
            body,
            "sudoku",
            "Fill each row, column and box once.",
          );
          const board = div("sq-board sq-sudoku"),
            keys = div("sq-digits");
          board.style.setProperty("--n", size);
          keys.style.setProperty("--n", size);
          const cells = array(count, (i) => {
            const cell = btn("", () => selectCell(i));
            if (colOf(i) % block === block - 1 && colOf(i) !== size - 1)
              cell.classList.add("sq-east");
            if (rowOf(i) % block === block - 1 && rowOf(i) !== size - 1)
              cell.classList.add("sq-south");
            if (!editable.has(i)) cell.classList.add("sq-given");
            return cell;
          });
          board.append(...cells);
          const digits = array(size, (i) => btn(i + 1, () => write(i + 1)));
          keys.append(...digits);
          const pen = btn("Pencil", () => {
            pencil = !pencil;
            render();
          });
          const back = btn("Undo", () => {
            if (!undo.length) return;
            [grid, notes, chosen] = undo.pop();
            render();
          });
          const hint = btn("Hint", () => {
            const wrong = [...editable].find(
              (j) => grid[j] && grid[j] !== answerKey[j],
            );
            const next =
              wrong ??
              [...editable].find((j) => !grid[j] && candidates(j).length === 1);
            if (next === undefined) return;
            hints++;
            selectCell(next);
            ui.tell(
              wrong !== undefined
                ? "Check the highlighted digit."
                : "Only " +
                    answerKey[next] +
                    " fits. Its row, column and box rule out the rest.",
            );
          });
          function selectCell(i) {
            chosen = i;
            ui.tell(
              editable.has(i)
                ? pencil
                  ? "Tap digits to mark possibilities."
                  : "Choose a digit below."
                : "This digit is a clue.",
            );
            render();
          }
          function write(n) {
            if (!editable.has(chosen)) {
              ui.tell("Choose an empty or blue cell.");
              return;
            }
            if (n && pencil && grid[chosen]) {
              ui.tell("Erase this digit to add pencil marks.");
              return;
            }
            if (!pencil && grid[chosen] === n && notes[chosen] === 0) return;
            undo.push([grid.slice(), notes.slice(), chosen]);
            if (undo.length > 120) undo.shift();
            if (n && pencil) notes[chosen] ^= 1 << n;
            else {
              grid[chosen] = n;
              notes[chosen] = 0;
              if (n) for (const j of peers[chosen]) notes[j] &= ~(1 << n);
            }
            ui.tell(
              grid[chosen] &&
                peers[chosen].some((j) => grid[j] === grid[chosen])
                ? "That digit repeats in the highlighted group."
                : pencil
                  ? "Pencil marks on"
                  : "Fill each row, column and box once.",
            );
            render();
            if (grid.every((v, i) => v === answerKey[i]))
              done(1, "Grid complete · " + hints + " hints");
          }
          function render() {
            pen.setAttribute("aria-pressed", String(pencil));
            back.disabled = !undo.length;
            ui.metric(grid.filter(Boolean).length + " / " + count);
            cells.forEach((cell, i) => {
              cell.classList.toggle("sq-selected", i === chosen);
              cell.classList.toggle("sq-peer", peers[chosen].includes(i));
              cell.classList.toggle(
                "sq-same",
                !!grid[i] && grid[i] === grid[chosen],
              );
              cell.classList.toggle(
                "sq-conflict",
                !!grid[i] && peers[i].some((j) => grid[j] === grid[i]),
              );
              const marks = array(size, (j) =>
                notes[i] & (1 << (j + 1)) ? j + 1 : "",
              );
              if (grid[i] || !notes[i]) cell.textContent = grid[i] || "";
              else {
                const layer = div(
                  "sq-marks",
                  ...marks.map((n) => node("span", "", n)),
                );
                layer.style.setProperty("--cols", block);
                cell.replaceChildren(layer);
              }
              cell.setAttribute(
                "aria-label",
                positionOf(i, size) +
                  ", " +
                  (grid[i] ||
                    (notes[i] ? "notes " + marks.join(" ") : "empty")) +
                  (!editable.has(i) ? ", clue" : ""),
              );
              cell.tabIndex = i === chosen ? 0 : -1;
            });
            digits.forEach((key, i) =>
              key.classList.toggle(
                "sq-used",
                grid.filter((v) => v === i + 1).length === size,
              ),
            );
          }
          body.append(
            board,
            keys,
            row(
              pen,
              btn("Erase", () => write(0)),
              back,
              hint,
            ),
          );
          chosen = grid.indexOf(0);
          render();
          onGameKey((e) => {
            const next = adjacentSquare(chosen, size, e.key);
            if (next !== undefined) {
              selectCell(next);
              cells[next].focus();
            } else if (["Backspace", "Delete"].includes(e.key)) write(0);
            else if (/^\d$/.test(e.key) && Number(e.key) <= size)
              write(Number(e.key));
            else if (e.key.toLowerCase() === "p" && !e.repeat) pen.click();
            else return false;
            return true;
          });
          break;
        }
        case "Nonogram": {
          const size = l < 5 ? 5 : l < 9 ? 7 : 9,
            total = size * size;
          const ui = tableSurface(
            body,
            "nonogram",
            "Match the runs in every row and column.",
          );
          const puzzle = array(total, () => Number(rnd(10) < 5));
          if (!puzzle.some(Boolean)) puzzle[rnd(total)] = 1;
          const clue = (a, col, index) =>
            array(size, (j) =>
              a[col ? j * size + index : index * size + j] === 1 ? 1 : 0,
            )
              .join("")
              .split("0")
              .filter(Boolean)
              .map((x) => x.length)
              .join(" ") || "0";
          const goal = array(2 * size, (i) => clue(puzzle, i < size, i % size));
          const labels = goal.map((c, i) =>
            node(
              "span",
              i < size ? "sq-col" : "sq-row",
              i < size ? c.replaceAll(" ", "\n") : c,
            ),
          );
          const board = div("sq-board sq-nono");
          board.style.setProperty("--n", size);
          let state = array(total, () => 0),
            mode = 1,
            paint,
            history = [];
          const cells = array(total, (i) => {
            const b = btn("", (e) => {
              if (e.detail === 0) one(i, mode);
            });
            b.oncontextmenu = (e) => e.preventDefault();
            b.onpointerdown = (e) => {
              if (!e.isPrimary || e.button === 1) return;
              e.preventDefault();
              b.setPointerCapture(e.pointerId);
              one(i, e.button === 2 ? -1 : mode);
            };
            b.onpointermove = (e) => {
              if (!b.hasPointerCapture(e.pointerId) || paint === undefined)
                return;
              const j = cells.indexOf(
                document.elementFromPoint(e.clientX, e.clientY),
              );
              if (j >= 0 && state[j] !== paint) {
                state[j] = paint;
                render();
              }
            };
            b.onlostpointercapture = () => {
              paint = undefined;
            };
            return b;
          });
          board.append(div(""), ...labels.slice(0, size));
          for (let i = 0; i < size; i++)
            board.append(
              labels[i + size],
              ...cells.slice(i * size, (i + 1) * size),
            );
          const buttons = ["Fill", "Cross"].map((s, i) =>
            btn(s, () => {
              mode = i ? -1 : 1;
              render();
            }),
          );
          const undo = btn("Undo", () => {
            if (history.length) {
              state = history.pop();
              render();
            }
          });
          function one(i, v) {
            history.push(state.slice());
            if (history.length > 120) history.shift();
            paint = state[i] === v ? 0 : v;
            state[i] = paint;
            render();
          }
          function render() {
            buttons.forEach((b, i) =>
              b.setAttribute("aria-pressed", String(mode === (i ? -1 : 1))),
            );
            cells.forEach((b, i) => {
              b.dataset.mark = state[i];
              b.textContent = state[i] === -1 ? "×" : "";
              b.setAttribute(
                "aria-label",
                positionOf(i, size) +
                  ", " +
                  (state[i] === 1
                    ? "filled"
                    : state[i]
                      ? "crossed"
                      : "unknown"),
              );
            });
            let count = 0;
            labels.forEach((v, i) => {
              const matched = clue(state, i < size, i % size) === goal[i];
              if (matched) count++;
              v.classList.toggle("sq-matched", matched);
            });
            ui.metric(count + " / " + size * 2 + " lines");
            undo.disabled = !history.length;
            if (count === size * 2) done(1, "All runs match");
          }
          // Accept every arrangement that satisfies the clues, even when it differs from the seed.
          body.append(
            board,
            row(...buttons, undo),
            small(
              "Drag to paint. Cross out empty spaces. Leave a gap between runs.",
            ),
          );
          render();
          break;
        }
        case "Deduction": {
          const ui = tableSurface(
            body,
            "logic",
            "Put the runners in finishing order.",
          );
          const runners = shuffle([
            "Jade",
            "Kai",
            "Luna",
            "Sam",
            "Alex",
            "Leo",
            "Aya",
          ]).slice(0, Math.min(7, 4 + Math.floor(l / 4)));
          const cards = shuffle(runners);
          if (cards.join() === runners.join()) cards.reverse();
          const hints = shuffle(
            runners
              .slice(1)
              .map((v, i) =>
                rnd(2)
                  ? v + " finished after " + runners[i]
                  : runners[i] + " finished before " + v,
              ),
          );
          const clues = div("sq-clues"),
            slots = div("sq-rank");
          let active = -1;
          function swap(i, j) {
            [cards[i], cards[j]] = [cards[j], cards[i]];
            active = -1;
            render();
          }
          function render() {
            const rows = cards.map((v, i) => {
              const change = btn(v, () => {
                if (active < 0) {
                  active = i;
                  render();
                } else swap(active, i);
              });
              change.setAttribute("aria-pressed", String(active === i));
              const up = btn("↑", () => swap(i, i - 1)),
                down = btn("↓", () => swap(i, i + 1));
              up.disabled = i === 0;
              down.disabled = i === cards.length - 1;
              up.setAttribute("aria-label", "Move " + v + " earlier");
              down.setAttribute("aria-label", "Move " + v + " later");
              return div("sq-rank-row", over(i + 1), change, up, down);
            });
            slots.replaceChildren(...rows);
            let correct = 0;
            clues.replaceChildren(
              ...hints.map((h) => {
                const words = h.split(" "),
                  before = words[2] === "before";
                const complete =
                  cards.indexOf(words[0]) < cards.indexOf(words[3]) === before;
                if (complete) correct++;
                return div(
                  "sq-clue" + (complete ? " sq-ok" : ""),
                  node("span", "", complete ? "✓" : "•"),
                  h,
                );
              }),
            );
            ui.metric(correct + " / " + hints.length + " clues");
            if (correct === hints.length)
              done(1, "Every clue fits · " + cards.join(" → "));
          }
          body.append(
            div("sq-logic-grid", clues, slots),
            small("Tap two names to swap their positions, or use the arrows."),
          );
          render();
          break;
        }
        case "Sequences": {
          const ui = tableSurface(
            body,
            "sequence",
            "Choose the missing number.",
          );
          const base = 2 + rnd(11),
            step = 2 + rnd(8),
            rise = 1 + rnd(4),
            kind = l < 3 ? 0 : rnd(l < 7 ? 3 : 4);
          const terms = array(
            6,
            (i) =>
              [
                base + step * i,
                base + step * i + (rise * i * (i - 1)) / 2,
                base * 2 ** i,
                base + Math.ceil(i / 2) * step - Math.floor(i / 2) * rise,
              ][kind],
          );
          const gap = l > 6 ? 2 + rnd(4) : 5;
          const info = [
            "Add " + step + " each time.",
            "Each gap grows by " + rise + ".",
            "Double the previous number.",
            "Alternate adding " + step + " and subtracting " + rise + ".",
          ][kind];
          const strip = div(
            "sq-sequence",
            ...terms.map((v, i) =>
              div(
                "sq-term" + (i === gap ? " sq-question" : ""),
                title(i === gap ? "?" : v),
                over(i + 1),
              ),
            ),
          );
          const pad = div("sq-choice");
          const answer = terms[gap];
          const choices = shuffle([
            answer,
            ...shuffle(
              [...new Set([1, -1, step, -step, 2, -2])].map((d) => d + answer),
            ).slice(0, 3),
          ]);
          let attempts = 0;
          for (const c of choices) {
            const b = btn(c, () => {
              attempts++;
              if (c === answer) done(1, info, attempts);
              else {
                b.disabled = true;
                ui.tell("Check the gaps between neighboring numbers.");
                buzz();
              }
            });
            pad.append(b);
          }
          body.append(strip, pad, fold("Show pattern hint", small(info)));
          break;
        }

        case "Mental rotation": {
          const steps = pick(l < 5 ? [1, -1] : [1, -1, 2]),
            target = (steps + 4) % 4;
          const ui = tableSurface(
            body,
            "rotate",
            "Which view matches the turn?",
          );
          const view = vectorBoard("sq-object", "Reference sculpture");
          // A multicolored L with a raised tip makes all four quarter turns distinct.
          const pieces = [
            [0, 0, 0, 0],
            [1, 0, 0, 0],
            [2, 0, 0, 1],
            [0, 0, 1, 0],
            [0, -1, 1, 2],
          ];
          if (l >= 4) pieces.push([2, 0, 1, 1], [0, -2, 1, 2]);
          if (l >= 8) pieces.push([0, 0, 2, 0], [1, 0, 2, 1], [1, -1, 2, 1]);
          const palette = shuffle([
            "#7cddfc",
            "#f8b977",
            "#cd9dfc",
            "#70e0bc",
          ]).slice(0, 3);
          const yaw = -0.58,
            pitch = -0.58,
            offset = rnd(4);
          const quarter = Math.PI / 2;
          const render = (to, turn) =>
            drawBlocks(
              to,
              pieces,
              palette,
              yaw + quarter * (offset + turn),
              pitch,
            );
          render(view, 0);
          const choices = div("sq-rotation-choices"),
            result = div("sq-reveal");
          const direction =
            steps === 2
              ? "Half turn"
              : steps === 1
                ? "Clockwise"
                : "Counterclockwise";
          const sign = div(
            "sq-compass",
            node("span", "", steps === -1 ? "↶" : "↷"),
            title(Math.abs(steps * 90) + "°"),
            small(direction),
          );
          let submitted = false;
          const letters = "ABCD";
          const order = shuffle(array(4));
          const buttons = order.map((rotation, i) => {
            const board = vectorBoard("", "View " + letters[i]);
            render(board, rotation);
            const b = btn("", () => {
              if (submitted) return;
              submitted = true;
              const correct = rotation === target;
              const label = letters[order.indexOf(target)];
              buttons.forEach((q, j) => {
                q.classList.toggle("sq-right", order[j] === target);
                q.classList.toggle("sq-wrong", j === i && !correct);
                q.disabled = true;
              });
              ui.tell(
                (correct ? "Correct. " : "Look for view " + label + ". ") +
                  "Trace the raised tip as it turns.",
              );
              const replay = btn("Replay turn", animate);
              const cont = main("Finish", () =>
                done(
                  +correct,
                  "View " + label + " · " + direction + " from above",
                ),
              );
              result.append(row(replay, cont));
              animate();
              function animate() {
                const time = now();
                replay.disabled = true;
                const duration = matchMedia("(prefers-reduced-motion: reduce)")
                  .matches
                  ? 0
                  : 1050;
                function frame() {
                  const f = duration ? cap((now() - time) / duration, 0, 1) : 1;
                  // Looking from above, +x rotates towards +z on a clockwise turn.
                  render(view, steps * (f * f * (3 - 2 * f)));
                  if (f < 1) timers(frame, 22);
                  else replay.disabled = false;
                }
                frame();
              }
            });
            b.append(over(letters[i]), board);
            b.setAttribute("aria-label", "Choose view " + letters[i]);
            return b;
          });
          choices.append(...buttons);
          ui.metric("Top view turn");
          body.append(div("sq-object-row", view, sign), choices, result);
          break;
        }
        case "Maze": {
          const size = 9 + 2 * Math.min(16, Math.floor(l * 1.4)),
            total = size ** 2;
          const ui = tableSurface(
            body,
            "maze",
            l >= 3
              ? "Collect the gems and reach the beacon. Each hint costs three steps."
              : "Reach the beacon within the step budget. Hints cost three steps.",
          );
          const board = div("sq-board sq-maze");
          board.style.setProperty("--n", size);
          const open = new Set([0]),
            stack = [0];
          const neighbors = (i) =>
            ["ArrowRight", "ArrowLeft", "ArrowUp", "ArrowDown"]
              .map((k) => adjacentSquare(i, size, k))
              .filter((j) => j !== undefined);
          // Carve an acyclic maze on even intersections. Put the exit at its furthest leaf.
          while (stack.length) {
            const p = stack.at(-1);
            const options = neighbors(p)
              .map((i) => 2 * i - p)
              .filter(
                (j) =>
                  j >= 0 &&
                  j < total &&
                  (Math.abs(j - p) > 2 ||
                    Math.floor(p / size) === Math.floor(j / size)) &&
                  !open.has(j),
              );
            if (!options.length) {
              stack.pop();
              continue;
            }
            const next = pick(options);
            open.add((p + next) / 2);
            open.add(next);
            stack.push(next);
          }
          const paths = (source) => {
            const queue = [source],
              dist = array(total, () => -1);
            dist[source] = 0;
            for (const i of queue) {
              for (const n of neighbors(i))
                if (open.has(n) && dist[n] < 0) {
                  queue.push(n);
                  dist[n] = dist[i] + 1;
                }
            }
            return dist;
          };
          const reach = paths(0),
            end = reach.indexOf(Math.max(...reach)),
            cost = paths(end);
          const tiles = array(total, (i) =>
            div(open.has(i) ? "sq-tunnel" : "sq-rock"),
          );
          const keys = new Set();
          const routeToExit = [0];
          while (routeToExit.at(-1) !== end) {
            const at = routeToExit.at(-1);
            routeToExit.push(
              neighbors(at).find((j) => cost[j] === cost[at] - 1),
            );
          }
          const keyCount = Math.floor(l / 3);
          for (let k = 1; k <= keyCount; k++) {
            const at = routeToExit[Math.floor((k * cost[0]) / (keyCount + 1))];
            keys.add(at);
            tiles[at].classList.add("sq-key");
          }
          const budget = Math.ceil(cost[0] * (2.2 - l * 0.075));
          const avatar = div("sq-avatar");
          tiles[end].append(node("span", "sq-beacon", "✦"));
          board.tabIndex = 0;
          board.setAttribute("role", "application");
          board.setAttribute(
            "aria-label",
            "Maze. Arrow keys move. Reach the amber star.",
          );
          board.append(...tiles, avatar);
          let p = 0,
            steps = 0,
            hints = 0,
            partial = l >= 8;
          const route = [0],
            trail = new Set([0]);
          const shade = btn("Limited light", () => {
            partial = !partial;
            render();
          });
          const hint = btn("Next move", () => {
            const next = neighbors(p).find((i) => cost[i] === cost[p] - 1);
            if (
              next !== undefined &&
              !tiles[next].classList.contains("sq-lit")
            ) {
              tiles[next].classList.add("sq-lit");
              hints++;
            }
          });
          function render() {
            avatar.style.transform =
              "translate(" +
              (p % size) * 100 +
              "%," +
              Math.floor(p / size) * 100 +
              "%)";
            ui.metric(
              steps +
                " / " +
                budget +
                " steps" +
                (keyCount
                  ? " · " + (keyCount - keys.size) + " / " + keyCount + " gems"
                  : ""),
            );
            shade.setAttribute("aria-pressed", String(partial));
            for (let i = 0; i < total; i++) {
              const d = Math.hypot(
                (i % size) - (p % size),
                Math.floor(i / size) - Math.floor(p / size),
              );
              tiles[i].classList.toggle("sq-trace", trail.has(i));
              tiles[i].classList.toggle(
                "sq-dim",
                partial && d > 3.6 && i !== end,
              );
              tiles[i].classList.remove("sq-lit");
            }
          }
          function move(next) {
            if (!open.has(next) || !neighbors(p).includes(next)) return;
            steps++;
            if (next === route.at(-2)) {
              trail.delete(route.pop());
            } else {
              route.push(next);
              trail.add(next);
            }
            p = next;
            if (keys.delete(p)) {
              tiles[p].classList.remove("sq-key");
              tone(760, 100);
            }
            render();
            if (p === end && !keys.size)
              done(
                Math.min(100, Math.round((100 * budget) / (steps + hints * 3))),
                steps +
                  " steps · Shortest path " +
                  cost[0] +
                  " · " +
                  hints +
                  " hints · " +
                  keyCount +
                  " gems",
                100,
              );
          }
          const steer = (key) => move(adjacentSquare(p, size, key));
          onGameKey((e) => {
            if (e.key.startsWith("Arrow")) {
              steer(e.key);
              return true;
            }
          });
          let point = null;
          board.onpointerdown = (e) => {
            if (!e.isPrimary || e.button !== 0) return;
            board.focus({ preventScroll: true });
            board.setPointerCapture(e.pointerId);
            point = [e.clientX, e.clientY, false];
          };
          board.onpointermove = (e) => {
            if (!point || !board.hasPointerCapture(e.pointerId)) return;
            const x = e.clientX - point[0],
              y = e.clientY - point[1],
              step = Math.max(14, (board.clientWidth / size) * 0.73);
            if (Math.max(Math.abs(x), Math.abs(y)) < step) return;
            steer(
              Math.abs(x) > Math.abs(y)
                ? x > 0
                  ? "ArrowRight"
                  : "ArrowLeft"
                : y > 0
                  ? "ArrowDown"
                  : "ArrowUp",
            );
            point = [e.clientX, e.clientY, true];
          };
          board.onpointerup = (e) => {
            if (!point || !board.hasPointerCapture(e.pointerId)) return;
            if (!point[2]) {
              const rect = board.getBoundingClientRect();
              const x =
                ((e.clientX - rect.left) / rect.width) * size -
                (p % size) -
                0.5;
              const y =
                ((e.clientY - rect.top) / rect.height) * size -
                Math.floor(p / size) -
                0.5;
              if (Math.max(Math.abs(x), Math.abs(y)) > 0.42)
                steer(
                  Math.abs(x) > Math.abs(y)
                    ? x > 0
                      ? "ArrowRight"
                      : "ArrowLeft"
                    : y > 0
                      ? "ArrowDown"
                      : "ArrowUp",
                );
            }
            point = null;
          };
          const arrows = ["Left", "Up", "Down", "Right"].map((v, i) => {
            const b = btn("←↑↓→"[i], () => steer("Arrow" + v));
            b.setAttribute("aria-label", "Move " + v.toLowerCase());
            return b;
          });
          body.append(
            board,
            div("sq-arrows", ...arrows),
            row(shade, hint),
            small("Swipe, tap toward a corridor or use the arrow keys."),
          );
          render();
          break;
        }

        case "Tangrams": {
          const ui = tableSurface(
            body,
            "tangram",
            "Fit the seven pieces inside the silhouette.",
          );
          const colors = [
            "#67c9eb",
            "#8d94f3",
            "#f29c74",
            "#eef2a8",
            "#66dbaa",
            "#d990e1",
            "#f6c36e",
          ];
          const names = [
            "Large triangle",
            "Large triangle",
            "Medium triangle",
            "Small triangle",
            "Small triangle",
            "Square",
            "Parallelogram",
          ];
          const variant = l === 1 ? 0 : 1 + rnd(3);
          const tangram = [
            [
              [0, 0],
              [0, 4],
              [2, 2],
            ],
            [
              [
                [0, 0],
                [4, 0],
                [2, 2],
              ],
              [
                [0, 4],
                [4, 4],
                [2, 6],
              ],
              [
                [0, 0],
                [0, 4],
                [-2, 2],
              ],
              [
                [4, 0],
                [4, 4],
                [6, 2],
              ],
            ][variant],
            [
              [4, 4],
              [2, 4],
              [4, 2],
            ],
            [
              [4, 0],
              [3, 1],
              [4, 2],
            ],
            [
              [1, 3],
              [2, 2],
              [3, 3],
            ],
            [
              [2, 2],
              [3, 1],
              [4, 2],
              [3, 3],
            ],
            [
              [0, 4],
              [1, 3],
              [3, 3],
              [2, 4],
            ],
          ];
          const center = (poly) =>
            [0, 1].map(
              (k) => poly.reduce((sum, p) => sum + p[k], 0) / poly.length,
            );
          const centerX = [2, 2, 1, 3][variant],
            centerY = variant === 1 ? 3 : 2;
          const scale = variant ? 47 : 61;
          const targets = tangram.map((poly) => {
            const shape = poly.map(([x, y]) => [
              220 + (x - centerX) * scale,
              160 + (y - centerY) * scale,
            ]);
            return { shape, center: center(shape), placed: false };
          });
          const board = vectorBoard(
            "sq-tangram",
            "Tangram silhouette and seven pieces",
            "0 0 440 560",
          );
          board.setAttribute("role", "group");
          const guide = vector("g", {}),
            layer = vector("g", {});
          board.append(guide, layer);
          for (const target of targets) {
            const outline = vector("polygon", {
              points: pointString(target.shape),
            });
            target.outline = outline;
            guide.append(outline);
          }
          const tray = [
            [88, 372],
            [352, 372],
            [89, 493],
            [187, 493],
            [262, 493],
            [358, 493],
            [220, 378],
          ];
          const pieces = targets.map((v, i) => {
            const g = vector("g", {
              role: "button",
              "aria-label": "Select " + names[i] + " " + (i + 1),
              tabindex: 0,
            });
            const p = {
              g,
              i,
              x: tray[i][0],
              y: tray[i][1],
              shape: v.shape.map(([x, y]) => [
                x - v.center[0],
                y - v.center[1],
              ]),
              angle: 2 * rnd(4),
              placed: false,
              inTray: true,
            };
            const poly = vector("polygon", { fill: colors[i] });
            g.append(poly);
            p.poly = poly;
            layer.append(g);
            return p;
          });
          let chosen = pieces[0],
            move = null,
            placed = 0,
            hints = 0;
          const rotate = btn("Rotate 45°", () => turn(1)),
            back = btn("↶", () => turn(-1)),
            hint = btn("Hint", () => help());
          back.setAttribute("aria-label", "Rotate counterclockwise");
          const place = btn("Place", () => tryPlace(chosen, true));
          const controls = row(back, rotate, place, hint);
          function rotateShape(p, angle = p.angle) {
            const t = (angle * Math.PI) / 4,
              s = Math.sin(t),
              c = Math.cos(t);
            return p.shape.map(([x, y]) => [x * c - y * s, x * s + y * c]);
          }
          function vertices(p) {
            const zoom = p.inTray ? 0.49 : 1;
            return rotateShape(p).map(([x, y]) => [
              p.x + x * zoom,
              p.y + y * zoom,
            ]);
          }
          function draw(p) {
            p.g.setAttribute("aria-pressed", String(p === chosen && !p.placed));
            p.poly.setAttribute("points", pointString(vertices(p)));
          }
          function choose(p) {
            if (p.placed) return;
            if (move && chosen !== p) move = null;
            const last = chosen;
            chosen = p;
            for (const t of targets) t.outline.classList.remove("sq-solution");
            layer.append(p.g);
            draw(last);
            draw(p);
            ui.tell(names[p.i] + " · Drag to move, tap to rotate.");
          }
          function turn(delta) {
            if (!chosen || chosen.placed) return;
            chosen.angle = (chosen.angle + 8 + delta) % 8;
            draw(chosen);
            tryPlace(chosen, false);
          }
          function fits(p, target, angle = p.angle) {
            if (target.placed || target.shape.length !== p.shape.length)
              return false;
            const [tx, ty] = target.center;
            return rotateShape(p, angle).every(([x, y]) =>
              target.shape.some(
                ([a, b]) => Math.hypot(a - x - tx, b - y - ty) < 0.01,
              ),
            );
          }
          function help() {
            if (!chosen || chosen.placed) return;
            for (let n = 0; n < 8; n++) {
              const slot = targets.find((v) =>
                fits(chosen, v, chosen.angle + n),
              );
              if (slot) {
                hints++;
                slot.outline.classList.add("sq-solution");
                ui.tell(
                  n
                    ? "Rotate clockwise " +
                        n * 45 +
                        "° to fit the outlined space."
                    : "Orientation correct. Drag to the outline or choose Place.",
                );
                break;
              }
            }
          }
          function tryPlace(p, assist) {
            if (!p || p.placed) return;
            const distance = (t) =>
              Math.hypot(t.center[0] - p.x, t.center[1] - p.y);
            const slot = targets
              .filter((t) => fits(p, t))
              .sort((a, b) => distance(a) - distance(b))[0];
            if (!slot || (!assist && distance(slot) > scale * 0.48)) {
              if (assist)
                ui.tell("Rotate this piece first. Hint reveals its outline.");
              return;
            }
            slot.placed = true;
            p.placed = true;
            p.inTray = false;
            p.x = slot.center[0];
            p.y = slot.center[1];
            p.g.classList.add("sq-locked");
            p.g.removeAttribute("tabindex");
            p.g.setAttribute("aria-label", names[p.i] + " placed");
            p.g.setAttribute("aria-disabled", "true");
            layer.prepend(p.g);
            draw(p);
            tone(370 + placed * 54, 95);
            buzz(10);
            ui.metric(++placed + " / 7");
            if (placed === 7) {
              done(1, "All seven pieces in place · " + hints + " hints");
              return;
            }
            choose(pieces.find((x) => !x.placed));
          }
          const at = (e) => {
            const pt = board.createSVGPoint();
            pt.x = e.clientX;
            pt.y = e.clientY;
            return pt.matrixTransform(board.getScreenCTM().inverse());
          };
          for (const p of pieces) {
            draw(p);
            p.g.onpointerdown = (e) => {
              if (!e.isPrimary || e.button !== 0 || p.placed) return;
              e.preventDefault();
              choose(p);
              const pt = at(e);
              move = { pt, x: p.x, y: p.y, moved: false };
              board.setPointerCapture(e.pointerId);
            };
            p.g.onkeydown = (e) => {
              if (p.placed) return;
              if (e.key === " " || e.key === "Enter") {
                e.preventDefault();
                if (chosen === p) turn(1);
                else choose(p);
              }
            };
          }
          board.onpointermove = (e) => {
            if (!move || !board.hasPointerCapture(e.pointerId)) return;
            const pt = at(e);
            const dx = pt.x - move.pt.x,
              dy = pt.y - move.pt.y;
            if (!move.moved && Math.hypot(dx, dy) < 4) return;
            move.moved = true;
            chosen.inTray = false;
            chosen.x = cap(move.x + dx, 32, 408);
            chosen.y = cap(move.y + dy, 30, 530);
            draw(chosen);
          };
          board.onpointerup = (e) => {
            if (!move || !board.hasPointerCapture(e.pointerId)) return;
            if (move.moved) tryPlace(chosen, false);
            else turn(1);
            move = null;
          };
          board.onpointercancel = () => {
            move = null;
          };
          const trayKeys = div(
            "sq-tray",
            ...pieces.map((p) => {
              const k = btn(p.i + 1, () => choose(p));
              k.style.color = colors[p.i];
              k.setAttribute(
                "aria-label",
                "Select piece " + (p.i + 1) + " · " + names[p.i],
              );
              p.key = k;
              const t = vectorBoard("", "", "-150 -150 300 300");
              t.setAttribute("aria-hidden", "true");
              t.append(
                vector("polygon", {
                  points: pointString(p.shape),
                  fill: colors[p.i],
                }),
              );
              k.replaceChildren(t);
              return k;
            }),
          );
          const refresh = () => {
            for (const p of pieces) {
              p.key.disabled = p.placed;
              p.key.classList.toggle("sq-active", chosen === p);
            }
          };
          body.append(board, trayKeys, controls);
          body.addEventListener("click", refresh);
          body.addEventListener("pointerup", refresh);
          body.addEventListener("keydown", refresh);
          ui.metric("0 / 7");
          choose(chosen);
          refresh();
          break;
        }
        case "Cube nets": {
          const letters = shuffle("ABCDEF");
          const colors = shuffle([
            "#75d9f8",
            "#89e5b2",
            "#eec99d",
            "#f7a2aa",
            "#a9b6ff",
            "#e4a2ff",
          ]);
          const ask = rnd(6),
            opposite = [5, 2, 1, 4, 3, 0][ask];
          const ui = tableSurface(
            body,
            "fold",
            "Which face will be opposite " + letters[ask] + "?",
          );
          ui.metric("Fold the net");
          const board = vectorBoard(
            "sq-cube",
            "Drag to turn the paper cube",
            "0 0 420 330",
          );
          const foldRange = node("input", "sq-fold-range");
          foldRange.type = "range";
          foldRange.min = "0";
          foldRange.max = "100";
          foldRange.value = "0";
          foldRange.setAttribute("aria-label", "Fold percentage");
          const label = title("0%");
          let yaw = 0,
            tilt = 0,
            drag = null,
            anim = 0;
          function render() {
            const t = (+foldRange.value * Math.PI) / 200,
              c = Math.cos(t),
              s = Math.sin(t);
            const fold = (k, u, v) => {
              switch (k) {
                case 0:
                  return [u - 0.5, v - 0.5, 0];
                case 1:
                  return [-0.5 - u * c, v - 0.5, -u * s];
                case 2:
                  return [0.5 + u * c, v - 0.5, -u * s];
                case 3:
                  return [u - 0.5, -0.5 - v * c, -v * s];
                case 4:
                  return [u - 0.5, 0.5 + v * c, -v * s];
                default:
                  return [
                    0.5 + c + u * Math.cos(2 * t),
                    v - 0.5,
                    -s - u * Math.sin(2 * t),
                  ];
              }
            };
            const mix = +foldRange.value / 100;
            const proj = ([x, y, z]) =>
              projectPoint(
                [x - 0.5 * (1 - mix), y, z + 0.5 * mix],
                yaw - 0.64 * mix,
                tilt - 0.53 * mix,
              );
            const faces = array(6, (k) => {
              const vertices = [
                [0, 0],
                [1, 0],
                [1, 1],
                [0, 1],
              ].map(([x, y]) => proj(fold(k, x, y)));
              return { vertices, k, center: proj(fold(k, 0.5, 0.5)) };
            }).sort((a, b) => a.center[2] - b.center[2]);
            const fit = Math.min(
              88 + mix * 47,
              184 /
                Math.max(
                  ...faces.flatMap((f) =>
                    f.vertices.map((q) => Math.abs(q[0])),
                  ),
                ),
              150 /
                Math.max(
                  ...faces.flatMap((f) =>
                    f.vertices.map((q) => Math.abs(q[1])),
                  ),
                ),
            );
            const place = ([x, y]) => [210 + x * fit, 165 + y * fit];
            const layers = faces.map(({ k, center, vertices }) => {
              const p = vertices.map(place);
              const [x, y] = place(center);
              const g = vector("g", {});
              g.append(
                vector("polygon", {
                  points: pointString(p),
                  fill: colors[k],
                  stroke: k === ask ? "#fff" : "#122033",
                  "stroke-width": k === ask ? 4 : 2,
                  "stroke-linejoin": "round",
                }),
              );
              const area = Math.abs(
                (p[1][0] - p[0][0]) * (p[2][1] - p[0][1]) -
                  (p[2][0] - p[0][0]) * (p[1][1] - p[0][1]),
              );
              if (area > 1300) {
                const text = vector("text", {
                  x,
                  y,
                  "text-anchor": "middle",
                  "dominant-baseline": "central",
                  fill: "#0d182b",
                  "font-size": Math.min(34, Math.sqrt(area) * 0.4),
                  "font-weight": 800,
                });
                text.textContent = letters[k];
                g.append(text);
              }
              return g;
            });
            board.replaceChildren(...layers);
            label.textContent = foldRange.value + "%";
          }
          function animate() {
            const target = +foldRange.value < 50 ? 100 : 0,
              origin = +foldRange.value,
              stamp = now(),
              token = ++anim;
            function step() {
              if (anim !== token) return;
              const q = matchMedia("(prefers-reduced-motion: reduce)").matches
                ? 1
                : cap((now() - stamp) / 800, 0, 1);
              foldRange.value = String(
                Math.round(origin + (target - origin) * q * q * (3 - 2 * q)),
              );
              render();
              if (q < 1) timers(step, 20);
            }
            step();
          }
          board.onpointerdown = (e) => {
            if (!e.isPrimary) return;
            board.setPointerCapture(e.pointerId);
            drag = [yaw, tilt, e.clientX, e.clientY];
          };
          board.onpointermove = (e) => {
            if (!drag || !board.hasPointerCapture(e.pointerId)) return;
            yaw = drag[0] + (e.clientX - drag[2]) * 0.015;
            tilt = cap(drag[1] - (e.clientY - drag[3]) * 0.015, -1.5, 1.5);
            render();
          };
          foldRange.oninput = () => {
            anim++;
            render();
          };
          const resetView = btn("Reset", () => {
            yaw = tilt = 0;
            anim++;
            foldRange.value = "0";
            render();
          });
          const choices = div("sq-faces");
          for (const i of shuffle(array(6).filter((i) => i !== ask))) {
            const button = btn(letters[i], () => {
              const ok = i === opposite;
              choices.replaceChildren(
                main("Finish", () =>
                  done(
                    +ok,
                    letters[ask] +
                      " and " +
                      letters[opposite] +
                      " face opposite directions.",
                  ),
                ),
              );
              ui.tell(
                (ok
                  ? "Correct. "
                  : "The answer is " + letters[opposite] + ". ") +
                  letters[ask] +
                  " and " +
                  letters[opposite] +
                  " face opposite ways.",
              );
              if (+foldRange.value < 50) animate();
            });
            button.style.setProperty("--tile", colors[i]);
            choices.append(button);
          }
          body.append(
            board,
            div("sq-fold", btn("Fold", animate), foldRange, label, resetView),
            choices,
            small("Drag the model to turn it or use the slider to fold."),
          );
          render();
          break;
        }

        case "Vocabulary":
        case "Spelling":
        case "Anagrams": {
          // Definitions disambiguate anagrams. Every tile keeps its own identity
          // so duplicate letters remain independently removable and reusable.
          const dictionary = [
            ...vocabulary,
            ...[
              "brisk|Quick and energetic",
              "glide|Move smoothly without apparent effort",
              "orbit|A path around a star or planet",
              "prism|A solid that separates white light into colors",
              "hollow|Having an empty space inside",
              "fragile|Easily broken or damaged",
              "lunar|Relating to the moon",
              "scarce|In short supply",
              "dormant|Inactive but capable of becoming active again",
              "audible|Loud enough to be heard",
              "canopy|A covering formed by the tops of trees",
              "seldom|On very few occasions",
              "sketch|A quick, rough drawing",
              "echo|A sound reflected back to its source",
              "dusk|The fading light after sunset",
              "flock|A group of birds",
              "frost|Thin ice crystals on a cold surface",
              "puzzle|A problem designed to test ingenuity",
              "relief|A feeling when distress comes to an end",
              "nimble|Quick and light in movement",
              "archive|A collection of historical records",
              "lantern|A portable lamp with a protective casing",
              "shelter|Protection from bad weather or danger",
              "mosaic|An image made from small pieces of colored glass or stone",
              "harvest|The gathering of ripe crops",
              "thrive|Grow or develop vigorously",
              "horizon|The line where the sky appears to meet the earth",
              "luminous|Giving off a soft, visible glow",
              "solitude|The state of being alone",
              "symmetry|Correspondence between opposite sides of a shape",
              "coherent|Logically connected and consistent",
              "enormous|Extremely large",
              "obstacle|Something that blocks the way",
              "diligent|Showing steady and persistent effort",
              "sapphire|A precious stone usually known for its blue color",
              "crescent|A thin, curved moon shape",
              "friction|Resistance between surfaces moving against each other",
              "irregular|Not following a uniform pattern",
              "navigate|Plan and follow a route",
              "telescope|An instrument that makes distant objects appear closer",
              "labyrinth|A complicated network of paths",
              "threshold|The sill at the entrance to a room",
              "hypothesis|A proposed explanation that can be tested",
              "silhouette|A dark outline against a brighter background",
              "fluorescent|Emitting visible light after absorbing radiation",
              "independent|Able to act without relying on others",
              "unanimous|Agreed by everyone involved",
              "phenomenon|An observable event or occurrence",
              "questionnaire|A written set of questions for collecting information",
              "perspicacious|Quick to notice and understand things",
              "equivocal|Open to more than one interpretation",
              "ephemeral|Lasting for a very short time",
              "juxtapose|Place side by side for comparison",
              "reconcile|Restore harmony or make consistent",
              "extrapolate|Estimate beyond the known data",
              "benevolent|Well meaning and kind",
              "impervious|Unable to be penetrated or affected",
              "conjecture|A conclusion formed without sufficient evidence",
              "ubiquitous|Present almost everywhere",
              "meticulous|Showing great attention to detail",
              "indispensable|Absolutely essential and impossible to do without",
            ].map((x) => x.split("|")),
          ];
          const pickWord = name === "Vocabulary",
            arrange = name === "Anagrams",
            entries = shuffle(
              dictionary.filter(
                ([word]) =>
                  word.length >= (l < 6 ? 3 : l < 10 ? 6 : 8) &&
                  word.length <= Math.min(14, 6 + l),
              ),
            ),
            play = studio(
              "words",
              pickWord ? "Definitions" : arrange ? "Letter tiles" : "Spelling",
              pickWord
                ? "Choose the word"
                : arrange
                  ? "Arrange the letters"
                  : "Spell the missing word",
            ),
            count = pickWord ? 5 : 3,
            missed = [];
          let at = 0,
            hits = 0;
          function deal() {
            const [word, meaning] = entries[at];
            let locked = false;
            const definition = node("blockquote", "cog-clue", meaning);
            play.count.textContent = at + 1 + " / " + count;
            play.panel.replaceChildren(definition);
            play.note();
            play.dock.replaceChildren();
            function evaluate(guess) {
              if (locked) return;
              locked = true;
              const ok = guess.toLowerCase() === word;
              if (ok) hits++;
              else missed.push(word);
              if (!ok) buzz(20);
              tone(ok ? 670 : 170, 80);
              play.note(ok ? "Correct · " + word : "Answer · " + word, ok);
              for (const b of play.dock.querySelectorAll("button"))
                b.disabled = true;
              if (++at === count) {
                play.finish(
                  hits,
                  missed.length
                    ? "Review · " + missed.join(", ")
                    : "Every word correct",
                  count,
                  ok ? 650 : 1450,
                );
              } else timers(deal, ok ? 560 : 1450);
            }
            if (pickWord) {
              const options = shuffle([
                word,
                ...shuffle(entries.filter(([w]) => w !== word))
                  .slice(0, 3)
                  .map(([w]) => w),
              ]);
              const buttons = options.map((w) =>
                btn(
                  w,
                  () => {
                    if (locked) return;
                    buttons[options.indexOf(word)].classList.add("cog-right");
                    if (w !== word)
                      buttons[options.indexOf(w)].classList.add("cog-wrong");
                    evaluate(w);
                  },
                  "cog-option",
                ),
              );
              play.dock.append(play.grid(2, ...buttons));
              play.choiceKeys(buttons);
              play.note("Choose 1–4.");
              return;
            }
            const selected = [];
            const pad = arrange
              ? shuffle(word)
              : Array.from("QWERTYUIOPASDFGHJKLZXCVBNM".toLowerCase());
            if (arrange && pad.join("") === word) pad.push(pad.shift());
            const slots = Array.from(word, (_, i) => {
              const b = btn("", () => remove(i), "cog-letter");
              b.setAttribute("aria-label", "Letter " + (i + 1));
              return b;
            });
            const answers = div("cog-slots", ...slots);
            play.panel.append(answers);
            const buttons = pad.map((letter, i) =>
              btn(letter.toUpperCase(), () => select(i), "cog-letter"),
            );
            const go = btn("Check", submit, "cog-play"),
              undo = btn("Erase", () => remove(selected.length - 1));
            function submit() {
              if (locked || selected.length !== word.length) return;
              const guess = selected.map((i) => pad[i]).join("");
              slots.forEach((s, i) =>
                s.classList.add(
                  word[i] === guess[i] ? "cog-right" : "cog-wrong",
                ),
              );
              evaluate(guess);
            }
            function render() {
              buttons.forEach(
                (b, i) => (b.disabled = arrange && selected.includes(i)),
              );
              slots.forEach((b, i) => {
                b.textContent =
                  i < selected.length
                    ? pad[selected[i]].toUpperCase()
                    : !i && !arrange
                      ? word[0].toUpperCase()
                      : "";
                b.classList.toggle("used", i < selected.length);
                b.classList.toggle("cursor", i === selected.length);
                b.setAttribute(
                  "aria-label",
                  i < selected.length
                    ? "Remove " + pad[selected[i]]
                    : "Letter " + (i + 1),
                );
              });
              go.disabled = selected.length !== word.length;
              undo.disabled = !selected.length;
            }
            function remove(i) {
              if (locked || i < 0 || i >= selected.length) return;
              selected.splice(i, 1);
              render();
            }
            function select(i) {
              if (
                locked ||
                i < 0 ||
                selected.length === word.length ||
                (arrange && selected.includes(i))
              )
                return;
              selected.push(i);
              tone(350 + selected.length * 20, 42);
              render();
            }
            const keys = div("cog-bank");
            if (arrange) keys.append(...buttons);
            else
              keys.append(
                ...[
                  [0, 10],
                  [10, 19],
                  [19, 26],
                ].map(([a, b]) => div("cog-keyrow", ...buttons.slice(a, b))),
              );
            play.dock.append(keys, div("cog-actions", undo, go));
            play.note(
              arrange
                ? "Tap a letter to move it. Tap it again to return it."
                : "The first letter is a hint. Enter the whole word.",
            );
            play.keys((k) => {
              if (k === "Backspace") remove(selected.length - 1);
              else if (k === "Enter") submit();
              else if (/^[a-z]$/i.test(k))
                select(
                  pad.findIndex(
                    (letter, i) =>
                      letter === k.toLowerCase() &&
                      (!arrange || !selected.includes(i)),
                  ),
                );
              else return false;
              return true;
            });
            render();
          }
          deal();
          break;
        }
        case "Comprehension": {
          const person = pick(["Nora", "Sami", "Hana", "Amir", "Mona", "Omar"]),
            place = pick(["Aswan", "Luxor", "Alexandria", "Cairo"]),
            color = pick(["blue", "red", "green", "yellow"]),
            colors = ["blue", "red", "green", "yellow"],
            cities = ["Aswan", "Luxor", "Alexandria", "Cairo"],
            day = pick(["Monday", "Friday", "Sunday", "Tuesday"]),
            days = ["Monday", "Friday", "Sunday", "Tuesday"],
            amount = 5 + rnd(9),
            sold = 1 + rnd(4),
            hour = 5 + rnd(4),
            nums = (v) => [v - 1, v + 1, v + 2].map(String),
            stories = [
              [
                "The night train",
                person +
                  " left " +
                  place +
                  " on " +
                  day +
                  " at " +
                  hour +
                  " in the evening. A " +
                  color +
                  " scarf was tucked into the front pocket of the suitcase. After two hours, the train reached a station by the river.",
                [
                  ["Where did the journey begin?", place, cities],
                  ["What color was the scarf?", color, colors],
                  [
                    "When did the train reach the river?",
                    String(hour + 2) + " pm",
                    nums(hour + 2).map((x) => x + " pm"),
                  ],
                  ["What day did the train depart?", day, days],
                ],
              ],
              [
                "The book stall",
                "On " +
                  day +
                  " the library in " +
                  place +
                  " opened a stall just outside the main entrance. " +
                  person +
                  " brought " +
                  amount +
                  " books in a " +
                  color +
                  " box. By noon, " +
                  sold +
                  " had sold and the others were still in the box.",
                [
                  ["Which city hosted the sale?", place, cities],
                  [
                    "How many books were left at noon?",
                    String(amount - sold),
                    nums(amount - sold),
                  ],
                  ["Which day was the sale?", day, days],
                  ["What color was the box?", color, colors],
                ],
              ],
              [
                "The greenhouse",
                "The greenhouse in " +
                  place +
                  " closes at " +
                  hour +
                  " pm on " +
                  day +
                  ". An hour before closing, " +
                  person +
                  " put " +
                  amount +
                  " seedlings in the shade. A sprinkler with a " +
                  color +
                  " handle watered the rest.",
                [
                  [
                    "When were seedlings moved?",
                    String(hour - 1) + " pm",
                    nums(hour - 1).map((x) => x + " pm"),
                  ],
                  [
                    "How many plants went into the shade?",
                    String(amount),
                    nums(amount),
                  ],
                  ["Where is the greenhouse?", place, cities],
                  ["What color was the handle?", color, colors],
                ],
              ],
              [
                "A morning swim",
                person +
                  " and a friend met at the pool in " +
                  place +
                  " on " +
                  day +
                  ". " +
                  person +
                  " did " +
                  amount +
                  " laps in a " +
                  color +
                  " swimming cap. The friend swam " +
                  sold +
                  " fewer laps before stopping for breakfast.",
                [
                  [
                    "How many laps did the friend swim?",
                    String(amount - sold),
                    nums(amount - sold),
                  ],
                  ["What color was the cap?", color, colors],
                  ["Where was the pool?", place, cities],
                  ["When did they meet?", day, days],
                ],
              ],
            ];
          const [label, story, questions] = pick(stories),
            play = studio("words", "Reading", "Read once and remember"),
            count = l < 4 ? 2 : l < 9 ? 3 : 4,
            asks = shuffle(questions).slice(0, count),
            review = [];
          play.count.textContent = count + " questions";
          play.panel.append(
            div("cog-page", title(label), node("p", "", story)),
          );
          play.note("The story will disappear when you continue.");
          let at = 0,
            hits = 0;
          function ask() {
            const [q, a, pool] = asks[at],
              all = shuffle([a, ...pool.filter((v) => v !== a)]);
            play.step(at + 1, count);
            play.prompt.textContent = label;
            play.panel.replaceChildren(node("blockquote", "cog-clue", q));
            play.note();
            let locked = false;
            const buttons = all.map((v) =>
              btn(v, () => {
                if (locked) return;
                locked = true;
                const ok = v === a;
                if (ok) hits++;
                else review.push(a);
                play.mark(buttons[all.indexOf(v)], ok);
                buttons[all.indexOf(a)].classList.add("cog-right");
                play.note(ok ? "Correct" : "Answer · " + a, ok);
                if (++at === count)
                  play.finish(
                    hits,
                    review.length
                      ? "Missed details · " + review.join(", ")
                      : "All details remembered",
                    count,
                    850,
                  );
                else timers(ask, 850);
              }),
            );
            play.dock.replaceChildren(play.grid(2, ...buttons));
            play.choiceKeys(buttons);
          }
          play.launch("Answer questions", ask);
          break;
        }

        case "Pitch":
        case "Intervals":
        case "Chords":
        case "Rhythm":
        case "Sound sequence": {
          const rhythm = name === "Rhythm",
            melody = name === "Sound sequence",
            echo = rhythm || melody,
            interval = name === "Intervals",
            chord = name === "Chords",
            play = studio(
              "audio",
              echo ? "Echo room" : "Ear training",
              rhythm
                ? "Repeat the beat"
                : melody
                  ? "Play the notes back"
                  : chord
                    ? "Name the chord"
                    : interval
                      ? "Identify the interval"
                      : "Compare the second note",
            ),
            controls = div("cog-console"),
            waveform = div("cog-wave"),
            segments = array(27, (i) => {
              const bar = node("i");
              bar.style.setProperty(
                "--amp",
                Math.round(
                  9 +
                    Math.abs(
                      Math.sin(i * 0.48) * Math.sin((Math.PI * i) / 26),
                    ) *
                      78,
                ) + "%",
              );
              bar.style.setProperty("--lag", -i * 0.055 + "s");
              return bar;
            }),
            replay = btn("Play sound", playCue, "cog-play cog-listen"),
            meter = div("cog-beats"),
            pads = div("cog-pads"),
            status = node("span", "cog-listen-state", "Ready"),
            cueLength = echo ? n : chord ? 1 : 2,
            beats = array(cueLength, () => node("i")),
            received = [],
            labels = rhythm
              ? ["Tap"]
              : melody
                ? ["Low", "Mid", "High"]
                : chord
                  ? ["Major", "Minor", "Diminished", "Augmented"]
                  : interval
                    ? ["Minor third", "Major third", "Fourth", "Fifth"]
                    : ["Higher", "Lower", "Same"],
            notes = [285, 420, 625],
            keys = rhythm ? [" "] : melody ? ["a", "s", "d"] : [],
            amount = echo ? 1 : 5;
          let hearing = false,
            armed = false,
            waiting = false,
            trial = 0,
            points = 0,
            steps,
            correct,
            tones,
            offsets,
            first = true;
          const corrections = [];
          const buttons = labels.map((v, i) => {
            const b = btn(v, () => fire(i), "cog-pad");
            b.style.setProperty(
              "--pad",
              ["#89c6ff", "#90eddb", "#f9cc8e", "#d4adff"][i],
            );
            b.setAttribute(
              "aria-keyshortcuts",
              rhythm ? "Space" : keys[i] || String(i + 1),
            );
            b.append(
              small(rhythm ? "Space" : keys[i]?.toUpperCase() || String(i + 1)),
            );
            if (echo) {
              // Capture at contact, rather than on release after a variable hold.
              b.addEventListener("pointerdown", (e) => {
                if (e.isPrimary && e.button === 0) fire(i);
              });
              b.onclick = (e) => {
                if (!e.detail && !e.pointerType) fire(i);
              };
            }
            b.disabled = true;
            return b;
          });
          waveform.append(...segments);
          meter.append(...beats);
          controls.append(status, waveform, meter);
          play.panel.append(controls);
          pads.append(...buttons);
          pads.style.setProperty(
            "--cols",
            buttons.length === 4 ? 2 : buttons.length,
          );
          play.dock.append(replay, pads);
          play.keys((k) => {
            if (k.toLowerCase() === "r") {
              replay.click();
              return true;
            }
            const i = keys.includes(k.toLowerCase())
              ? keys.indexOf(k.toLowerCase())
              : Number(k) - 1;
            if (!Number.isInteger(i) || !buttons[i] || buttons[i].disabled)
              return false;
            fire(i);
            return true;
          });
          function deal() {
            const gap = l < 4 ? 4 : l < 8 ? 2 : 1;
            const choices = chord
              ? [
                  [0, 4, 7],
                  [0, 3, 7],
                  [0, 3, 6],
                  [0, 4, 8],
                ]
              : interval
                ? [
                    [0, 3],
                    [0, 4],
                    [0, 5],
                    [0, 7],
                  ]
                : [
                    [0, gap],
                    [0, -gap],
                    [0, 0],
                  ];
            correct = rnd(choices.length);
            steps = choices[correct];
            const base = 220 * 2 ** (rnd(12) / 12);
            tones = echo
              ? array(n, () => (rhythm ? 520 : pick(notes)))
              : steps.map((x) => base * 2 ** (x / 12));
            offsets = [0];
            for (let i = 1; i < tones.length; i++) {
              offsets.push(
                offsets[i - 1] +
                  (chord
                    ? 0
                    : rhythm
                      ? pick([300, 500, 700])
                      : melody
                        ? Math.max(300, 520 - 18 * l)
                        : 625),
              );
            }
            if (echo)
              play.count.textContent = n + (rhythm ? " beats" : " notes");
            else play.step(trial + 1, amount);
          }
          function playCue() {
            if (hearing || waiting) return;
            if (first) {
              first = false;
              start = now();
            }
            hearing = true;
            armed = false;
            received.length = 0;
            if (echo) {
              points = 0;
              corrections.length = 0;
              play.count.textContent = n + (rhythm ? " beats" : " notes");
            }
            buttons.forEach((b) => (b.disabled = true));
            replay.disabled = true;
            beats.forEach((b) => (b.className = ""));
            waveform.classList.add("sounding");
            status.textContent = "Listen";
            play.note();
            const duration = echo ? 130 : 510;
            tones.forEach((hz, i) => {
              const sound = () => {
                tone(hz, duration, 0, true);
                beats[chord ? 0 : i].classList.add("heard");
                waveform.dataset.step = String(i % 2);
              };
              if (offsets[i]) timers(sound, offsets[i]);
              else sound();
            });
            timers(
              () => {
                waveform.classList.remove("sounding");
                status.textContent = echo ? "Your turn" : "Choose a pad";
                beats.forEach((b) => (b.className = ""));
                hearing = false;
                armed = true;
                buttons.forEach((b) => (b.disabled = false));
                replay.disabled = false;
                replay.textContent = "Replay";
                play.note(
                  rhythm
                    ? "Tap the same rhythm. Start when ready."
                    : melody
                      ? "Use the pads or A, S and D."
                      : "Press R to replay the sound.",
                );
              },
              offsets.at(-1) + duration + 160,
            );
          }
          function fire(i) {
            if (!armed || hearing || waiting) return;
            if (echo) {
              const index = received.length;
              const elapsed = now();
              received.push(rhythm ? elapsed : notes[i]);
              tone(rhythm ? 520 : notes[i], 90, 0, true);
              buttons[i].classList.add("playing");
              timers(() => buttons[i].classList.remove("playing"), 105);
              let ok;
              if (rhythm) {
                if (index === 0) {
                  beats[0].classList.add("heard");
                  play.note("Keep going.");
                  return;
                }
                const drift =
                  elapsed -
                  received[index - 1] -
                  (offsets[index] - offsets[index - 1]);
                ok = Math.abs(drift) <= Math.max(85, 155 - 6 * l);
                corrections.push(Math.abs(drift));
                play.note(
                  Math.abs(drift) +
                    " ms " +
                    (drift === 0 ? "on time" : drift < 0 ? "early" : "late"),
                  ok,
                );
              } else {
                ok = tones[index] === notes[i];
                play.note("Note " + (index + 1) + " · " + labels[i]);
              }
              if (ok) points++;
              beats[index].classList.add(ok ? "hit" : "miss");
              play.step(index + 1, n);
              if (received.length === n) {
                armed = false;
                const reference = rhythm
                  ? offsets
                      .slice(1)
                      .map((x, j) => x - offsets[j])
                      .join(" · ") + " ms"
                  : tones.map((x) => labels[notes.indexOf(x)]).join(" · ");
                status.textContent = rhythm
                  ? Math.round(
                      corrections.reduce((a, b) => a + b, 0) /
                        corrections.length,
                    ) + " ms mean error"
                  : "Reference";
                play.note(reference);
                play.finish(
                  points,
                  rhythm ? status.textContent + " · " + reference : reference,
                  rhythm ? n - 1 : n,
                  1600,
                );
              }
              return;
            }
            waiting = true;
            const ok = i === correct;
            if (ok) points++;
            else corrections.push(labels[correct]);
            buttons[i].classList.add(ok ? "cog-right" : "cog-wrong");
            buttons[correct].classList.add("cog-right");
            replay.disabled = true;
            status.textContent = ok ? "Correct" : "Answer";
            play.note(
              labels[correct] +
                " · " +
                (chord ? steps.join(" / ") : steps[1]) +
                " semitones",
              ok,
            );
            trial++;
            if (trial === amount)
              play.finish(
                points,
                corrections.length
                  ? "Practice · " + [...new Set(corrections)].join(", ")
                  : "All five identified",
                amount,
                1050,
              );
            else
              timers(() => {
                waiting = false;
                buttons.forEach((b) =>
                  b.classList.remove("cog-right", "cog-wrong"),
                );
                deal();
                playCue();
              }, 1200);
          }
          deal();
          play.note("Play the sound to begin. Audio is required.");
          break;
        }

        case "Geography": {
          const [country, capital, id] = pick(places);
          const flag = Array.from(id, (x) =>
            String.fromCodePoint(x.charCodeAt(0) + 127397),
          ).join("");
          if (rnd(2))
            options(
              flag + "  " + country,
              capital,
              places.map((v) => v[1]),
            );
          else
            options(
              flag + "  " + capital,
              country,
              places.map((v) => v[0]),
            );
          break;
        }
        case "Speedcubing": {
          const ui = tableSurface(
            body,
            "speedcube",
            "Apply the scramble to your cube.",
          );
          const recent = history(name)
            .map((v) => v.millis)
            .filter((v) => v > 0);
          const format = (v) => (v / 1000).toFixed(2) + "s";
          const trimmed = (count) => {
            if (recent.length < count) return "—";
            const times = recent
              .slice(0, count)
              .sort((a, b) => a - b)
              .slice(1, -1);
            return format(times.reduce((a, b) => a + b, 0) / times.length);
          };
          const stats = div(
            "sq-solves",
            ...[
              ["Best", recent.length ? format(Math.min(...recent)) : "—"],
              ["Ao5", trimmed(5)],
              ["Ao12", trimmed(12)],
            ].map(([n, s]) => div("", over(n), title(s))),
          );
          const scramble = div("sq-scramble"),
            clock = div("sq-clock", "0.00"),
            preview = div("sq-unfolded");
          const faces = "URFDLB",
            colors = [
              "#f6fbff",
              "#f07874",
              "#4dd7a6",
              "#ffe185",
              "#f8a361",
              "#72acf9",
            ];
          // Right-handed cube basis. Each face's local axes are screen-right and down.
          const axes = [
            [
              [0, 1, 0],
              [1, 0, 0],
              [0, 0, 1],
            ],
            [
              [1, 0, 0],
              [0, 0, -1],
              [0, -1, 0],
            ],
            [
              [0, 0, 1],
              [1, 0, 0],
              [0, -1, 0],
            ],
            [
              [0, -1, 0],
              [1, 0, 0],
              [0, 0, -1],
            ],
            [
              [-1, 0, 0],
              [0, 0, 1],
              [0, -1, 0],
            ],
            [
              [0, 0, -1],
              [-1, 0, 0],
              [0, -1, 0],
            ],
          ];
          const dot = (v, w) => v.reduce((s, n, i) => s + n * w[i], 0);
          const turn = (v, normal) =>
            array(
              3,
              (i) =>
                normal[i] * dot(normal, v) +
                v[(i + 1) % 3] * normal[(i + 2) % 3] -
                v[(i + 2) % 3] * normal[(i + 1) % 3],
            );
          function shuffleCube() {
            const stickers = axes.flatMap(([normal, across, down], c) =>
              array(9, (i) => ({
                c,
                normal,
                point: array(
                  3,
                  (j) =>
                    normal[j] +
                    across[j] * ((i % 3) - 1) +
                    down[j] * (Math.floor(i / 3) - 1),
                ),
              })),
            );
            let last = -1;
            const moves = array(20, () => {
              const i = pick(array(6).filter((x) => x !== last));
              last = i;
              const count = 1 + rnd(3),
                normal = axes[i][0];
              for (const s of stickers)
                if (dot(s.point, normal) === 1)
                  for (let j = 0; j < count; j++) {
                    s.point = turn(s.point, normal);
                    s.normal = turn(s.normal, normal);
                  }
              return faces[i] + ["", "2", "′"][count - 1];
            });
            scramble.replaceChildren(...moves.map((m) => node("span", "", m)));
            const sides = axes.map(([normal, across, down], i) => {
              const f = div("sq-side");
              f.dataset.side = faces[i];
              const stickersHere = stickers.filter(
                (s) => dot(s.normal, normal) === 1,
              );
              for (const s of stickersHere) {
                const tile = node("span");
                tile.style.backgroundColor = colors[s.c];
                tile.style.gridArea =
                  2 + dot(s.point, down) + " / " + (2 + dot(s.point, across));
                f.append(tile);
              }
              return f;
            });
            preview.replaceChildren(...sides);
          }
          const fresh = btn("New scramble", shuffleCube);
          const key = main("Start solve", () => {
            if (!started) {
              start = now();
              started = true;
              fresh.disabled = true;
              key.textContent = "Stop";
              body.classList.add("sq-running");
              ui.tell("Tap Stop or press Space when solved.");
              timers(
                () => (clock.textContent = ((now() - start) / 1000).toFixed(2)),
                30,
                true,
              );
            } else {
              const duration = now() - start;
              if (duration < 200) return;
              done(
                1,
                format(duration) +
                  (recent.length && duration < Math.min(...recent)
                    ? " · Personal best"
                    : " · Solve complete"),
              );
            }
          });
          key.classList.add("sq-timer-key");
          let started = false;
          onGameKey((e) => {
            if (
              e.code !== "Space" ||
              e.ctrlKey ||
              e.altKey ||
              e.metaKey ||
              (e.target !== key &&
                e.target?.matches?.("button,summary,input,select"))
            )
              return false;
            if (!e.repeat) key.click();
            return true;
          });
          ui.metric("3 × 3");
          shuffleCube();
          body.append(
            scramble,
            clock,
            key,
            small("Space to start or stop"),
            stats,
            fold("Scramble preview", preview, fresh),
          );
          break;
        }
        default:
          tableGame(name, body, done, l, rnd, shuffle);
      }
    }

    // Shared by the SVG manipulatives and the tabletop games.
    function tableSurface(body, theme, prompt) {
      body.classList.add("play-table", "pt-" + theme);
      const text = title(prompt),
        score = over("");
      text.setAttribute("role", "status");
      body.append(div("sq-banner", text, score));
      return {
        tell: (value) => {
          text.textContent = value;
        },
        metric: (value) => {
          score.textContent = value;
        },
      };
    }
    function positionOf(i, size) {
      return (
        "Row " + (Math.floor(i / size) + 1) + ", column " + ((i % size) + 1)
      );
    }
    function adjacentSquare(i, size, key) {
      if (key === "ArrowLeft" && i % size > 0) return i - 1;
      if (key === "ArrowRight" && i % size < size - 1) return i + 1;
      if (key === "ArrowUp" && i >= size) return i - size;
      if (key === "ArrowDown" && i < size * (size - 1)) return i + size;
    }
    function pointString(points) {
      return points.map((p) => p.map((v) => v.toFixed(2)).join(",")).join(" ");
    }
    function vector(tag, attrs) {
      const element = document.createElementNS(
        "http://www.w3.org/2000/svg",
        tag,
      );
      for (const [k, v] of Object.entries(attrs))
        element.setAttribute(k, String(v));
      return element;
    }
    function vectorBoard(cls, label, viewBox = "0 0 260 220") {
      return vector("svg", {
        viewBox,
        class: cls,
        role: "img",
        "aria-label": label,
      });
    }
    function projectPoint([x, y, z], yaw, pitch) {
      const a = Math.cos(yaw),
        b = Math.sin(yaw),
        c = Math.cos(pitch),
        d = Math.sin(pitch);
      const depth = x * b + z * a;
      return [a * x - b * z, c * y - d * depth, d * y + c * depth];
    }
    function drawBlocks(board, blocks, palette, yaw, pitch) {
      const faces = [];
      // Project only camera-facing faces and order from far to near, so all
      // three clients render the same solid even without hardware WebGL.
      for (const [x, y, z, c] of blocks) {
        const base = [x, y, z];
        for (let axis = 0; axis < 3; axis++) {
          const normal = array(3, (i) => (i === axis ? 1 : 0));
          const forward = projectPoint(normal, yaw, pitch)[2];
          if (Math.abs(forward) < 0.0001) continue;
          const sign = Math.sign(forward);
          const poly = [
            [-1, -1],
            [-1, 1],
            [1, 1],
            [1, -1],
          ].map(([u, v]) => {
            const p = base.slice();
            p[axis] += sign * 0.49;
            p[(axis + 1) % 3] += u * 0.49;
            p[(axis + 2) % 3] += v * 0.49;
            return projectPoint(p, yaw, pitch);
          });
          faces.push({
            color: palette[c],
            poly,
            depth: poly.reduce((s, p) => s + p[2], 0) / 4,
            dim: axis === 1 ? 0 : axis === 0 ? 0.2 : 0.37,
          });
        }
      }
      const all = faces.flatMap((f) => f.poly);
      const bounds = array(2, (i) => [
        Math.min(...all.map((p) => p[i])),
        Math.max(...all.map((p) => p[i])),
      ]);
      const scale = Math.min(
        226 / (bounds[0][1] - bounds[0][0]),
        192 / (bounds[1][1] - bounds[1][0]),
      );
      const [cx, cy] = bounds.map(([lo, hi]) => (lo + hi) / 2);
      const groups = faces
        .sort((a, b) => a.depth - b.depth)
        .map((f) => {
          const points = pointString(
            f.poly.map(([x, y]) => [
              130 + (x - cx) * scale,
              110 + (y - cy) * scale,
            ]),
          );
          const g = vector("g", {});
          g.append(
            vector("polygon", {
              points,
              fill: f.color,
              stroke: "#14253a",
              "stroke-width": 1.6,
              "stroke-linejoin": "round",
            }),
          );
          if (f.dim)
            g.append(
              vector("polygon", { points, fill: "#041426", opacity: f.dim }),
            );
          return g;
        });
      board.replaceChildren(...groups);
    }

    function tableGame(name, body, finish, l, rnd, shuffle, variation) {
      const rules = {
        Minesweeper: [
          "Classic",
          "Crossfire",
          "Corners wrap",
          "Expert field",
          "Expedition",
        ],
        Go: [
          "Classic",
          "Capture race",
          "Atari Go",
          "Full board",
          "Computer · 9 × 9",
        ],
        Backgammon: [
          "Classic",
          "Nackgammon",
          "Bear-off sprint",
          "Computer",
          "Computer · race",
        ],
        Solitaire: [
          "Classic",
          "Draw three",
          "One pass",
          "Three passes",
          "Open deal",
        ],
      }[name];
      if (!rules) return;
      const variant = variation || rules[0];
      const solo = variant.startsWith("Computer");
      const done = (score, note, total = 1) =>
        finish(score, variant + " · " + note, total);
      const mode = select("Table variation", rules, variant, (option) => {
        body.replaceChildren();
        tableGame(name, body, finish, l, rnd, shuffle, option);
      });
      const lockRules = () => {
        mode.disabled = true;
      };
      body.append(
        row(over("Variation"), mode, small("Choose before your first move.")),
      );

      if (name === "Minesweeper") {
        const ui = tableSurface(body, "mines", "Clear every safe tile.");
        const size =
            variant === "Expert field"
              ? 19
              : variant === "Expedition"
                ? 17
                : l < 5
                  ? 9
                  : l < 9
                    ? 11
                    : l < 13
                      ? 13
                      : 15,
          total = size * size,
          count = Math.round(
            total *
              (variant === "Expert field"
                ? 0.23
                : variant === "Crossfire"
                  ? 0.115
                  : Math.min(0.22, 0.11 + 0.008 * l)),
          ),
          safe = total - count;
        let mines,
          flag = false,
          ended = false;
        const visible = new Set(),
          marked = new Set(),
          cells = [];
        const wrapEdges = variant === "Corners wrap";
        const near = array(total, (i) => {
          const points = [];
          for (let dx = -1; dx <= 1; dx++)
            for (let dy = -1; dy <= 1; dy++) {
              if ((!dx && !dy) || (variant === "Crossfire" && dx && dy))
                continue;
              const x = (i % size) + dx,
                y = Math.floor(i / size) + dy;
              if (wrapEdges || (x >= 0 && x < size && y >= 0 && y < size))
                points.push(((y + size) % size) * size + ((x + size) % size));
            }
          return points;
        });
        let scans = variant === "Expedition" ? 3 : 0;
        if (variant === "Crossfire")
          body.append(
            small(
              "Count only horizontal and vertical neighbors. Diagonals do not count.",
            ),
          );
        if (wrapEdges)
          body.append(
            small(
              "The top meets the bottom, and the left edge meets the right. Count across both seams.",
            ),
          );
        const board = div("sq-board sq-mines");
        board.style.setProperty("--n", size);
        const flagMode = btn("Flag", () => {
          flag = true;
          render();
        });
        const revealMode = btn("Reveal", () => {
          flag = false;
          render();
        });
        const remaining = small("");
        const render = () => {
          flagMode.setAttribute("aria-pressed", String(flag));
          revealMode.setAttribute("aria-pressed", String(!flag));
          ui.metric(marked.size + " / " + count + " flags");
          remaining.textContent =
            safe -
            visible.size +
            " safe tiles left" +
            (variant === "Expedition" ? " · " + scans + " scans" : "");
        };
        function toggle(i) {
          if (ended || visible.has(i)) return;
          lockRules();
          if (marked.has(i)) marked.delete(i);
          else marked.add(i);
          const cell = cells[i];
          cell.replaceChildren();
          if (marked.has(i)) cell.append(icon("flag"));
          cell.classList.toggle("sq-flag", marked.has(i));
          cell.setAttribute(
            "aria-label",
            positionOf(i, size) + (marked.has(i) ? ", flagged" : ", hidden"),
          );
          render();
        }
        function reveal(i) {
          if (ended || marked.has(i)) return;
          lockRules();
          if (!mines) {
            mines = new Set(
              shuffle(
                array(total).filter((j) => j !== i && !near[i].includes(j)),
              ).slice(0, count),
            );
          }
          let todo = [i];
          if (visible.has(i)) {
            const flags = near[i].filter((j) => marked.has(j)).length;
            if (flags !== Number(cells[i].dataset.value)) return;
            todo = near[i].slice();
          }
          let touched = 0;
          for (const j of todo) {
            if (visible.has(j) || marked.has(j)) continue;
            if (mines.has(j)) {
              ended = true;
              buzz(70);
              tone(160, 200);
              ui.tell("Mine found. Review the field.");
              for (const v of mines) {
                cells[v].classList.add("sq-blast");
                cells[v].textContent = "✹";
                cells[v].setAttribute(
                  "aria-label",
                  positionOf(v, size) + ", mine",
                );
              }
              cells[j].classList.add("sq-hit");
              for (const v of marked)
                if (!mines.has(v)) {
                  cells[v].textContent = "×";
                  cells[v].classList.add("sq-hit");
                }
              body.append(
                main("Finish", () =>
                  done(
                    visible.size,
                    positionOf(j, size) + " held a mine",
                    safe,
                  ),
                ),
              );
              return;
            }
            visible.add(j);
            const num = near[j].filter((v) => mines.has(v)).length;
            const b = cells[j];
            b.style.setProperty("--delay", Math.min(touched++ * 8, 300) + "ms");
            b.dataset.value = String(num);
            b.textContent = num || "";
            b.setAttribute(
              "aria-label",
              positionOf(j, size) + ", " + num + " neighboring mines",
            );
            if (!num) todo.push(...near[j]);
          }
          if (visible.size === safe) {
            ended = true;
            done(1, "Field cleared · " + safe + " tiles");
          } else if (touched) {
            tone(480, 40);
            render();
          }
        }
        for (let i = 0; i < total; i++) {
          const cell = btn("", () => (flag ? toggle(i) : reveal(i)));
          cell.setAttribute("aria-label", positionOf(i, size) + ", hidden");
          cell.oncontextmenu = (e) => {
            e.preventDefault();
            toggle(i);
          };
          cell.onkeydown = (e) => {
            const next = adjacentSquare(i, size, e.key);
            if (next !== undefined) {
              e.preventDefault();
              cells[next].focus();
            }
            if (e.key.toLowerCase() === "f") {
              e.preventDefault();
              toggle(i);
            }
          };
          cells.push(cell);
          board.append(cell);
        }
        body.append(
          board,
          row(revealMode, flagMode, remaining),
          ...(variant === "Expedition"
            ? [
                btn("Scan a safe tile", () => {
                  if (!scans || ended) return;
                  if (!mines) {
                    ui.tell("Open a tile first to begin scanning.");
                    return;
                  }
                  const possible = array(total).filter(
                    (i) => !marked.has(i) && !visible.has(i) && !mines.has(i),
                  );
                  if (!possible.length) {
                    ui.tell(
                      "Check your flags. All remaining safe tiles are marked.",
                    );
                    return;
                  }
                  scans--;
                  const n = possible[rnd(possible.length)];
                  reveal(n);
                  cells[n].focus();
                  ui.tell("Surveyed " + positionOf(n, size) + ".");
                }),
              ]
            : []),
          small(
            "Right-click or use Flag. Open a number beside matching flags to clear its neighbors.",
          ),
        );
        render();
        return;
      }

      if (name === "Go") {
        const ui = tableSurface(body, "go", "Black to play");
        const size =
            variant === "Full board"
              ? 19
              : solo || variant === "Atari Go"
                ? 9
                : l < 7
                  ? 9
                  : 13,
          count = size * size;
        const race =
          variant === "Atari Go" ? 1 : variant === "Capture race" ? 5 : 0;
        if (race)
          body.append(
            small(
              "First to capture " +
                race +
                (race === 1 ? " stone" : " stones") +
                " wins. Two consecutive passes use area scoring.",
            ),
          );
        if (solo)
          body.append(
            small(
              "You play black. The computer prioritizes captures and protects groups in danger.",
            ),
          );
        const cells = [],
          board = div("sq-board sq-go"),
          captured = [0, 0];
        board.style.setProperty("--n", size);
        const state = array(count, () => 0),
          history = new Set([state.join("")]),
          dead = new Set();
        let turn = 1,
          passes = 0,
          scoring = false,
          last = -1,
          number = 0;
        const color = (t) => (t === 1 ? "Black" : "White");
        const near = array(count, (i) =>
          ["Left", "Right", "Up", "Down"]
            .map((d) => adjacentSquare(i, size, "Arrow" + d))
            .filter((j) => j !== undefined),
        );
        const coord = (i) =>
          "ABCDEFGHJKLMNOPQRST"[i % size] + (size - Math.floor(i / size));
        const player = () => color(turn) + " to play";
        const edges = (i, stones = state) => {
          const group = new Set([i]),
            border = new Set();
          for (const point of group)
            for (const j of near[point]) {
              if (stones[j] === stones[i]) group.add(j);
              else border.add(stones[j]);
            }
          return { group, border };
        };
        function scores() {
          const stones = state.map((v, i) => (dead.has(i) ? 0 : v));
          const seen = new Set(),
            total = [0, 6.5];
          stones.forEach((v, i) => {
            if (v) total[v === 1 ? 0 : 1]++;
            else if (!seen.has(i)) {
              const { group, border } = edges(i, stones);
              group.forEach((j) => seen.add(j));
              if (border.size === 1) total[border.has(1) ? 0 : 1] += group.size;
            }
          });
          return total;
        }
        const controls = div("bar"),
          status = div("sq-players");
        const finish = main("Confirm score", () => {
          const [dark, light] = scores();
          done(
            !solo || dark > light ? 1 : 0,
            (dark > light ? "Black" : "White") +
              " wins by " +
              Math.abs(dark - light) +
              " · Area scoring with 6½ komi",
          );
        });
        const resume = btn("Keep playing", () => {
          passes = 0;
          scoring = false;
          dead.clear();
          render();
        });
        const pass = btn("Pass", () => {
          lockRules();
          turn = -turn;
          passes++;
          if (passes === 2) scoring = true;
          render();
        });
        let botTurn = false;
        function playWhite() {
          if (scoring || turn !== -1 || !board.isConnected) return;
          if (passes && number >= 20) {
            pass.onclick();
            return;
          }
          const ranked = [];
          for (let i = 0; i < count; i++) {
            if (state[i]) continue;
            const original = state.slice();
            state[i] = -1;
            let captured = 0,
              rescue = 0;
            for (const n of near[i]) {
              if (state[n] === 1) {
                const entry = edges(n);
                if (!entry.border.has(0)) {
                  for (const j of entry.group) state[j] = 0;
                  captured += entry.group.size;
                }
              } else if (state[n] === -1) {
                const group = edges(n, original).group;
                if (
                  [...group].every((k) =>
                    near[k].every((j) => j === i || original[j] !== 0),
                  )
                )
                  rescue += group.size;
              }
            }
            const liberties = new Set();
            for (const j of edges(i).group)
              for (const k of near[j]) if (!state[k]) liberties.add(k);
            if (liberties.size && !history.has(state.join(""))) {
              const weight =
                captured * 18 +
                rescue * 8 +
                Math.min(4, liberties.size) -
                (liberties.size === 1 ? 10 : 0) -
                (near[i].every((j) => state[j] === -1) ? 7 : 0) +
                rnd(100) / Math.max(12, l * 6);
              ranked.push({ i, weight });
            }
            state.splice(0, count, ...original);
          }
          ranked.sort((a, b) => b.weight - a.weight);
          if (!ranked.length || ranked[0].weight < 0) pass.onclick();
          else play(ranked[0].i);
        }
        function render() {
          ui.metric(size + " × " + size + " · " + number + " moves");
          const waiting = solo && turn === -1 && !scoring;
          board.inert = waiting;
          controls.inert = waiting;
          if (waiting && !botTurn) {
            botTurn = true;
            timers(() => {
              botTurn = false;
              playWhite();
            }, 360);
          }
          ui.tell(
            scoring
              ? "Mark agreed dead groups. Tap again to undo."
              : player() + (passes ? " · One pass" : ""),
          );
          controls.replaceChildren(
            ...(scoring
              ? [resume, finish]
              : [pass, small("Two passes end play · 6½ komi")]),
          );
          const counts = scoring ? scores() : captured;
          status.replaceChildren(
            ...counts.map((n, j) => {
              const stone = div("sq-stone " + (j ? "white" : "black"));
              return div(
                "sq-player" +
                  ((j === 0) === (turn === 1) && !scoring ? " sq-current" : ""),
                stone,
                title(color(j ? -1 : 1)),
                small(n + (scoring ? " points" : " captured")),
              );
            }),
          );
          cells.forEach((cell, i) => {
            cell.classList.toggle("sq-last", last === i);
            cell.classList.toggle("sq-dead", dead.has(i));
            cell.setAttribute(
              "aria-label",
              coord(i) +
                ", " +
                (state[i]
                  ? color(state[i]) + (dead.has(i) ? " marked dead" : " stone")
                  : "empty"),
            );
            if (Number(cell.dataset.stone) === state[i]) return;
            cell.dataset.stone = state[i];
            cell.replaceChildren();
            if (state[i])
              cell.append(
                div("sq-stone " + (state[i] === 1 ? "black" : "white")),
              );
          });
        }
        function play(i) {
          if (scoring) {
            if (!state[i]) return;
            const remove = !dead.has(i);
            for (const j of edges(i).group)
              if (remove) dead.add(j);
              else dead.delete(j);
            render();
            return;
          }
          if (state[i]) return;
          lockRules();
          const old = state.slice();
          state[i] = turn;
          let taken = 0;
          for (const j of near[i]) {
            if (state[j] !== -turn) continue;
            const { group, border } = edges(j);
            if (!border.has(0)) {
              for (const p of group) state[p] = 0;
              taken += group.size;
            }
          }
          const code = state.join(""),
            repeat = history.has(code);
          if (repeat || !edges(i).border.has(0)) {
            state.splice(0, count, ...old);
            ui.tell(
              repeat
                ? "That repeats a previous board. " + player() + "."
                : "That group would have no liberties. " + player() + ".",
            );
            buzz();
            return;
          }
          history.add(code);
          captured[turn === 1 ? 0 : 1] += taken;
          if (race && captured[turn === 1 ? 0 : 1] >= race) {
            done(
              1,
              color(turn) +
                " wins by capture on " +
                coord(i) +
                " · " +
                (number + 1) +
                " moves",
            );
            return;
          }
          turn = -turn;
          passes = 0;
          last = i;
          number++;
          tone(taken ? 530 : 335, 45);
          render();
        }
        const stars = [
          size === 9 ? 2 : 3,
          Math.floor(size / 2),
          size === 9 ? 6 : size - 4,
        ];
        for (let i = 0; i < count; i++) {
          const cell = btn("", () => play(i));
          const x = i % size,
            y = Math.floor(i / size);
          if (stars.includes(x) && stars.includes(y))
            cell.classList.add("sq-star");
          if (x === 0) cell.style.setProperty("--l", "50%");
          if (x === size - 1) cell.style.setProperty("--r", "50%");
          if (y === 0) cell.style.setProperty("--t", "50%");
          if (y === size - 1) cell.style.setProperty("--d", "50%");
          cell.onkeydown = (e) => {
            const next = adjacentSquare(i, size, e.key);
            if (next !== undefined) {
              e.preventDefault();
              cells[next].focus();
            }
          };
          board.append(cell);
          cells.push(cell);
        }
        body.append(
          status,
          board,
          controls,
          fold(
            "How to play",
            small(
              "Players place stones on intersections. Surround a group to capture it. Stones connect along the lines. Pass when done. Each stone and each enclosed empty point is worth one. White starts scoring with 6½ points.",
            ),
          ),
        );
        render();
        return;
      }
      if (name === "Backgammon") {
        const ui = tableSurface(body, "race", "Roll to start.");
        let game = { points: array(24, () => 0), bar: [0, 0], off: [0, 0] },
          turn = 0,
          dice = [],
          selected = null,
          available = [],
          moved = false;
        const layout =
          variant === "Nackgammon"
            ? [
                [0, 2],
                [1, 2],
                [11, 4],
                [16, 3],
                [18, 4],
              ]
            : variant === "Bear-off sprint" || variant === "Computer · race"
              ? [
                  [18, 4],
                  [19, 3],
                  [20, 3],
                  [21, 2],
                  [22, 2],
                  [23, 1],
                ]
              : [
                  [0, 2],
                  [11, 5],
                  [16, 3],
                  [18, 5],
                ];
        if (solo)
          body.append(
            small("You play Ivory. Onyx will roll and play its own turn."),
          );
        for (const [i, n] of layout) {
          game.points[i] = n;
          game.points[23 - i] = -n;
        }
        const side = (i) => (i === 0 ? "Ivory" : "Onyx");
        const sign = () => (turn === 0 ? 1 : -1);
        const index = (p) => (turn === 0 ? p : 23 - p);
        const own = (g, p) => g.points[index(p)] * sign();
        function moves(g, d) {
          const bar = g.bar[turn],
            allHome = !bar && array(18).every((i) => own(g, i) <= 0);
          const valid = [];
          for (let from = bar ? -1 : 0; from < (bar ? 0 : 24); from++) {
            if (from !== -1 && own(g, from) <= 0) continue;
            const to = from + d;
            if (to < 24 && own(g, to) < -1) continue;
            if (
              to >= 24 &&
              (!allHome || (to > 24 && array(from).some((i) => own(g, i) > 0)))
            )
              continue;
            valid.push({ from, to: Math.min(to, 24), d });
          }
          return valid;
        }
        function advance(g, m) {
          const copy = {
            points: g.points.slice(),
            bar: g.bar.slice(),
            off: g.off.slice(),
          };
          if (m.from < 0) copy.bar[turn]--;
          else copy.points[index(m.from)] -= sign();
          if (m.to === 24) copy.off[turn]++;
          else {
            if (own(copy, m.to) === -1) {
              copy.bar[1 - turn]++;
              copy.points[index(m.to)] = 0;
            }
            copy.points[index(m.to)] += sign();
          }
          return copy;
        }
        // Prefer complete rolls. If only one die can be used the larger is mandatory.
        function legalFirst() {
          const bestDepth = (g, roll) => {
            if (!roll.length) return 0;
            let best = 0;
            for (const d of new Set(roll)) {
              const tail = roll.slice();
              tail.splice(tail.indexOf(d), 1);
              for (const m of moves(g, d)) {
                best = Math.max(best, 1 + bestDepth(advance(g, m), tail));
                if (best === roll.length) return best;
              }
            }
            return best;
          };
          const choices = [];
          for (const d of new Set(dice)) {
            const tail = dice.slice();
            tail.splice(tail.indexOf(d), 1);
            for (const m of moves(game, d))
              choices.push({
                ...m,
                depth: 1 + bestDepth(advance(game, m), tail),
              });
          }
          const max = Math.max(0, ...choices.map((c) => c.depth));
          const high = Math.max(...choices.map((c) => c.d));
          return choices.filter(
            (c) => c.depth === max && (max !== 1 || c.d === high),
          );
        }
        function click(p) {
          const move = available.find((c) => c.from === selected && c.to === p);
          if (!move) {
            if (available.some((c) => c.from === p)) {
              selected = selected === p ? null : p;
              draw();
            }
            return;
          }
          game = advance(game, move);
          dice.splice(dice.indexOf(move.d), 1);
          moved = true;
          selected = null;
          tone(425, 65);
          if (game.off[turn] === 15) {
            done(
              solo && turn === 1 ? 0 : 1,
              side(turn) + " won · All 15 borne off",
            );
            return;
          }
          if (!dice.length) {
            turn = 1 - turn;
            moved = false;
          }
          refresh();
        }
        const players = div("sq-players"),
          board = div("sq-gammon"),
          controls = div("sq-bet"),
          rollDisplay = div("sq-roll");
        function refresh() {
          available = legalFirst();
          if (game.bar[turn] && available.length) selected = -1;
          draw();
          const waiting = solo && turn === 1;
          board.inert = waiting;
          controls.inert = waiting;
          if (waiting)
            timers(() => {
              if (!board.isConnected || turn !== 1) return;
              if (!dice.length) {
                roll.onclick();
                return;
              }
              if (!available.length) {
                pass.onclick();
                return;
              }
              const moves = available
                .map((m) => {
                  const after = advance(game, m);
                  const blocked = array(24).filter(
                    (i) => own(after, i) >= 2,
                  ).length;
                  const exposed = array(24).filter(
                    (i) => own(after, i) === 1,
                  ).length;
                  return {
                    m,
                    weight:
                      after.off[turn] * 12 +
                      after.bar[1 - turn] * 8 +
                      blocked * 2 -
                      exposed * 2 +
                      m.d +
                      rnd(60) / Math.max(6, l * 3),
                  };
                })
                .sort((a, b) => b.weight - a.weight);
              selected = moves[0].m.from;
              click(moves[0].m.to);
            }, 390);
        }
        const roll = main("Roll", () => {
          if (dice.length) return;
          lockRules();
          let a = 1 + rnd(6),
            b = 1 + rnd(6);
          dice = a === b ? [a, a, a, a] : [a, b];
          moved = false;
          tone(330, 85);
          refresh();
        });
        const pass = btn("End blocked turn", () => {
          dice = [];
          selected = null;
          moved = false;
          turn = 1 - turn;
          refresh();
        });
        const bear = main("Bear off", () => click(24));
        function draw() {
          const instructions = !dice.length
            ? "Roll the dice."
            : !available.length
              ? "No legal moves."
              : selected === -1
                ? "Re-enter a checker from the bar."
                : selected !== null
                  ? "Choose a highlighted destination."
                  : moved
                    ? "Play the remaining dice."
                    : "Choose a glowing stack.";
          ui.tell(instructions);
          ui.metric(side(turn) + " to play");
          players.replaceChildren(
            ...[0, 1].map((i) =>
              div(
                "sq-player" + (turn === i ? " sq-current" : ""),
                div("sq-stone " + (i ? "black" : "white")),
                title(side(i)),
                small(
                  game.off[i] +
                    " off · " +
                    game.bar[i] +
                    " bar · " +
                    (game.bar[i] * 25 +
                      game.points.reduce(
                        (sum, n, p) =>
                          sum + Math.max(0, i ? -n : n) * (i ? p + 1 : 24 - p),
                        0,
                      )) +
                    " pips",
                ),
              ),
            ),
          );
          const tiles = array(24, (k) => {
            const i = k < 12 ? k : 35 - k,
              p = index(i),
              n = game.points[i],
              count = Math.abs(n);
            const b = btn(
              "",
              () => click(p),
              "sq-point" + (k >= 12 ? " sq-bottom" : ""),
            );
            b.classList.toggle(
              "sq-eligible",
              available.some((c) => c.from === p),
            );
            b.classList.toggle("sq-picked", p === selected);
            b.classList.toggle(
              "sq-dest",
              available.some((c) => c.from === selected && c.to === p),
            );
            b.style.gridColumn = (k % 12) + 1 + (k % 12 >= 6 ? 1 : 0);
            b.style.gridRow = k < 12 ? 1 : 2;
            b.setAttribute(
              "aria-label",
              "Point " +
                (i + 1) +
                ", " +
                (n ? count + " " + side(n > 0 ? 0 : 1) : "empty"),
            );
            const stack = div("sq-stack");
            for (let j = 0; j < Math.min(5, count); j++)
              stack.append(
                div(
                  "sq-stone " + (n > 0 ? "white" : "black"),
                  count > 5 && j === 4 ? String(count) : "",
                ),
              );
            b.append(node("span", "sq-point-label", i + 1), stack);
            return b;
          });
          const bar = div("sq-bar");
          for (let t = 0; t < 2; t++)
            if (game.bar[t])
              bar.append(
                div("sq-stone " + (t ? "black" : "white"), String(game.bar[t])),
              );
          board.replaceChildren(...tiles, bar);
          rollDisplay.replaceChildren(
            ...dice.map((d) => {
              const die = div("sq-die");
              die.setAttribute("aria-label", "Die " + d);
              for (const p of [
                [4],
                [0, 8],
                [0, 4, 8],
                [0, 2, 6, 8],
                [0, 2, 4, 6, 8],
                [0, 2, 3, 5, 6, 8],
              ][d - 1]) {
                const dot = node("i");
                dot.style.gridArea =
                  1 + Math.floor(p / 3) + " / " + (1 + (p % 3));
                die.append(dot);
              }
              return die;
            }),
          );
          controls.replaceChildren(rollDisplay);
          if (!dice.length) controls.append(roll);
          else if (!available.length) controls.append(pass);
          else if (available.some((c) => c.from === selected && c.to === 24))
            controls.append(bear);
        }
        body.append(
          players,
          board,
          controls,
          fold(
            "Board directions",
            small(
              "Ivory moves from 1 toward 24, Onyx from 24 toward 1. Enter from the bar before moving other checkers. A single opposing checker is sent to the bar. Bring all checkers into the last six points before bearing off.",
            ),
          ),
        );
        refresh();
        return;
      }

      if (name === "Solitaire") {
        const ui = tableSurface(
          body,
          "solitaire",
          "Build each suit from ace to king.",
        );
        const suits = "♠♥♣♦",
          suit = (c) => Math.floor(c / 13),
          rank = (c) => c % 13,
          label = (c) =>
            ("A23456789TJQK"[rank(c)] === "T"
              ? "10"
              : "A23456789TJQK"[rank(c)]) + suits[suit(c)];
        const red = (c) => suit(c) % 2;
        const stock = shuffle(array(52));
        let state = {
            stock,
            waste: [],
            piles: array(7, (i) => stock.splice(0, i + 1)),
            down: variant === "Open deal" ? array(7, () => 0) : array(7),
            passes: 0,
            home: array(4, () => []),
          },
          chosen = null,
          moves = 0,
          draw = variant === "Draw three" || variant === "Three passes" ? 3 : 1;
        const passLimit =
          variant === "One pass"
            ? 1
            : variant === "Three passes"
              ? 3
              : Infinity;
        const undo = [];
        const field = div("sq-felt"),
          head = div("sq-stock"),
          tableau = div("sq-tableau");
        const revert = btn("Undo", () => {
          if (!undo.length) return;
          state = undo.pop();
          chosen = null;
          moves--;
          ui.tell("Last move undone.");
          render();
        });
        const hint = btn("Hint", suggest);
        const difficulty = btn(draw === 3 ? "Draw three" : "Draw one", () => {
          if (moves === 0) {
            draw = draw === 1 ? 3 : 1;
            difficulty.textContent = draw === 1 ? "Draw one" : "Draw three";
          }
        });
        const commit = () => {
          lockRules();
          undo.push({
            passes: state.passes,
            stock: state.stock.slice(),
            waste: state.waste.slice(),
            piles: state.piles.map((p) => p.slice()),
            down: state.down.slice(),
            home: state.home.map((p) => p.slice()),
          });
          if (undo.length > 120) undo.shift();
          moves++;
        };
        const sources = () => [...state.piles, ...state.home, state.waste];
        const source = (from, index) => ({
          from,
          index,
          cards: from.slice(index),
        });
        const legal = (pick, dest) => {
          if (
            !pick ||
            !dest ||
            pick.from === dest ||
            dest === state.waste ||
            !pick.cards.length
          )
            return false;
          const c = pick.cards[0],
            top = dest.at(-1),
            goal = state.home.indexOf(dest);
          if (goal >= 0)
            return (
              pick.cards.length === 1 &&
              suit(c) === goal &&
              rank(c) === dest.length
            );
          return top === undefined
            ? rank(c) === 12
            : red(c) !== red(top) && rank(c) + 1 === rank(top);
        };
        function move(pick, dest) {
          if (!legal(pick, dest)) return false;
          commit();
          pick.from.splice(pick.index);
          dest.push(...pick.cards);
          state.piles.forEach(
            (p, i) =>
              (state.down[i] = Math.max(
                0,
                Math.min(state.down[i], p.length - 1),
              )),
          );
          chosen = null;
          tone(440, 40);
          if (state.home.every((v) => v.length === 13)) {
            done(1, "All four suits · " + moves + " moves");
            return true;
          }
          ui.tell("Build each suit from ace to king.");
          render();
          return true;
        }
        function suggest() {
          const candidates = [];
          for (const pile of sources()) {
            const col = state.piles.indexOf(pile);
            if (!pile.length || state.home.includes(pile)) continue;
            for (
              let i = col < 0 ? pile.length - 1 : state.down[col];
              i < pile.length;
              i++
            ) {
              const pick = source(pile, i);
              for (const dest of [...state.home, ...state.piles]) {
                if (!legal(pick, dest)) continue;
                const home = state.home.includes(dest);
                if (!home && !dest.length && col >= 0 && i === 0) continue;
                const priority =
                  (col >= 0 && i === state.down[col] && i > 0 ? 4 : 0) +
                  (home ? 2 : 0) +
                  (col < 0 ? 1 : 0);
                candidates.push({ pick, dest, priority });
              }
            }
          }
          if (!candidates.length) {
            ui.tell(
              state.stock.length
                ? "Try drawing from the stock."
                : state.waste.length
                  ? "Recycle the waste, or move a foundation card."
                  : "Try undoing a move.",
            );
            return;
          }
          const { pick, dest } = candidates.sort(
            (a, b) => b.priority - a.priority,
          )[0];
          chosen = pick;
          ui.tell(
            "Try " +
              label(pick.cards[0]) +
              " on " +
              (state.home.includes(dest)
                ? suits[state.home.indexOf(dest)] + " foundation"
                : dest.length
                  ? label(dest.at(-1))
                  : "an empty column") +
              ".",
          );
          render();
        }
        const deal = () => {
          if (!state.stock.length && !state.waste.length) return;
          if (!state.stock.length && state.passes + 1 >= passLimit) {
            ui.tell(
              "No passes remain. Try moving cards on the table or undo your last play.",
            );
            return;
          }
          commit();
          if (!state.stock.length) {
            state.stock = state.waste.splice(0).reverse();
            state.passes++;
          } else
            for (let i = 0; i < draw && state.stock.length; i++)
              state.waste.push(state.stock.pop());
          chosen = null;
          render();
        };
        const suitNames = ["spades", "hearts", "clubs", "diamonds"];
        let drag = null;
        function startDrag(e, pick, b) {
          if (!e.isPrimary || e.button !== 0 || !pick) return;
          const rect = b.getBoundingClientRect();
          drag = {
            id: e.pointerId,
            pick,
            x: e.clientX,
            y: e.clientY,
            left: rect.left,
            top: rect.top,
            width: rect.width,
          };
          field.setPointerCapture(e.pointerId);
        }
        function targetAt(e) {
          const el = document
            .elementFromPoint(e.clientX, e.clientY)
            ?.closest("[data-stack]");
          return el && field.contains(el)
            ? sources()[Number(el.dataset.stack)]
            : null;
        }
        function clickCard(pick, stack) {
          if (chosen && move(chosen, stack)) return;
          if (pick && chosen?.from === stack && chosen.index === pick.index) {
            if (move(pick, state.home[suit(pick.cards[0])])) return;
            chosen = null;
          } else chosen = pick;
          ui.tell(
            chosen
              ? "Choose a highlighted stack or tap again to send home."
              : "Build each suit from ace to king.",
          );
          render();
        }
        function makeCard(c) {
          const b = div("sq-card-face" + (red(c) ? " sq-red" : ""));
          b.append(node("b", "", label(c)), node("i", "", suits[suit(c)]));
          return b;
        }
        function card(stack, i) {
          const c = stack[i],
            home = state.home.indexOf(stack),
            col = state.piles.indexOf(stack);
          const pick = c === undefined ? null : source(stack, i);
          const text =
            c == null
              ? home >= 0
                ? suits[home]
                : col >= 0
                  ? "K"
                  : ""
              : label(c);
          const b = btn(
            "",
            (e) => {
              if (!e.detail) clickCard(pick, stack);
            },
            "sq-card",
          );
          const slot =
            home >= 0
              ? suitNames[home] + " foundation"
              : col >= 0
                ? "column " + (col + 1)
                : "waste";
          b.dataset.stack = sources().indexOf(stack);
          b.setAttribute("aria-label", slot + ", " + (text || "empty"));
          if (pick) {
            b.append(makeCard(c));
            b.classList.toggle("sq-picked", !!chosen?.cards.includes(c));
            b.onpointerdown = (e) => startDrag(e, pick, b);
          } else {
            b.classList.add("sq-vacant");
            b.textContent = text;
            b.onclick = () => clickCard(null, stack);
          }
          b.classList.toggle(
            "sq-dest",
            i >= stack.length - 1 && legal(chosen, stack),
          );
          return b;
        }
        field.onpointermove = (e) => {
          if (!drag || e.pointerId !== drag.id) return;
          const dx = e.clientX - drag.x,
            dy = e.clientY - drag.y;
          if (!drag.ghost && Math.hypot(dx, dy) < 7) return;
          if (!drag.ghost) {
            drag.ghost = div("sq-ghost", ...drag.pick.cards.map(makeCard));
            drag.ghost.style.width = drag.width + "px";
            field.append(drag.ghost);
          }
          const rect = field.getBoundingClientRect();
          drag.ghost.style.left = drag.left - rect.left + dx + "px";
          drag.ghost.style.top = drag.top - rect.top + dy + "px";
          const dest = targetAt(e);
          if (drag.dest === dest) return;
          drag.dest = dest;
          for (const cell of field.querySelectorAll("[data-stack]"))
            cell.classList.toggle(
              "sq-drop",
              sources()[Number(cell.dataset.stack)] === dest &&
                legal(drag.pick, dest),
            );
        };
        function cancelDrag() {
          if (drag) drag.ghost?.remove();
          drag = null;
          for (const cell of field.querySelectorAll(".sq-drop"))
            cell.classList.remove("sq-drop");
        }
        field.onpointerup = (e) => {
          if (!drag || drag.id !== e.pointerId) return;
          const { pick, ghost } = drag;
          const dst = targetAt(e);
          cancelDrag();
          if (!ghost) clickCard(pick, pick.from);
          else if (!move(pick, dst)) {
            chosen = null;
            render();
          }
        };
        field.onpointercancel = cancelDrag;
        field.onlostpointercapture = cancelDrag;
        function render() {
          revert.disabled = !undo.length;
          difficulty.disabled = moves > 0 || variant !== "Classic";
          const count = state.home.reduce((n, v) => n + v.length, 0);
          ui.metric(
            count +
              " / 52 · " +
              moves +
              " moves" +
              (passLimit < Infinity
                ? " · pass " + (state.passes + 1) + " / " + passLimit
                : ""),
          );
          const deck = btn(state.stock.length || "↻", deal, "sq-card sq-deck");
          deck.setAttribute(
            "aria-label",
            state.stock.length
              ? "Draw from stock, " + state.stock.length + " remaining"
              : "Recycle waste",
          );
          deck.disabled = !state.waste.length && !state.stock.length;
          head.replaceChildren(
            deck,
            card(state.waste, state.waste.length - 1),
            div(""),
            ...state.home.map((stack) => card(stack, stack.length - 1)),
          );
          tableau.replaceChildren(
            ...state.piles.map((p, i) => {
              const col = div("sq-pile");
              col.dataset.stack = i;
              if (state.down[i])
                col.append(div("sq-back", String(state.down[i])));
              if (!p.length) col.append(card(p, 0));
              for (let j = state.down[i]; j < p.length; j++)
                col.append(card(p, j));
              return col;
            }),
          );
        }
        field.append(head, tableau);
        body.append(
          field,
          row(
            revert,
            hint,
            difficulty,
            btn("Bank score", () => {
              const total = state.home.reduce(
                (sum, pile) => sum + pile.length,
                0,
              );
              done(total, total + " cards banked in " + moves + " moves", 52);
            }),
          ),
          fold(
            "How to play",
            small(
              "Build columns in descending order, alternating colors. Only kings can start empty columns. Drag cards or select a run and tap a destination. Tap a card twice to move it onto its suit pile.",
            ),
          ),
        );
        render();
      }
    }

    const words = data.words.filter(Boolean);
    const phrases = [
      "STAND BY",
      "CALL AGAIN",
      "GOOD MORNING",
      "READ YOU FIVE",
      "SIGNAL IS CLEAR",
      "SLOW DOWN",
      "MEET AT NOON",
      "ALL STATIONS",
      "PLEASE REPEAT",
      "READY TO COPY",
      "MESSAGE RECEIVED",
      "KEY CHECK",
      "GO AHEAD",
      "HAVE A NICE DAY",
    ];
    const story = [
      "THE TRAIN ARRIVES AT DAWN",
      "A SMALL BOAT IS WAITING",
      "MEET ME BY THE OLD BRIDGE",
      "THE LIGHTHOUSE IS ON THE LEFT",
      "OPEN THE BLUE BOX",
      "THE MAP IS UNDER THE BOOK",
    ];
    const course = [
      "Rhythm",
      "Koch letters",
      "Alphabet",
      "Digits",
      "Punctuation",
      "Confusion pairs",
      "Words",
      "Callsigns",
      "Phrases",
      "Sentences",
      "Continuous audio",
      "Interference",
      "Conversations",
      "Timed transmission",
    ];
    const groups = [
      "ET",
      "KMUR",
      "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
      "0123456789",
      ".,?/=+@!:();-",
      "ANUDWS",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
      "",
    ];
    const scripted = [
      "CQ CQ DE SU1ABC K",
      "SU1ABC DE SU2XYZ K",
      "SU2XYZ UR RST 579 QTH CAIRO K",
      "R TNX 73 SK",
    ];
    let speed = 18,
      pitch = 620,
      gapSpeed = 13,
      delay = 2,
      repeats = 2,
      lessonSet = "KMURESNAPTLWI",
      paddles = false;
    function reviewFor(letter, send) {
      const records = log.filter(
        (a) =>
          a.signal === letter &&
          /Send|Echo|Rhythm|Transmit/i.test(a.drill) === send,
      );
      const run = records.findIndex((x) => x.correct === 0),
        wins = run < 0 ? records.length : run;
      return {
        letter,
        wins,
        due:
          (records[0]?.at || 0) +
          [60000, 4 * 3600000, ms, 3 * ms, 7 * ms, 15 * ms, 30 * ms][
            Math.min(6, wins)
          ],
      };
    }
    function signals(tab = "Learn") {
      if (tab === "Chat") {
        chat();
        return;
      }
      const area = stage("Morse studio", "signal"),
        all = Array.from(sequence),
        due = all
          .flatMap((c) => [reviewFor(c, false), reviewFor(c, true)])
          .filter((x) => x.due <= now());
      const menu = row(
        ...["Learn", "Practice", "Games", "Chat", "Progress"].map((k) =>
          btn(k, () => signals(k), tab === k ? "prime" : ""),
        ),
      );
      menu.classList.add("radio-mode");
      area.classList.add("signal-studio");
      area.append(menu);
      const cfg = fold(
        "Key and sound",
        row(
          title("Speed"),
          select(
            "WPM",
            array(33, (i) => i + 8),
            speed,
            (v) => (speed = +v),
          ),
          small("WPM"),
          title("Spacing"),
          select(
            "Farnsworth",
            array(33, (i) => i + 8),
            gapSpeed,
            (v) => (gapSpeed = +v),
          ),
        ),
        row(
          title("Pitch"),
          select(
            "Pitch",
            [440, 520, 620, 700, 800, 920],
            pitch,
            (v) => (pitch = +v),
          ),
          select(
            "Key",
            ["Straight key", "Paddles"],
            paddles ? "Paddles" : "Straight key",
            (v) => (paddles = v === "Paddles"),
          ),
        ),
      );
      area.append(cfg, keyboard());
      if (tab === "Learn") {
        area.append(
          div(
            "banner",
            over("Learning path"),
            heading("From rhythm to conversation"),
            row(
              main("Resume Koch", () => open("Morse")),
              btn("Daily Focus", () => host("focus", {})),
            ),
          ),
        );
        for (const [i, x] of course.entries()) {
          const modes = ["Listen", "Send", "Assess"];
          const passed = new Set(
            log
              .filter(
                (t) =>
                  t.topic === "Morse" &&
                  t.drill.endsWith(" · " + x) &&
                  t.correct === t.total,
              )
              .map((t) => t.drill),
          );
          const complete = modes.filter((m) =>
            passed.has(m + " · " + x),
          ).length;
          const courseStep = fold(
            "",
            row(
              ...modes.map((mode) => {
                const launch = btn(mode, () =>
                  signalRound(mode + " · " + x, i),
                );
                if (passed.has(mode + " · " + x))
                  launch.classList.add("finished-mode");
                return launch;
              }),
            ),
          );
          courseStep.classList.add("signal-lesson");
          courseStep.firstElementChild.replaceChildren(
            node("span", "lesson-ordinal", String(i + 1).padStart(2, "0")),
            title(x),
            small(complete + " / 3"),
          );
          if (complete === 3) courseStep.classList.add("passed");
          area.append(courseStep);
        }
      } else if (tab === "Practice") {
        const letters = input("Letters and numbers", lessonSet);
        letters.maxLength = 32;
        area.append(
          div(
            "surface",
            over(
              due.length +
                " reviews · about " +
                Math.ceil(due.length / 8) +
                " min",
            ),
            row(
              main("Receive", () => signalRound("Receive")),
              btn("Send", () => signalRound("Send")),
              btn("A / N", () => signalRound("Listen · Confusion pairs", 5)),
            ),
          ),
          div(
            "surface",
            heading("Background lesson"),
            small(
              "Listen, recall, then hear the answer. Save a private track to Music for offline playback or Daily Focus.",
            ),
            letters,
            row(
              title("Recall delay"),
              select(
                "Recall delay in seconds",
                [1, 2, 3, 4, 5, 6],
                delay,
                (v) => (delay = +v),
              ),
              title("Repeats"),
              select("Repetitions", [1, 2, 3], repeats, (v) => (repeats = +v)),
            ),
            main("Save lesson to Music", async (e) => {
              const b = e.currentTarget;
              lessonSet = letters.value.toUpperCase().replace(/[^A-Z0-9]/g, "");
              if (!lessonSet) return;
              b.disabled = true;
              try {
                await api("audio", {
                  name: lessonSet,
                  ply: speed,
                  increment: delay,
                  minutes: repeats,
                });
                b.textContent = "Saved to Music";
                area.append(btn("Open Music", () => host("music", {})));
              } catch {
                toast("Unlock Music and reconnect to save the lesson.");
                b.disabled = false;
              }
            }),
          ),
        );
      } else if (tab === "Games")
        area.append(
          div(
            "cards",
            ...games.map((g, i) =>
              tile(
                g,
                [
                  "◷",
                  "≈",
                  "♡",
                  "↓",
                  "♫",
                  "∞",
                  "✉",
                  "◆",
                  "↗",
                  "〰",
                  "☀",
                  "◎",
                  "▥",
                  "⇄",
                ][i],
              ),
            ),
          ),
        );
      else {
        for (const send of [false, true]) {
          const records = log.filter(
              (x) =>
                x.topic === "Morse" &&
                /Send|Echo|Rhythm|Transmit/i.test(x.drill) === send,
            ),
            len = records.reduce((n, x) => n + x.total, 0);
          const wpm = records.filter(
            (x) =>
              x.drill === (send ? "Send" : "Receive") &&
              x.correct &&
              x.millis > 0,
          );
          area.append(
            heading(send ? "Sending" : "Receiving"),
            small(
              (len
                ? Math.round(
                    (records.reduce((n, x) => n + x.correct, 0) / len) * 100,
                  ) + "% correct"
                : "Start a lesson") +
                (wpm.length
                  ? " · " +
                    (
                      (12000 * wpm.length) /
                      wpm.reduce((n, x) => n + x.millis, 0)
                    ).toFixed(1) +
                    " effective WPM"
                  : ""),
            ),
            div(
              "heat",
              ...all.map((c) => {
                const x = reviewFor(c, send),
                  el = node("span", "", c);
                if (x.wins)
                  el.style.background =
                    "rgba(240,156,68," +
                    Math.min(1, 0.22 + x.wins * 0.12) +
                    ")";
                el.title = x.wins + " correct in a row";
                return el;
              }),
            ),
          );
        }
      }
    }
    let coolSignal = false;
    function signalRound(name, idx = -1) {
      const area = stage(name, "signal", () =>
        signals(games.includes(name) ? "Games" : "Practice"),
      );
      const game = games.includes(name),
        sending =
          name.startsWith("Send") || ["Echo", "Rhythm Match"].includes(name),
        silent = name === "Silent Mode",
        light = name === "Light Signals",
        rush = name === "Signal Rush" || idx === 13,
        duel = name === "Household Duel";
      let start = now(),
        turn = start,
        targets = "",
        hits = 0,
        total = 0,
        lives = 3,
        chain = "",
        round = 0,
        nextAt = 0,
        locked = false,
        ended = false,
        paused = false,
        seq = 0,
        duelState,
        interference = idx === 11,
        rate = speed;
      const adjustable = game && !duel && name !== "Daily Cipher";
      const tiers = ["Guided", "Adaptive", "Field", "Expert"];
      let tier = 1,
        streak = 0,
        best = 0,
        corrected = 0;
      const misses = new Map();
      const call = () =>
        pick(["SU", "ZS", "K", "ON", "VK"]) +
        rnd(10) +
        pick(groups[2]) +
        pick(groups[2]);
      const from = call(),
        to = call();
      const exchange = [
        "CQ DE " + from + " K",
        from + " DE " + to + " K",
        to +
          " RST " +
          pick(["579", "599", "459", "559"]) +
          " QTH " +
          pick(["CAIRO", "ROME", "TOKYO", "LIMA"]) +
          " K",
        "R TNX " + from + " 73 SK",
      ];
      const contrasts = [
        "AN",
        "DU",
        "KG",
        "WR",
        "IQ",
        "SV",
        "BM",
        "HL",
        "26",
        "79",
        "ZE",
        "PO",
        "JT",
      ];
      const pair = () => {
        const weak = chooseLetter();
        const group =
          contrasts.find((x) => x.includes(weak)) || pick(contrasts);
        return pick(group);
      };
      const card = div("surface signal-rig"),
        hud = div("bar apart"),
        lamp = cue("·"),
        trace = div("trace"),
        reply = input("Your answer"),
        tip = small(""),
        guide = small(""),
        tools = row(),
        actions = row(),
        sendKey = main("Check", check);
      const mainKey = btn("Hold to send", () => {}, "key signal-piston");
      mainKey.setAttribute("aria-keyshortcuts", "Space");
      const stamps = div("signal-outcomes"),
        transmission = div("signal-transmission"),
        station = div("signal-station", lamp, trace),
        timerBar = progress(0),
        historyTape = div("signal-log"),
        channel = over(""),
        dial = div("signal-dial"),
        themeKey = btn(
          "Amber",
          () => {
            coolSignal = !coolSignal;
            applyTheme();
          },
          "signal-skin",
        );
      const countdown = rush || duel || name === "Falling Letters";
      const mission =
        name === "Operator Simulator" ||
        name === "Hidden Message" ||
        idx === 12;
      const ceiling =
        name === "Daily Cipher"
          ? 1
          : name === "Operator Simulator"
            ? 4
            : name === "Hidden Message"
              ? story.length
              : 12;
      let activeRound = false,
        wave = [];
      function applyTheme() {
        card.dataset.cool = String(coolSignal);
        themeKey.textContent = coolSignal ? "Ice" : "Amber";
        themeKey.setAttribute(
          "aria-label",
          "Signal color · " + themeKey.textContent,
        );
      }
      applyTheme();
      tip.setAttribute("role", "status");
      guide.classList.add("signal-tip");
      reply.spellcheck = false;
      reply.setAttribute("autocorrect", "off");
      reply.setAttribute("inputmode", "text");
      timerBar.classList.add("signal-meter");
      timerBar.setAttribute(
        "aria-label",
        countdown ? "Time remaining" : "Round progress",
      );
      const dialTop = div("bar apart", channel, themeKey);
      applyDial();
      function applyDial() {
        channel.textContent =
          (sending ? "TX" : "RX") +
          "  ·  " +
          (silent ? "Haptic" : light ? "Optical" : pitch + " Hz");
        dial.replaceChildren(
          ...array(32, (i) =>
            node("i", i < Math.round((rate * 32) / 40) ? "active" : ""),
          ),
        );
        dial.setAttribute("aria-hidden", "true");
      }
      if (name === "Falling Letters") station.classList.add("signal-fall");
      if (name === "Signal Match") actions.classList.add("signal-match");
      if (mission) card.classList.add("signal-mission");
      if (light) station.classList.add("optical");
      if (silent) station.classList.add("silent");
      const signalHelp = over("F · dot    J · dash    Space · key");
      signalHelp.classList.add("signal-help");
      const endWave = () => {
        seq++;
        running = false;
        for (const stop of wave.splice(0)) stop?.();
        lamp.classList.remove("lit");
      };
      onLeave(() => {
        ended = true;
        endWave();
        stopTone?.();
      });
      const unit = () => 1200 / rate;
      const codes = (s) => Array.from(s, (c) => morse[c] || "/").join(" ");
      const chooseLetter = () => {
        const due = Array.from(sequence, (c) => reviewFor(c, sending)).sort(
          (a, b) => a.due - b.due,
        );
        return pick(due.slice(0, 6)).letter;
      };
      function target() {
        if (
          adjustable &&
          !mission &&
          !["Memory Chain", "Rhythm Match"].includes(name)
        ) {
          const repair = [...misses].find(([, at]) => at <= round);
          if (repair && (round + 1) % 3 === 0) return repair[0];
          if (tier === 0) return pick(groups[1]);
          if (
            tier >= 2 &&
            name !== "Signal Match" &&
            name !== "Falling Letters"
          ) {
            if (tier === 3 && round % 4 === 3) return call();
            return array(2 + Number(tier === 3), pair).join("");
          }
          if (tier >= 2 || round % 3 === 2) return pair();
        }
        if (idx >= 0 && groups[idx]) return pick(groups[idx]);
        if (idx === 6) return pick(words);
        if (idx === 7)
          return (
            pick(["SU", "K", "EA", "G", "JA", "VK"]) +
            rnd(10) +
            pick(groups[2]) +
            pick(groups[2])
          );
        if (idx === 8) return pick(phrases);
        if (idx === 9) return pick(story);
        if (idx === 10) return shuffle(words).slice(0, 8).join(" ");
        if (idx === 11 || idx === 13) return pick(words);
        if (name === "Hidden Message") return story[round % story.length];
        if (idx === 12 || name === "Operator Simulator")
          return (tier >= 2 ? exchange : scripted)[round % 4];
        if (name === "Daily Cipher")
          return words[Math.floor(now() / ms) % words.length];
        if (name === "Memory Chain") {
          chain += tier >= 2 ? pair() : pick(tier ? groups[2] : groups[1]);
          return chain;
        }
        if (name === "Rhythm Match" && tier >= 2)
          return tier === 3 ? call() : pick(words);
        if (name === "Rhythm Match")
          return pick(["SOS", "PARIS", "CQ", "73", "TEST"]);
        return chooseLetter();
      }
      let tokens = [],
        since = 0,
        down = false,
        up = 0,
        stopTone,
        code = "",
        letters = "",
        running = false;
      function bar(ms, space = false) {
        const p = node("i", space ? "gap" : "");
        p.style.width = Math.max(3, Math.min(68, (ms / unit()) * 12)) + "px";
        trace.append(p);
        while (trace.children.length > 64) trace.firstChild.remove();
      }
      function speak(text, own = false) {
        if (down || ended || (own && !tokens.length)) return;
        endWave();
        const token = ++seq;
        trace.replaceChildren();
        const spacing = Math.max(unit(), 1200 / gapSpeed);
        let t = 40;
        const step = (length, space) => {
          const at = t;
          t += length;
          if (!space && !silent && !light) wave.push(tone(pitch, length, at));
          timers(() => {
            if (seq !== token || ended) return;
            if (!silent) {
              bar(length, space);
              lamp.classList.toggle("lit", !space);
            }
            if (!space && silent) {
              if (!navigator.vibrate?.(Math.round(length)) && mobile)
                host("buzz", { n: Math.round(length) });
            }
          }, at);
        };
        if (own) tokens.forEach(([d, space]) => step(d, space));
        else
          for (const [i, c] of Array.from(text).entries()) {
            if (c === " ") continue;
            for (const sym of morse[c] || "") {
              step(sym === "." ? unit() : 3 * unit(), false);
              step(unit(), true);
            }
            step(
              Math.max(0, (text[i + 1] === " " ? 7 : 3) * spacing - unit()),
              true,
            );
          }
        timers(() => {
          if (token === seq) {
            lamp.classList.remove("lit");
            running = false;
          }
        }, t);
        if (interference)
          for (let j = 50; j < t; j += 225)
            wave.push(tone(pick([240, 1000]), 60, j));
        running = true;
      }
      const decode = () =>
        Object.keys(morse).find((k) => morse[k] === code) || "?";
      function translated() {
        reply.value = (letters + (code ? decode() : "")).trim();
        lamp.textContent = code || (name === "Echo" ? "Echo" : targets);
        if (name !== "Echo") transmission.textContent = targets;
      }
      function flush() {
        if (code) {
          letters += decode();
          code = "";
        }
        translated();
      }
      function push() {
        if (!activeRound || down || ended || locked || pauseStarted) return;
        if (running) trace.replaceChildren();
        endWave();
        lamp.classList.add("lit");
        down = true;
        since = now();
        if (up) {
          const d = since - up;
          if (d > 2 * unit()) flush();
          if (d > 5.5 * unit() && !letters.endsWith(" ")) letters += " ";
          tokens.push([d, true]);
          bar(d, true);
          guide.textContent =
            "Gap " +
            Math.round(d) +
            " ms · " +
            (d / unit()).toFixed(1) +
            " units";
        }
        stopTone = tone(pitch, 12000);
        buzz();
        mainKey.classList.add("on");
      }
      function lift(exact) {
        if (!down) return;
        down = false;
        stopTone?.();
        mainKey.classList.remove("on");
        lamp.classList.remove("lit");
        up = now();
        const d = exact || up - since,
          sym = d < 2 * unit() ? "." : "-";
        tokens.push([d, false]);
        bar(d);
        code += sym;
        translated();
        tip.textContent =
          (sym === "." ? "Dot" : "Dash") +
          " · " +
          Math.round(d) +
          " ms · target " +
          Math.round(unit() * (sym === "." ? 1 : 3)) +
          " ms";
        const saved = up;
        timers(() => {
          if (!down && !ended && !locked && up === saved) flush();
        }, unit() * 2.5);
      }
      function paddle(d) {
        if (!down) {
          push();
          timers(() => lift(d), d);
        }
      }
      function tick() {
        if (ended || !activeRound) return;
        let left = Math.ceil(60 - (now() - start) / 1000);
        if (duel) left = duelState?.left ?? 60;
        if (countdown) {
          timerBar.value = cap((left * 100) / 60, 0, 100);
        } else {
          timerBar.max = ceiling;
          timerBar.value = game && name !== "Survival" ? total : total % 12;
        }
        hud.replaceChildren(
          over(rate + " WPM"),
          title(hits + " / " + total),
          small(
            duel
              ? "Rival " + (duelState?.rival || 0) + " · " + left + " s"
              : rush
                ? left + " s"
                : name === "Survival"
                  ? "♥".repeat(lives)
                  : game
                    ? "Round " + Math.min(ceiling, round + 1) + " / " + ceiling
                    : "Practice",
          ),
        );
        if ((rush || duel) && left <= 0) finish();
        if (name === "Falling Letters" && !locked) {
          const p = cap(
            (now() - turn) / Math.max(1900, 9500 - tier * 1500 - round * 260),
            0,
            1,
          );
          timerBar.value = 100 * (1 - p);
          lamp.style.transform = "translateY(" + p * 78 + "px)";
          if (p >= 1) check();
        }
      }
      function finish() {
        if (ended) return;
        ended = true;
        endWave();
        stopTone?.();
        outcome(
          name,
          hits,
          Math.max(total, hits, 1),
          start,
          [
            rate + " WPM",
            "Best run " + best,
            corrected + " recovered",
            ...[...misses.keys()].slice(0, 3).map((x) => x + " " + codes(x)),
          ]
            .join(" · ")
            .slice(0, 140),
          () => signalRound(name, idx),
          "Morse",
          Math.min(30, Math.max(1, Math.round(rate / 2))),
        );
      }
      function prepare() {
        if (ended || !card.isConnected) return;
        activeRound = true;
        applyDial();
        turn = now();
        locked = false;
        up = 0;
        tokens = [];
        letters = "";
        code = "";
        tip.textContent = "";
        guide.textContent = "";
        targets = duel ? duelState.signal : target();
        card.removeAttribute("data-answer");
        transmission.replaceChildren();
        if (name === "Memory Chain") {
          transmission.append(
            over("Chain · " + chain.length),
            ...Array.from(chain, () => node("i", "signal-link")),
          );
        } else if (name === "Hidden Message") {
          transmission.append(
            ...targets
              .split(" ")
              .map((w) => node("span", "", "·".repeat(w.length))),
          );
        } else if (name === "Operator Simulator" || idx === 12) {
          transmission.textContent = [
            "Call",
            "Response",
            "Signal report",
            "Sign off",
          ][round % 4];
        } else if (name === "Speed Ladder") {
          transmission.textContent =
            "Next speed · " + Math.min(40, rate + 2) + " WPM";
        } else if (name === "Daily Cipher") {
          transmission.textContent =
            "One word · " + targets.length + " letters";
        } else if (sending && name !== "Echo") {
          transmission.textContent = targets;
        }
        trace.replaceChildren();
        reply.placeholder = sending ? "Live translation" : "Your answer";
        reply.value = "";
        reply.disabled = false;
        sendKey.disabled = false;
        lamp.textContent =
          name === "Falling Letters"
            ? codes(targets)
            : sending && name !== "Echo"
              ? "·"
              : light
                ? "◉"
                : silent
                  ? "Vibration"
                  : "Listen";
        if (name === "Signal Match") {
          actions.replaceChildren(
            ...shuffle([
              targets,
              ...shuffle(
                [...new Set(groups[2] + groups[3] + sequence)].filter(
                  (x) => x !== targets && morse[x],
                ),
              )
                .sort((a, b) => {
                  const distance = (x) => {
                    const signal = morse[x],
                      code = morse[targets];
                    let diff = Math.abs(signal.length - code.length);
                    for (
                      let i = 0;
                      i < Math.min(signal.length, code.length);
                      i++
                    )
                      diff += Number(signal[i] !== code[i]);
                    return diff;
                  };
                  return tier ? distance(a) - distance(b) : 0;
                })
                .slice(0, tier === 3 ? 5 : tier ? 3 : 1),
            ]).map((x) =>
              btn(x, () => {
                reply.value = x;
                check();
              }),
            ),
          );
        }
        if (!sending || ["Echo", "Rhythm Match"].includes(name)) speak(targets);
        else {
          trace.replaceChildren();
          guide.textContent = codes(targets);
        }
        if (!sending && !mobile && name !== "Signal Match")
          reply.focus({ preventScroll: true });
        tick();
      }
      async function check() {
        if (ended || locked || !targets || down) return;
        locked = true;
        endWave();
        reply.disabled = true;
        sendKey.disabled = true;
        const translatedCorrect = reply.value.trim().toUpperCase() === targets;
        let rhythm = "";
        if (name === "Rhythm Match" && tokens.length) {
          // Grade the non-gap key durations relative to the selected speed.
          // A correct symbol still counts even while the player is learning rhythm.
          const marks = tokens.filter(([, space]) => !space);
          const error = marks.reduce((sum, [value]) => {
            const intended = unit() * (value < 2 * unit() ? 1 : 3);
            return sum + Math.abs(value - intended) / intended;
          }, 0);
          rhythm =
            " · Timing " +
            Math.round(100 * cap(1 - error / Math.max(1, marks.length), 0, 1)) +
            "%";
        }
        const ok = translatedCorrect;
        if (ok) {
          if (misses.delete(targets)) corrected++;
          best = Math.max(best, ++streak);
        } else {
          streak = 0;
          misses.set(targets, round + 2);
        }
        if (adjustable && tier === 1 && name !== "Speed Ladder") {
          rate = cap(
            rate + (!ok ? -2 : streak % 3 === 0 ? 2 : 0),
            Math.max(5, speed - 6),
            Math.min(40, speed + 10),
          );
        }
        total++;
        card.dataset.answer = ok ? "pass" : "miss";
        const stamp = node("i", ok ? "pass" : "miss", ok ? "✓" : "×");
        stamp.title = targets;
        stamps.append(stamp);
        if (stamps.children.length > 12) stamps.firstChild.remove();
        if (mission) {
          historyTape.prepend(
            div(
              "signal-entry",
              over(String(total).padStart(2, "0")),
              title(targets),
              stamp.cloneNode(true),
            ),
          );
          if (historyTape.children.length > 4) historyTape.lastChild.remove();
        }
        if (ok) hits++;
        else if (name === "Survival") lives--;
        if (!game || (targets.length === 1 && name !== "Household Duel"))
          save(
            "Morse",
            game ? "Review · " + name : name,
            +ok,
            1,
            turn,
            targets,
            targets.length === 1 ? targets : "",
            Math.min(30, Math.round(rate / 2)),
          );
        tip.textContent =
          (ok ? "Correct · " : "Answer · ") +
          targets +
          "   " +
          codes(targets) +
          rhythm;
        if (!ok) {
          const actual = reply.value.trim().toUpperCase();
          const p = [...targets].findIndex((c, i) => actual[i] !== c);
          if (p >= 0 && morse[actual[p]] && morse[targets[p]])
            guide.textContent =
              "At " +
              (p + 1) +
              " you sent " +
              actual[p] +
              " " +
              morse[actual[p]] +
              " · expected " +
              targets[p] +
              " " +
              morse[targets[p]];
          else if (actual.length > targets.length)
            guide.textContent = "An extra character followed the signal.";
        }
        if (ok && !silent && !light) tone(870, 90);
        else if (!ok) buzz(75);
        if (duel) {
          try {
            duelState = await api("answer", {
              id: duelState.id,
              ply: duelState.score,
              move: reply.value.toUpperCase(),
            });
            if (ended || !card.isConnected) return;
            hits = duelState.score;
          } catch {
            tip.textContent = "Duel ended";
            return;
          }
        }
        round++;
        tick();
        if (ended) return;
        if (name === "Speed Ladder") rate = cap(rate + (ok ? 2 : -2), 8, 40);
        if (name === "Memory Chain" && !ok) chain = "";
        if (
          (name === "Survival" && lives <= 0) ||
          name === "Daily Cipher" ||
          (name === "Hidden Message" && round >= story.length) ||
          (name === "Operator Simulator" && round >= 4) ||
          (game && !rush && !duel && name !== "Survival" && round >= 12)
        ) {
          timers(finish, 850);
          return;
        }
        if (!game && !rush) {
          sendKey.disabled = true;
          actions.replaceChildren(
            main("Next", () => {
              actions.replaceChildren();
              prepare();
            }),
          );
          return;
        }
        if (adjustable && !countdown && !ok) {
          actions.replaceChildren(
            btn("Replay answer", () => speak(targets)),
            main("Continue", () => {
              endWave();
              actions.replaceChildren();
              prepare();
            }),
          );
          return;
        }
        timers(prepare, mission || rhythm ? 1500 : ok ? 460 : 1100);
      }
      onGameKey((e) => {
        if (!activeRound || ended || !sending) return;
        if (e.code === "Space") {
          if (!e.repeat) push();
          return true;
        }
        if (["KeyF", "KeyJ"].includes(e.code)) {
          if (!e.repeat) paddle(unit() * (e.code === "KeyF" ? 1 : 3));
          return true;
        }
      });
      const keyUp = (e) => {
        if (
          e.code === "Space" &&
          activeRound &&
          sending &&
          down &&
          pointer === null
        )
          lift();
      };
      window.addEventListener("keyup", keyUp);
      onLeave(() => window.removeEventListener("keyup", keyUp));
      let pointer = null;
      mainKey.onpointerdown = (e) => {
        if (pointer !== null || e.button !== 0 || down || ended || locked)
          return;
        e.preventDefault();
        pointer = e.pointerId;
        mainKey.setPointerCapture(pointer);
        push();
      };
      mainKey.onpointerup =
        mainKey.onpointercancel =
        mainKey.onlostpointercapture =
          (e) => {
            if (pointer !== e.pointerId) return;
            pointer = null;
            lift();
          };
      mainKey.oncontextmenu = (e) => e.preventDefault();
      const release = () => {
        pointer = null;
        lift();
      };
      window.addEventListener("blur", release);
      close.push(() => window.removeEventListener("blur", release));
      reply.onkeydown = (e) => {
        if (e.key === "Enter") check();
      };
      reply.autocapitalize = "characters";
      area.append(card, keyboard());
      const startLesson = async () => {
        start = now();
        if (adjustable) {
          rate = cap(speed + [-4, 0, 3, 6][tier], 5, 40);
          if (tier === 3 && !silent && !light && !sending) interference = true;
        }
        card.replaceChildren(
          dialTop,
          dial,
          hud,
          timerBar,
          transmission,
          station,
          tools,
        );
        if ((!game && !rush) || name === "Survival") timerBar.hidden = true;
        if (
          silent &&
          !navigator.vibrate &&
          (!mobile || /Windows/i.test(navigator.userAgent))
        ) {
          tip.textContent = "Vibration unavailable on this device.";
          card.append(tip);
          return;
        }
        tools.append(
          btn("Replay", () => {
            if (!running && targets) speak(targets);
          }),
        );
        if (sending) {
          if (paddles)
            card.append(
              row(
                btn("·", () => paddle(unit()), "key wide"),
                btn("—", () => paddle(3 * unit()), "key wide"),
              ),
            );
          else card.append(mainKey);
          tools.append(
            btn("My rhythm", () => speak("", true)),
            btn("Clear", () => {
              if (locked || down) return;
              endWave();
              up = 0;
              tip.textContent = "";
              letters = code = "";
              tokens = [];
              trace.replaceChildren();
              translated();
            }),
          );
          if (!mobile) card.append(signalHelp);
          reply.readOnly = true;
        }
        if (name !== "Signal Match") card.append(row(reply, sendKey));
        card.append(actions, tip, guide, stamps);
        if (mission) card.append(historyTape);
        if (!game)
          card.append(
            fold(
              "Code guide",
              small(
                Array.from(sequence, (c) => c + " " + morse[c]).join("   "),
              ),
              small(
                "A rises from short to long. N reverses it. Space keys the signal. F and J tap a dot or dash.",
              ),
            ),
          );
        if (duel) {
          let polling = false;
          const poll = async () => {
            if (polling || ended) return;
            polling = true;
            try {
              const state = await api("duel");
              if (!card.isConnected) return;
              if (state.waiting) {
                lamp.textContent = "Waiting for another player…";
                return;
              }
              if (!duelState) {
                duelState = state;
                prepare();
              } else duelState = state;
            } catch {
              tip.textContent = "Duel unavailable";
            } finally {
              polling = false;
            }
          };
          close.push(() => {
            void api("leave").catch(() => {});
          });
          timers(poll, 1400, true);
          await poll();
        } else prepare();
        if (!ended) timers(tick, name === "Falling Letters" ? 90 : 250, true);
      };
      const intro = div("signal-preview", ...array(32, (i) => node("i", "")));
      intro.setAttribute("aria-hidden", "true");
      card.append(
        dialTop,
        dial,
        intro,
        heading(name),
        small(
          name === "Falling Letters"
            ? "Decode each falling signal before it hits the line."
            : name === "Light Signals"
              ? "Read each flash. Short means dot and long means dash."
              : name === "Signal Match"
                ? "Listen, then choose the matching letter."
                : name === "Signal Rush"
                  ? "Decode as many signals as you can in 60 seconds."
                  : name === "Survival"
                    ? "Keep decoding until you miss three signals."
                    : name === "Speed Ladder"
                      ? "Each correct answer takes you up two words per minute."
                      : name === "Operator Simulator"
                        ? "Copy both sides of a four-part radio exchange."
                        : name === "Hidden Message"
                          ? "Decode the message one line at a time."
                          : name === "Daily Cipher"
                            ? "One word. One attempt. A different signal each day."
                            : name === "Echo"
                              ? "Repeat the signal by sound using the key."
                              : name === "Rhythm Match"
                                ? "Listen, then match each dot, dash and gap."
                                : sending
                                  ? "Hold the key or use Space. F and J tap a dot or dash."
                                  : duel
                                    ? "Open Household Duel on a second account. Race for one minute."
                                    : silent
                                      ? "Read the vibration and enter the letter."
                                      : name === "Memory Chain"
                                        ? "Repeat the entire growing sequence."
                                        : "Listen and type what you hear.",
        ),
        ...(!adjustable
          ? []
          : [
              select("Challenge level", tiers, tiers[tier], (x) => {
                tier = tiers.indexOf(x);
              }),
              small(
                "Guided slows down. Adaptive learns from misses and raises speed on a streak. Field adds tougher groups. Expert increases speed and adds interference to audio reception.",
              ),
            ]),
        main("Begin", startLesson),
      );
    }

    const app = {
      wire,
      back() {
        if (pauseStarted) return unfreeze(true);
        if (wire.back()) return;
        root.querySelector('button[aria-label="Return to practice"]')?.click();
      },
      update(list, progress) {
        log = list;
        profile = progress || profile;
        if (
          !current &&
          active &&
          !(page === "Explore" && root.querySelector(".game-search"))
        )
          home(page);
      },
      resume(name) {
        if (
          typeof name === "string" &&
          name.length < 80 &&
          name !== "Radio practice"
        )
          open(name);
      },
      go(name) {
        const restoring = !active;
        active = !!name;
        if (
          restoring &&
          active &&
          current === "Morse chat" &&
          name === "Home"
        ) {
          page = name;
          return;
        }
        if (active) home(name);
        else {
          leaveSurface();
          clear();
          current = "";
          page = "";
        }
      },
      destroy() {
        active = false;
        leaveSurface();
        clear();
        pausedGames.clear();
        wire.destroy();
        requests.clear();
      },
    };
    home();
    return app;
  };
  if (mobile) mobile.postMessage(JSON.stringify({ type: "ready" }));
})();
