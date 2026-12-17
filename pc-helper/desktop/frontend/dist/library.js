(() => {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);

  const width = 1920, height = 696, pixels = width * height;
  const sessions = new WeakMap();
  const stopping = new WeakMap();

  function node(tag, className = "", text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text !== undefined) element.textContent = text;
    return element;
  }

  function button(title, run, variant = "secondary") {
    const b = node("button", "btn btn--small" + (variant ? " btn--" + variant : ""), title);
    b.type = "button";
    b.addEventListener("click", event => {
      if (b.isConnected && !b.disabled) run(event);
    });
    return b;
  }

  function input(value, length = 16) {
    const field = node("input");
    field.type = "text";
    field.autocomplete = "off";
    field.maxLength = length;
    field.value = value;
    field.spellcheck = false;
    return field;
  }

  function select(entries, value) {
    const control = node("select");
    for (const entry of entries) {
      const item = node("option", "", entry);
      item.value = entry;
      control.append(item);
    }
    if (entries.includes(value)) control.value = value;
    return control;
  }

  function label(title, field) {
    const wrapper = node("label", "field");
    wrapper.append(node("span", "field__label", title), field);
    return wrapper;
  }

  function row(...children) {
    const element = node("div", "actions");
    element.append(...children);
    return element;
  }

  // Expose only rules based on an installed, supported profile to the host.
  // A saved rule with a missing base remains editable in the library.
  async function rules(bridge = window.go?.main?.Bridge) {
    try {
      const view = await bridge?.LibraryRules?.();
      if (!view || uiText(view.error) || uiText(view.problem)) return [];
      const bases = new Set((view.defaults || []).map(r => r.profile));
      return (view.items || []).filter(r => bases.has(r.profile));
    } catch {
      return [];
    }
  }

  // The controller may reject the new path. Keep the draft attached until a
  // snapshot confirms the change, and freeze inputs during the request.
  function prepareSwitch(root) {
    const state = sessions.get(root);
    if (!state) return () => {};
    if (state.busy) {
      window.alert(uiText("Die Bibliothek wird gerade aktualisiert. Warte einen Moment und versuche es erneut."));
      return null;
    }
    if (state.dirty && !window.confirm(uiText("Beim Wechsel des Spielordners gehen ungespeicherte Änderungen in Teams & Karten verloren. Fortfahren?"))) return null;
    state.cancelPreview?.();
    state.box.inert = true;
    return () => { state.box.inert = false; };
  }

  function retire(root) {
    sessions.get(root)?.cancelPreview?.();
    sessions.delete(root);
    root.replaceChildren();
  }

  function mount(root, bridge = window.go?.main?.Bridge) {
    sessions.get(root)?.cancelPreview?.();
    const box = node("section", "pane lib");
    let page = "teams", busy = false, view;
    const state = { box, dirty: false, get busy() { return busy; } };
    sessions.set(root, state);
    const head = node("header", "pane__head");
    const teamTab = button(uiText("Teams"), () => switchPage("teams"));
    const mapTab = button(uiText("Karten"), () => switchPage("maps"));
    const ruleTab = button(uiText("Regeln"), () => switchPage("rules"));
    const reload = button(uiText("Neu laden"), () => choose(() => update("Library", [])));
    head.append(node("h2", "tape", uiText("Bibliothek")), row(teamTab, mapTab, ruleTab, reload));
    const notice = node("p", "lib-message", uiText("Bibliothek wird geladen …"));
    notice.setAttribute("role", "status");
    const body = node("div", "lib-body");
    const problems = node("p", "lib-message lib-error");
    problems.hidden = true;
    problems.setAttribute("role", "status");
    const side = node("aside", "lib-side");
    const panel = node("div", "lib-editor");
    const list = node("div", "lib-list");
    body.append(side, panel);
    box.append(head, problems, notice, body);
    root.replaceChildren(box);

    function message(text, error = false) {
      notice.classList.toggle("lib-error", error);
      notice.textContent = text;
    }

    function confirmChange() {
      return !state.dirty || window.confirm(uiText("Ungespeicherte Änderungen verwerfen?"));
    }

    function dirty() {
      state.cancelPreview?.();
      state.dirty = true;
      message(page === "rules" ? uiText("Noch nicht gespeichert. Das Profil gilt nur für freie Partien.") :
        uiText("Noch nicht gespeichert. Änderungen gelten ab der nächsten Spielvorbereitung."));
    }
    panel.addEventListener("input", dirty);

    async function call(method, ...args) {
      // Preview owns its own status and lifetime. Neither a slow generator
      // nor its cancellation may lock the drawing or delay a save.
      if (method === "LibraryPreviewMap" || method === "LibraryCancelPreview") return bridge[method](...args);
      if (busy || box.inert || sessions.get(root) !== state) return;
      state.cancelPreview?.();
      busy = true;
      body.inert = true;
      box.setAttribute("aria-busy", "true");
      try {
        const result = await bridge[method](...args);
        if (sessions.get(root) !== state) return;
        // An unreadable main list can still offer one verified recovery.
        // Never accept a failed write as a successful reload.
        if (method === "LibraryRules" && uiText(result?.problem)) return result;
        if (!result || uiText(result.error)) {
          message(uiText(result?.error) || uiText("Die Bibliothek konnte nicht geladen werden."), true);
          return;
        }
        return result;
      } catch {
        message(uiText("Die Bibliothek ist gerade nicht erreichbar. Prüfe die Installation."), true);
      } finally {
        busy = false;
        body.inert = false;
        box.removeAttribute("aria-busy");
      }
    }

    async function update(method, args, next) {
      const result = await call(method, ...args);
      if (!result) return;
      view = result;
      const broken = (view.levels || []).filter(l => l.local && !l.archived && uiText(l.problem));
      const collisions = (view.levels || []).some(l => l.local && !l.archived && l.conflict);
      problems.textContent = [
        broken.length ? uiText("Eigene Karten nicht spielbar (") + broken.length + uiText("). Unter Karten kannst du sie prüfen, löschen oder aus einer Sicherung wiederherstellen.") : "",
        collisions ? uiText("Doppelte Kartennamen verhindern die Vorbereitung. Löse die Namenskonflikte unter Karten.") : ""
      ].filter(Boolean).join(" ");
      problems.hidden = !problems.textContent;
      state.dirty = false;
      await render(next);
      if (uiText(result.message) && !(page === "teams" && uiText(result.teamProblem))) message(uiText(result.message));
    }

    function switchPage(next) {
      if (busy || !view || page === next || !confirmChange()) return;
      state.dirty = false;
      page = next;
      render();
    }

    function listItem(name, description, selected, run, art) {
      const item = node("button", "lib-entry");
      item.type = "button";
      item.setAttribute("aria-pressed", String(selected));
      const content = node("span");
      content.append(node("strong", "", name), node("small", "", description));
      if (art) {
        const icon = node("img");
        icon.src = "assets/worm-" + art + ".svg";
        icon.alt = "";
        item.append(icon);
      }
      item.append(content);
      item.addEventListener("click", () => {
        if (!item.isConnected || box.inert || busy || !confirmChange()) return;
        run();
      });
      list.append(item);
    }

    function choose(action) {
      if (busy || !confirmChange()) return;
      action();
    }

    async function render(next) {
      state.cancelPreview?.();
      teamTab.setAttribute("aria-pressed", String(page === "teams"));
      mapTab.setAttribute("aria-pressed", String(page === "maps"));
      ruleTab.setAttribute("aria-pressed", String(page === "rules"));
      panel.replaceChildren();
      list.replaceChildren();
      state.dirty = false;
      if (page === "teams") {
        const recovery = teamRecovery(view);
        if (view.teamProblem) {
          message(uiText(view.teamProblem), true);
          side.replaceChildren();
          panel.append(node("h3", "subhead", uiText("Private Teamliste wiederherstellen")));
          if (view.backupProblem) panel.append(node("p", "lib-message lib-error", uiText(view.backupProblem)));
          if (recovery.undo) panel.append(node("p", "note", uiText("Die geprüfte Sicherung enthält ") + recovery.count + "."));
          if (recovery.reset) panel.append(node("p", "field__hint",
            uiText("Mit „Originalteams laden“ verwendest du wieder die Teams aus der Installation.")));
          if (recovery.undo || recovery.reset) {
            panel.append(row(...[recovery.undo, recovery.reset].filter(Boolean)),
              node("p", "field__hint", (view.local ? uiText("Die beschädigte Datei bleibt separat erhalten. ") : "") +
                uiText("Die Installation wird nicht verändert.")));
          } else {
            panel.append(node("p", "note", uiText("Es ist keine geprüfte Wiederherstellung verfügbar. Prüfe die Teamdateien und wähle „Neu laden“.")));
          }
          panel.append(node("p", "field__hint", uiText("Bis zur Wiederherstellung bleibt die Spielvorbereitung gesperrt. Karten und Regeln kannst du weiter bearbeiten.")));
          return;
        }
        const teams = view.teams || [];
        const current = teams.find(t => t.name === next) || teams[0];
        const show = team => {
          editTeam(team);
          Array.from(list.children).forEach((item, i) =>
            item.setAttribute("aria-pressed", String(teams[i] === team)));
        };
        for (const [i, team] of teams.entries()) {
          const detail = team.strength ? uiText("Computer ") + team.strength : (team.speech && team.speech!=="Standard" ? team.speech : uiText("Standard"));
          listItem(team.name, detail, team === current, () => show(team),
            ["blue", "red", "green", "yellow"][i % 4]);
        }
        side.replaceChildren(button(uiText("+ Team anlegen"), () => choose(() => show(null))), list);
        if (recovery.undo) side.append(recovery.undo);
        if (recovery.reset) side.append(recovery.reset);
        if (view.backupProblem) side.append(node("p", "lib-message lib-error", uiText(view.backupProblem)));
        editTeam(current);
      } else if (page === "rules") {
        side.replaceChildren();
        const data = await call("LibraryRules");
        if (data) showRules(data, next);
      } else {
        const levels = view.levels || [];
        const current = levels.find(l => l.name === next) || levels.find(l => uiText(l.problem) || l.conflict) ||
          levels.find(l => l.name === "Cups1" && !l.archived) || levels[0];
        for (const entry of levels) {
          const detail = !entry.local ? uiText("Installation") : entry.archived ? uiText("Entfernt · Sicherung") :
            entry.conflict ? uiText("Namenskonflikt") : entry.problem ? uiText("Nicht spielbar") : uiText("Eigene Karte");
          listItem(entry.name, detail, current === entry, () => openMap(entry));
        }
        side.replaceChildren(button(uiText("+ Neue Karte"), () => choose(() => openMap(null))), list);
        async function openMap(entry) {
          state.cancelPreview?.();
          panel.replaceChildren();
          state.dirty = false;
          Array.from(list.children).forEach((item, i) =>
            item.setAttribute("aria-pressed", String(levels[i] === entry)));
          if (entry?.archived || uiText(entry?.problem)) {
            message(entry.archived ? uiText("Diese Karte ist aus der Bibliothek entfernt.") :
              uiText("Die Karte fehlt bei der nächsten Vorbereitung. ") + uiText(entry.problem), !entry.archived);
            const actions = row();
            mapActions(entry, actions);
            panel.append(node("h3", "subhead", entry.name), actions);
            return;
          }
          const map = entry ? await call("LibraryMap", entry.name) : null;
          if (entry && !map) {
            // Generator-only files have no editable mask. A private entry can
            // still be managed by its checked name and revision.
            if (entry.local) {
              const actions = row();
              mapActions(entry, actions);
              panel.append(node("h3", "subhead", entry.name), actions);
            }
            return;
          }
          if (entry && (entry.name !== map.name || entry.local !== map.local ||
              map.revision !== (entry.local ? entry.revision : view.mapRevision))) {
            message(uiText("Diese Karte hat sich geändert. Lade die Bibliothek neu."), true);
            return;
          }
          editMap(map, entry);
        }
        await openMap(current);
      }
    }

    function showRules(data, next) {
      const items = data.items || [], bases = data.defaults || [];
      const recoverable = data.backup && data.revision && !data.backupProblem;
      const count = data.backupCount === 1 ? uiText("1 Regelprofil") : data.backupCount + uiText(" Regelprofile");
      function recoveryButton() {
        const action = button(data.problem ? uiText("Sicherung wiederherstellen") : uiText("Letzte Änderung zurück"), () => {
          if (busy || !action.isConnected || box.inert || sessions.get(root) !== state) return;
          const draft = state.dirty ? uiText(" Ungespeicherte Änderungen gehen verloren.") : "";
          if (window.confirm(uiText("Die gesamte Liste der eigenen Regelprofile durch die Sicherung ersetzen? Sie enthält ") +
            count + "." + draft)) change("LibraryRestoreRules", [data.revision]);
        });
        return action;
      }
      if (data.problem) {
        message(uiText(data.problem), true);
        side.replaceChildren();
        panel.replaceChildren(node("h3", "subhead", uiText("Eigene Regelprofile")),
          node("p", "field__hint", recoverable ?
            uiText("Die letzte gültige Sicherung enthält ") + count + uiText(". Bei der Wiederherstellung bleibt eine beschädigte Datei separat erhalten.") :
            (uiText(data.backupProblem) || uiText("Die Wiederherstellung ist derzeit nicht möglich.")) + uiText(" Die Dateien bleiben unverändert.")));
        if (recoverable) panel.append(row(recoveryButton()));
        window.dispatchEvent(new Event("library:rules"));
        return;
      }
      const labels = new Map([["bng","BnG"], ["free",uiText("Freies Spiel")], ["roper","Roper"]]);
      const baseName = key => labels.get(key) || key;
      const available = key => bases.some(b => b.profile === key);
      const selected = items.find(r => r.name === next) || items[0];
      list.replaceChildren();
      for (const item of items) {
        listItem(item.name, available(item.profile) ?
          baseName(item.profile) + " · " + item.worms + "× " + item.health + uiText(" LP") : uiText("Basisprofil fehlt"),
          item === selected, () => edit(item));
      }
      side.replaceChildren(button(uiText("+ Neues Regelprofil"), () => choose(() => edit(null))), list);
      if (recoverable) side.append(recoveryButton());
      if (data.backupProblem) side.append(node("p", "lib-message lib-error", uiText(data.backupProblem)));
      edit(selected);

      async function change(method, args, name) {
        if (uiText(data.backupProblem) && !window.confirm(uiText("Die Sicherung ist nicht verwendbar. Den aktuellen Stand vor der Änderung neu sichern?"))) return;
        const result = await call(method, ...args);
        if (!result) return;
        state.dirty = false;
        showRules(result, name);
        message(uiText(result.message) || uiText("Bibliothek aktualisiert."));
        window.dispatchEvent(new Event("library:rules"));
      }

      function edit(current) {
        state.dirty = false;
        Array.from(list.children).forEach((item, i) =>
          item.setAttribute("aria-pressed", String(items[i] === current)));
        const title = input(current?.name || "", 40);
        title.required = true;
        const picker = node("select");
        for (const base of bases) picker.append(new Option(baseName(base.profile), base.profile));
        if (current && !available(current.profile)) {
          const missing = new Option(current.profile + uiText(" · fehlt"), current.profile);
          missing.disabled = true;
          picker.prepend(missing);
        }
        picker.value = current?.profile || bases[0]?.profile || "";
        const fields = node("div", "lib-grid lib-rules");
        fields.append(label(uiText("Profilname"), title), label(uiText("Basisprofil"), picker));
        const controls = {};
        for (const [key, text, min, max] of [
          ["worms", uiText("Würmer je Team"), 1, 8], ["health", uiText("Lebenspunkte"), 1, 1000],
          ["turnSeconds", uiText("Zugzeit in Sekunden"), 1, 120], ["roundMinutes", uiText("Rundenzeit in Minuten"), 0, 120]
        ]) {
          const field = controls[key] = node("input");
          field.type = "number";
          field.required = true;
          field.min = String(min);
          field.max = String(max);
          fields.append(label(text, field));
        }
        function apply(values) {
          for (const [key, field] of Object.entries(controls)) field.value = String(values?.[key] ?? "");
        }
        apply(current || bases[0]);
        const form = node("form", "lib-rule-form");
        const save = node("button", "btn", current ? uiText("Änderungen speichern") : uiText("Regelprofil speichern"));
        save.type = "submit";
        save.disabled = !available(picker.value);
        const commands = row(save);
        const reset = () => {
          const base = bases.find(r => r.profile === picker.value);
          if (!base) return;
          apply(base);
          save.disabled = false;
          dirty();
        };
        picker.addEventListener("change", reset);
        commands.append(button(uiText("Vorgaben laden"), reset));
        if (current) commands.append(button(uiText("Löschen"), () => {
          if (window.confirm(uiText("Regelprofil „") + current.name + uiText("“ löschen?"))) {
            change("LibraryDeleteRule", [current.name, data.revision]);
          }
        }, "danger"));
        form.addEventListener("submit", e => {
          e.preventDefault();
          if (busy || save.disabled) return;
          const name = title.value.trim();
          if (!name) {
            message(uiText("Gib einen Profilnamen ein."), true);
            title.focus();
            return;
          }
          const rule = { name, profile:picker.value, previous:current?.name || "", revision:data.revision };
          for (const [key, field] of Object.entries(controls)) rule[key] = field.valueAsNumber;
          change("LibrarySaveRule", [rule], name);
        });
        form.append(fields, commands);
        panel.replaceChildren(node("h3", "subhead", current ? uiText("Regelprofil bearbeiten") : uiText("Neues Regelprofil")),
          form, node("p", "field__hint",
            uiText("Ein anderes Basisprofil lädt dessen Vorgaben. Die Karte wählst du in der Spielvorbereitung. In der Liga sind die BnG-Regeln fest. Bei Roper kannst du Karte, Teamgröße, Lebenspunkte und Zeiten anpassen.")));
        if (save.disabled) message(bases.length ? uiText("Das gespeicherte Basisprofil fehlt. Wähle ein anderes.") :
          uiText("In deiner Installation fehlt ein verwendbares Options- und Waffenprofil."), true);
        else message(uiText("Diese Regeln kannst du als Gastgeber in einer freien Partie auswählen."));
        if (!current) title.focus();
      }
    }

    function teamRecovery(data) {
      const {revision, backupCount} = data;
      if (!revision) return {};
      // Older versions have neither a count nor an installation check.
      const legacy = data.canReset === undefined && backupCount === undefined && !data.teamProblem;
      const counted = Number.isSafeInteger(backupCount) && backupCount >= 0;
      const count = counted ? backupCount + (backupCount === 1 ? uiText(" Team") : uiText(" Teams")) : "";
      function action(title, key, question) {
        const current = () => !busy && !box.inert && !root.hidden && control.isConnected &&
          sessions.get(root) === state && view === data && view.revision === revision;
        const control = button(title, event => {
          if (event.detail > 1 || !current()) return;
          const draft = state.dirty ? uiText(" Ungespeicherte Änderungen gehen verloren.") : "";
          const replace = uiText(data.backupProblem) && !data.teamProblem ?
            uiText(" Die Sicherung ist nicht verwendbar. Der aktuelle Stand wird neu gesichert.") : "";
          if (window.confirm(question + replace + draft) && current()) update("LibraryTeam", [{revision}, key]);
        });
        return control;
      }
      const result = {count};
      if (data.backup === true && !data.backupProblem && (counted || legacy)) {
        result.undo = action(data.teamProblem ? uiText("Sicherung wiederherstellen") : uiText("Letzte Änderung zurück"), "undo",
          uiText("Die gesamte private Teamliste durch die Sicherung ersetzen?") + (counted ? uiText(" Sie enthält ") + count + "." : ""));
      }
      if (data.local === true && (data.canReset === true || legacy)) {
        result.reset = action(uiText("Originalteams laden"), "reset", uiText("Die private Teamliste durch die Teams der Installation ersetzen?"));
      }
      return result;
    }

    function editTeam(team) {
      const editing = !!team && team.index >= 0;
      message(uiText("Du bearbeitest eine private Teamliste. Die Originaldatei bleibt erhalten."));
      state.dirty = false;
      const name = input(team?.name || "");
      const available = new Set(["Standard", ...(view.voices || [])]);
      if (team?.speech) available.add(team.speech);
      const speech = select([...available], team?.speech || "Standard");
      speech.options[0].textContent = uiText("Standard");
      const strength = node("input");
      strength.type = "number";
      strength.value = String(team?.strength || 0);
      strength.min = "0";
      strength.max = "100";
      const meta = node("div", "lib-grid");
      meta.append(label(uiText("Teamname"), name), label(uiText("Stimme"), speech), label(uiText("Stärke · 0 = Mensch"), strength));
      const worms = node("div", "lib-worms");
      const names = Array.from({ length: 8 }, (_, i) => {
        const field = input(team?.worms[i] || uiText("Wurm ") + (i + 1));
        worms.append(label(uiText("Wurm ") + (i + 1), field));
        return field;
      });
      function change(payload, action, title) {
        if (busy || box.inert || uiText(view.teamProblem) || !name.isConnected) return;
        if (uiText(view.backupProblem) && !window.confirm(uiText("Die Teamsicherung ist nicht verwendbar. Den aktuellen Stand vor der Änderung neu sichern?"))) return;
        update("LibraryTeam", [payload, action], title);
      }
      function save(action) {
        const title = name.value.trim();
        if (!title || !strength.checkValidity() || !strength.value || names.some(w => !w.value.trim())) {
          message(uiText("Prüfe den Teamnamen, die acht Wurmnamen und die Stärke von 0 bis 100."), true);
          return;
        }
        const payload = {
          name: title, index: team?.index ?? -1, revision: view.revision, speech: speech.value,
          strength: Number(strength.value), worms: names.map(w => w.value.trim())
        };
        change(payload, action, title);
      }
      const commands = row(button(editing ? uiText("Änderungen speichern") : uiText("Team speichern"),
        () => save(editing ? "save" : "new"), ""));
      if (editing) {
        commands.append(button(uiText("Kopie anlegen"), () => {
          editTeam({ ...team, index: -1, name: name.value.trim().slice(0,10) + uiText(" Kopie"), worms: names.map(w => w.value),
            speech: speech.value, strength: Number(strength.value) });
          dirty();
        }), button(uiText("Löschen"), () => {
          if (window.confirm(uiText("Team „") + team.name + uiText("“ aus der privaten Liste entfernen?"))) {
            change({ ...team, revision: view.revision }, "delete");
          }
        }, "danger"));
      }
      panel.replaceChildren(node("h3", "subhead", editing ? uiText("Team bearbeiten") : uiText("Neues Team")),
        meta, worms, commands, node("p", "field__hint",
          uiText("Im Online-Duell steuerst du dein Team selbst. Die Spielstärke bleibt als lokale Teameinstellung gespeichert.")));
      if (!editing) name.focus();
    }

    function mapActions(entry, commands) {
      if (!entry?.local) return;
      const args = [entry.name, entry.revision];
      if (!entry.archived) commands.append(button(uiText("Löschen"), () => {
        if (window.confirm(uiText("Eigene Karte „") + entry.name + uiText("“ entfernen?"))) update("LibraryDeleteMap", args, entry.name);
      }, "danger"));
      if (entry.conflict) {
        commands.append(node("p", "field__hint", entry.archived ?
          uiText("Die Installation verwendet diesen Namen. Die Sicherung bleibt erhalten.") :
          uiText("Derselbe Name kommt in der Installation vor. Sichere die eigene Karte unter einem anderen Namen und entferne danach die eigene Karte mit dem doppelten Namen.")));
      } else if (entry.backupProblem) {
        commands.append(node("p", "field__hint", uiText("Sicherung nicht verwendbar. ") + uiText(entry.backupProblem)));
      } else if (entry.backup) {
        commands.append(button(uiText("Sicherung wiederherstellen"), () => {
          const prompt = entry.archived ? uiText("Karte „") + entry.name + uiText("“ aus der Sicherung zurückholen?") :
            uiText("Aktuelle Fassung von „") + entry.name + uiText("“ durch die letzte Sicherung ersetzen?");
          if (window.confirm(prompt)) update("LibraryRestoreMap", args, entry.name);
        }));
      }
    }

    function mapPreview(commands, title, theme, water, editor) {
      if (!view.mapRevision || typeof bridge?.LibraryPreviewMap !== "function" ||
          typeof bridge.LibraryCancelPreview !== "function") return;
      const result = node("div", "lib-preview");
      result.setAttribute("role", "status");
      result.hidden = true;
      const start = button(uiText("Spielvorschau"), preview);
      start.title = uiText("Der lokale Spielgenerator berechnet die Landmaske, ohne die Karte zu speichern.");
      commands.append(start);
      commands.after(result);

      async function preview(event) {
        const attached = () => sessions.get(root) === state && start.isConnected && !root.hidden && !box.inert && !busy;
        if (!attached() || event.detail > 1 || start.disabled || editor.drawing) return;
        state.cancelPreview?.();
        start.disabled = true;
        const draft = {name:title.value.trim(), theme:theme.value, water:water.value,
          mask:editor.export(), revision:view.mapRevision};
        let running = false;
        const current = () => state.cancelPreview === clear && attached();
        // Changing the main client tab hides the library but keeps its draft.
        const observer = new MutationObserver(() => { if (root.hidden) clear(); });
        observer.observe(root, {attributes:true, attributeFilter:["hidden"]});
        window.addEventListener("pagehide", clear);
        state.cancelPreview = clear;
        function clear() {
          if (state.cancelPreview !== clear) return;
          state.cancelPreview = null;
          observer.disconnect();
          window.removeEventListener("pagehide", clear);
          result.hidden = true;
          result.replaceChildren();
          start.disabled = false;
          if (running) {
            // Cancel has no request ID. Finish it before starting another
            // generator, even if a different drawing has already been opened.
            const done = call("LibraryCancelPreview").catch(() => {});
            stopping.set(bridge, done);
            done.then(() => { if (stopping.get(bridge) === done) stopping.delete(bridge); });
          }
        }
        result.hidden = false;
        result.replaceChildren(row(node("span", "field__hint", uiText("Der Spielgenerator berechnet die Landmaske …")),
          button(uiText("Vorschau abbrechen"), clear)));
        try {
          if (stopping.has(bridge)) await stopping.get(bridge);
          if (!current()) return;
          running = true;
          const data = await call("LibraryPreviewMap", draft);
          running = false;
          if (!current()) return;
          if (uiText(data?.error)) {
            result.replaceChildren(node("p", "lib-message lib-error", uiText(data.error)));
            return;
          }
          const mask = await previewImage(data?.image);
          if (!current()) return;
          result.replaceChildren(row(mask, node("strong", "field__hint", uiText("Landmaske aus dem Spielgenerator"))));
        } catch {
          if (current()) result.replaceChildren(node("p", "lib-message lib-error",
            uiText("Die Spielvorschau ist nicht verfügbar. Du kannst weiterzeichnen und speichern.")));
        } finally {
          running = false;
          if (current()) start.disabled = false;
        }
      }
    }

    function editMap(map, entry) {
      state.dirty = false;
      message(uiText("Zeichne Gelände mit der Maus. Rechtsklick radiert. Die Karte wird mit 1920 × 696 Pixeln gespeichert."));
      const title = input(map?.name || "", 41);
      const theme = select(view.themes || [], map?.theme || "GULF");
      const water = select(view.waters || [], map?.water || "BLUE");
      const meta = node("div", "lib-grid");
      meta.append(label(uiText("Kartenname"), title), label(uiText("Gelände"), theme), label(uiText("Wasser"), water));
      const art = node("canvas", "lib-mask");
      art.width = width;
      art.height = height;
      art.tabIndex = 0;
      art.setAttribute("aria-label", uiText("Kartenmaske. Pfeiltasten bewegen den Pinsel. Leertaste zeichnet. Entf radiert."));
      const brush = select(["8", "16", "32", "64", "96", "144"], "64");
      const editor = bitmap(art, map?.mask, brush, dirty);
      const back = button(uiText("Rückgängig"), editor.undo);
      const forward = button(uiText("Wiederholen"), editor.redo);
      const pen = button(uiText("Boden"), () => tool(false));
      const rubber = button(uiText("Radierer"), () => tool(true));
      function tool(erase) {
        editor.erase = erase;
        pen.setAttribute("aria-pressed", String(!erase));
        rubber.setAttribute("aria-pressed", String(erase));
      }
      tool(false);
      const tools = row(pen, rubber, label(uiText("Pinsel"), brush), back, forward,
        button(uiText("Zufall"), editor.random), button(uiText("Leeren"), editor.clear));
      const commands = row(button(uiText("Karte speichern"), () => {
        const name = title.value.trim();
        const overwrite = map?.local && map.name.toLowerCase() === name.toLowerCase();
        if (overwrite && !window.confirm(uiText("Die eigene Karte „") + map.name + uiText("“ ersetzen?"))) return;
        const removed = view.levels?.find(l => l.archived && !l.conflict && l.name.toLowerCase() === name.toLowerCase());
        if (removed && !window.confirm(uiText("Den Namen „") + removed.name + uiText("“ erneut verwenden? Die Sicherung bleibt erhalten."))) return;
        update("LibrarySaveMap", [{ name, theme: theme.value, water: water.value, mask: editor.export(),
          local: !!overwrite, revision: overwrite ? map.revision : view.mapRevision }], removed?.name || name);
      }, ""));
      panel.replaceChildren(meta, art, tools, commands, node("p", "field__hint",
        map && !map.local ? uiText("Wähle zum Speichern einen neuen Kartennamen. Das Original bleibt erhalten.")
          : uiText("Pfeiltasten bewegen den Pinsel. Leertaste zeichnet. Entf radiert. Die letzte Version wird lokal gesichert.")));
      mapPreview(commands, title, theme, water, editor);
      mapActions(entry, commands);
    }
    update("Library", []);
  }

  async function previewImage(src) {
    // Check the PNG signature and 320 × 116 IHDR before invoking the decoder.
    const header = btoa("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x01\x40\x00\x00\x00\x74");
    if (typeof src !== "string" || src.length > 256 * 1024 ||
        !src.startsWith("data:image/png;base64," + header) || !/^data:image\/png;base64,[A-Za-z0-9+/]+={0,2}$/.test(src))
      throw new Error(uiText("Ungültige Spielvorschau"));
    const img = node("img");
    img.alt = uiText("Spielvorschau der Landmaske");
    img.src = src;
    await img.decode();
    if (img.naturalWidth !== 320 || img.naturalHeight !== 116) throw new Error(uiText("Ungültige Vorschaugröße"));
    return img;
  }

  // Keep an exact binary collision mask. Canvas smoothing must never change a
  // pixel that was not touched. Undo stores at most 16 packed masks (~2.6 MB).
  function bitmap(canvas, initial, brush, dirty) {
    const ctx = canvas.getContext("2d");
    const image = ctx.createImageData(width, height);
    const data = new Uint32Array(image.data.buffer);
    const mask = new Uint8Array(pixels / 8);
    const before = [], after = [];
    // The canvas is initialized before insertion. Read the live portal
    // palette on :root instead of querying the still detached editor.
    const style = getComputedStyle(document.documentElement);
    const rgb = name => {
      const hex = style.getPropertyValue(name).trim().slice(1);
      const n = parseInt(hex, 16);
      return (0xff000000 | ((n & 255) << 16) | (n & 65280) | (n >> 16)) >>> 0;
    };
    const ground = rgb("--cheese-hi"), sky = rgb("--sky");
    if (initial) {
      const bits = atob(initial);
      if (bits.length !== mask.length) throw new Error(uiText("Kartenmaske hat falsche Größe"));
      for (let i = 0; i < bits.length; ++i) mask[i] = bits.charCodeAt(i);
    }
    function draw() {
      for (let k = 0; k < pixels; k++) data[k] = mask[k >> 3] & (1 << (k & 7)) ? ground : sky;
      ctx.putImageData(image, 0, 0);
    }
    function checkpoint() {
      if (before.length === 16) before.shift();
      before.push(mask.slice());
      after.length = 0;
      dirty();
    }
    function restore(src, dst) {
      if (!src.length) return;
      dst.push(mask.slice());
      mask.set(src.pop());
      draw();
      dirty();
    }
    function dot(x, y, erase) {
      const r = Number(brush.value) / 2;
      for (let j = Math.max(0, y - r); j <= Math.min(height - 1, y + r); ++j) {
        const span = Math.floor(Math.sqrt(r * r - (j-y) * (j-y)));
        for (let i = Math.max(0, x-span); i <= Math.min(width-1, x+span); ++i) {
          const k = j*width+i, bit = 1 << (k & 7);
          if (erase) mask[k >> 3] &= ~bit;
          else mask[k >> 3] |= bit;
          data[k] = erase ? sky : ground;
        }
      }
    }
    let pointer = null, x = width/2, y = height/2, erase = false;
    function point(e) {
      const r = canvas.getBoundingClientRect();
      return [Math.max(0, Math.min(width-1, Math.floor((e.clientX-r.left)*width/r.width))),
        Math.max(0, Math.min(height-1, Math.floor((e.clientY-r.top)*height/r.height)))];
    }
    const editor = {
      erase: false,
      get drawing() { return pointer !== null; },
      undo: () => restore(before, after),
      redo: () => restore(after, before),
      clear: () => { checkpoint(); mask.fill(0); draw(); },
      random: () => {
        checkpoint();
        mask.fill(0);
        const phase = Math.random() * Math.PI * 2, period = 45 + Math.random()*80;
        for (let i = 0; i < width; i++) {
          const ridge = Math.floor(height * .55 + Math.sin(i/period + phase)*98 + Math.sin(i/45)*44);
          for (let j = ridge; j < height; j++) {
            const k = j*width+i;
            mask[k >> 3] |= 1 << (k & 7);
          }
        }
        draw();
      },
      export: () => {
        let binary = "";
        for (let i = 0; i < mask.length; i += 8192) binary += String.fromCharCode(...mask.subarray(i, i + 8192));
        return btoa(binary);
      }
    };
    canvas.addEventListener("contextmenu", e => e.preventDefault());
    canvas.addEventListener("pointerdown", e => {
      if (pointer !== null || (e.button !== 0 && e.button !== 2)) return;
      checkpoint();
      canvas.setPointerCapture(e.pointerId);
      pointer = e.pointerId;
      [x, y] = point(e);
      erase = e.button === 2 || editor.erase;
      dot(x, y, erase);
      ctx.putImageData(image, 0, 0);
    });
    canvas.addEventListener("pointermove", e => {
      if (pointer !== e.pointerId) return;
      const [tx, ty] = point(e);
      const n = Math.max(1, Math.ceil(Math.hypot(tx-x, ty-y)*4/Number(brush.value)));
      for (let i = 1; i <= n; ++i) {
        dot(Math.round(x+(tx-x)*i/n), Math.round(y+(ty-y)*i/n), erase);
      }
      x = tx;
      y = ty;
      ctx.putImageData(image, 0, 0);
    });
    canvas.addEventListener("lostpointercapture", () => { pointer = null; });
    canvas.addEventListener("keydown", e => {
      const delta = e.shiftKey ? 1 : Number(brush.value) / 2;
      if (e.key === "ArrowLeft") x = Math.max(0, x-delta);
      else if (e.key === "ArrowRight") x = Math.min(width-1, x+delta);
      else if (e.key === "ArrowUp") y = Math.max(0, y-delta);
      else if (e.key === "ArrowDown") y = Math.min(height-1, y+delta);
      else if (e.key === " " || e.key === "Delete") {
        if (!e.repeat) checkpoint();
        dot(x, y, e.key === "Delete" || editor.erase);
      } else return;
      e.preventDefault();
      ctx.putImageData(image, 0, 0);
      ctx.beginPath();
      ctx.arc(x, y, Number(brush.value)/2, 0, Math.PI*2);
      ctx.strokeStyle = "white";
      ctx.lineWidth = 4;
      ctx.stroke();
    });
    canvas.addEventListener("blur", () => ctx.putImageData(image, 0, 0));
    draw();
    return editor;
  }
  window.LibraryUI = { mount, rules, prepareSwitch, retire, pending: root => !!sessions.get(root)?.busy, unsaved: root => !!sessions.get(root)?.dirty };
})();
