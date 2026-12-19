// Readiness is independent of league identity, saved settings and lobby login.
// The bridge also withdraws an active entry on leaving the room or joining a game.
window.FreePlayUI = function mountFreePlay(prepare, context) {
  "use strict";
  context ??= () => 0;
  const el = id => document.getElementById("free-" + id);
  const {text,locale} = window.BngLocale;
  const panel = el("play"), form = el("form");
  function updateChoice() {
    el("choice").textContent = el("schemes").value.trim() || text("Alle Schemes");
  }
  el("schemes").addEventListener("input",updateChoice);
  // Use the same loadable profiles as game setup. Keep the catalogue local.
  const picker = el("local");
  let revision = 0;
  async function localRules() {
    const request = ++revision;
    picker.hidden = true;
    if (!panel.open || !el("options").open) return;
    try {
      const library = await window.go.main.Bridge.LibraryRules();
      if (revision !== request || library?.error || library?.problem) return;
      const bases = new Set((library.defaults || []).map(rule => rule.profile));
      const preset = new Map([["bng","BnG"],["roper","Roper"],["free","WORMS"]]);
      const names = new Set([...bases].map(base => preset.get(base) || base));
      for (const rule of library.items || []) if (bases.has(rule.profile)) names.add(rule.name);
      const usable = [...names].filter(name => typeof name === "string" && name.length <= 48 &&
        !/[,<>@;\\]|:\/\/|www\.|\.\./iu.test(name));
      picker.replaceChildren(picker.options[0], ...usable.map(name => new Option(name,name)));
      picker.value = "";
      picker.hidden = !usable.length;
    } catch { /* Manual choices work without an installed game. */ }
  }
  el("options").addEventListener("toggle",localRules);
  panel.addEventListener("toggle",localRules);
  window.addEventListener("library:rules",localRules);
  picker.addEventListener("change",() => {
    const field = el("schemes");
    const items = field.value.split(",").map(s => s.trim()).filter(Boolean);
    const label = picker.value;
    picker.value = "";
    if (!label || items.some(item => item.toLowerCase() === label.toLowerCase())) return;
    if (items.length >= 12) { field.focus(); return; }
    field.value = [...items,label].join(", ");
    updateChoice();
  });
  const place = p => (p.server === "NETWORKS_333" ? "333networks" : "Frag-Net") + " · " + p.room;
  const active = p => p && Date.parse(p.until) > Date.now();
  const time = new Intl.DateTimeFormat(locale, {hour:"2-digit",minute:"2-digit"});
  const node = (tag,content) => {
    const item = document.createElement(tag);
    if (content) item.textContent = content;
    return item;
  };
  let own = null, busy = false, last = "", expires, initialized = false;
  let submitted = null;
  // Match the whole public entry. A player name is neither a lobby
  // identity nor permission to join a game or send a message.
  const key = p => JSON.stringify([p.name,p.server,p.room,p.source,p.schemes,p.until]);
  const validPlace = p => p.room === "JaJoBeJa" && ["FRAG_NET","NETWORKS_333"].includes(p.server);
  let visit = 0, choosing = false;
  panel.addEventListener("toggle", () => visit++);
  document.addEventListener("visibilitychange", () => visit++);
  function choose(p, control, event) {
    if (choosing || pending || el("ready").disabled || event.detail > 1 || !control.isConnected || !active(p) ||
        !panel.open || panel.hidden || document.hidden || !validPlace(p)) return;
    const select = prepare(p.server,p.room);
    if (!select) return failure("busy");
    const here = visit, version = changes;
    const current = () => here === visit && version === changes && panel.open && !panel.hidden && !document.hidden;
    // The list may have changed while keeping the selected row intact.
    // Compare the row itself after rendering the fresh list and own status.
    const checked = result => {
      if (!current()) return;
      if (!active(p) || result.players.filter(row => key(row) === key(p)).length !== 1) return failure("gone");
      // A board entry (even source "client") is never proof of identity.
      // Reuse only the exact name submitted from this form, for the same
      // unexpired local mark, on the same server, while the entered name still matches.
      const mine = result.own;
      const nickname = submitted && active(mine) && submitted.key === key(mine) &&
        mine.server === p.server && mine.room === p.room &&
        el("name").value.trim() === submitted.name &&
        result.players.filter(row => key(row) === submitted.key).length === 1 ? submitted.name : "";
      if (!select(nickname)) return failure("busy");
      failure(0);
    };
    const verify = () => {
      if (!current()) return false;
      request("list",{},checked);
      return true;
    };
    if (busy) pending = verify;
    else verify();
  }
  function draw(players) {
    clearTimeout(expires);
    const list = players?.filter(active);
    if (!active(own)) own = null;
    el("active").hidden = !own;
    el("point").textContent = own ? text("Dein Treffpunkt") + " · " + place(own) : "";
    el("state").textContent = own ? text("Du bist spielbereit.") : "";
    el("ready").textContent = text(own ? "Für 15 Minuten erneuern" : "Spielbereit melden");
    const dates = (list || []).concat(own || []).map(p => Date.parse(p.until));
    if (dates.length) expires = setTimeout(() => draw(list), Math.min(...dates) - Date.now() + 1);
    const signature = JSON.stringify(list);
    if (signature === last) return;
    last = signature;
    const box = el("players");
    box.replaceChildren();
    el("join").hidden = !list?.length;
    if (!list) return;
    if (!list.length) box.append(node("p",text("Noch niemand spielbereit.")));
    const examples = new Set(["BnG","Roper"]);
    for (const p of list) {
      const row = node("div"), name = node("span"), meeting = node("span");
      row.className = "free-line";
      name.append(node("b",p.name), node("small",p.schemes.join(" · ") || text("Alle Schemes")));
      meeting.append(node("b",place(p)),node("small",text("Spielbereit bis") + " " + time.format(Date.parse(p.until))));
      row.append(name,meeting);
      if (validPlace(p)) {
        const go = node("button",text("Treffpunkt wählen"));
        go.className = "btn btn--small";
        go.type = "button";
        go.addEventListener("click",event => choose(p,go,event));
        row.append(go);
      }
      box.append(row);
      p.schemes.forEach(s => examples.add(s));
    }
    el("examples").replaceChildren(...Array.from(examples,label => new Option(label,label)));
  }
  function failure(status) {
    const msg = {gone:"Diese Meldung ist nicht mehr aktuell. Prüfe die Liste erneut.",
      busy:"Schließe zuerst die aktuelle Auswahl oder Partie ab.",400:"Prüfe Spielname, Schemes und Treffpunkt.", 401:"Deine Spielbereitschaft ist abgelaufen. Melde dich erneut spielbereit.",
      409:"Dieser Spielname steht schon auf der Liste. Wähle einen anderen Namen.", 429:"Zu viele Anfragen. Bitte warte kurz."};
    el("error").hidden = !status;
    el("error").textContent = !status ? "" : text(msg[status] || "Die Liste ist gerade nicht erreichbar. Versuche es später erneut.");
  }
  let pending, refresh = false, changes = 0;
  form.addEventListener("input", () => changes++);
  form.addEventListener("change", () => changes++);
  function draft() {
    const labels = el("schemes").value.trim();
    return {name:el("name").value.trim(),server:el("server").value,
      schemes:labels ? labels.split(",").map(s=>s.trim()) : []};
  }
  const currentMark = () => active(own) ? key(own) : "";
  function submit(action) {
    if (el("ready").disabled) return;
    const before = currentMark(), stop = action === "stop";
    const prefs = stop ? {} : draft();
    const page = visit, scope = context(), version = ++changes;
    const send = () => {
      // An explicit withdrawal may finish after navigation, but it must
      // never withdraw a different or renewed mark on behalf of an old UI.
      if (before !== currentMark() || (action !== "ready" && !before)) return false;
      if (!stop && (version !== changes || page !== visit || scope !== context() ||
          !panel.open || panel.hidden || document.hidden || !panel.getClientRects().length ||
          JSON.stringify(prefs) !== JSON.stringify(draft()))) return false;
      request(action,prefs);
      return true;
    };
    if (busy) {
      pending = send;
      // Keep a queued withdrawal ahead of subsequent clicks and polls.
      if (stop) el("ready").disabled = el("stop").disabled = true;
    } else send();
  }
  async function request(action,prefs = {},checked = null) {
    if (busy) return;
    busy = true;
    choosing = !!checked;
    const change = action !== "list";
    if (!change) refresh = false;
    if (change) {
      el("ready").disabled = el("stop").disabled = true;
      panel.setAttribute("aria-busy","true");
    }
    try {
      const result = await window.go.main.Bridge.FreePlay(action,prefs);
      // A native withdrawal already requested a newer read. Do not briefly
      // display its predecessor or use it to open a meeting point.
      if (!change && refresh) return;
      if (checked && (result.error || !Array.isArray(result.players))) return failure(503);
      own = result.own;
      if (submitted && submitted.key !== currentMark()) submitted = null;
      if (!result.error && change && action !== "stop" && active(own) &&
          own.source === "client" && prefs.name === own.name)
        submitted = {name:prefs.name,key:key(own)};
      if (!initialized && own) {
        if (!el("name").value) el("name").value = own.name;
        if (!el("schemes").value) el("schemes").value = own.schemes.join(", ");
        el("server").value = own.server;
        updateChoice();
      }
      initialized = true;
      if (change || result.error || !el("error").dataset.validation) {
        el("error").dataset.validation = [400,401,409].includes(result.error) ? "yes" : "";
        failure(result.error);
      }
      if (![400,409].includes(result.error)) draw(result.players);
      checked?.(result);
    } catch {
      failure(503);
      if (!checked) draw(null);
    } finally {
      busy = false;
      choosing = false;
      panel.removeAttribute("aria-busy");
      el("ready").disabled = el("stop").disabled = false;
      const next = pending;
      pending = null;
      if (!next?.() && refresh) request("list");
    }
  }
  form.addEventListener("submit", e => {e.preventDefault(); submit(own ? "renew" : "ready");});
  el("stop").addEventListener("click", () => submit("stop"));
  const poll = () => {
    if (!choosing && panel.open && !document.hidden && panel.getClientRects().length) request("list");
  };
  // A native departure can finish while the previous list is still in flight.
  // Read it again once, without overwriting the draft or a pending user action.
  window.runtime?.EventsOn?.("free:updated", status => {
    changes++;
    if (status) { failure(status); return; }
    if (busy) refresh = true;
    else request("list");
  });
  panel.addEventListener("toggle",poll);
  document.addEventListener("visibilitychange",poll);
  setInterval(poll,8000);
  return {
    show(visible) {
      panel.hidden = !visible;
      if (!visible) panel.open = false;
    },
    back() {
      panel.open = true;
      panel.querySelector("summary").focus();
    }
  };
};
