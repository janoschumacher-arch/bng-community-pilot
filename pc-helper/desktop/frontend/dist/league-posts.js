// Private, explicitly requested projection only. This module never initiates
// a request outside the supplied page and commit callbacks.
(() => {
  "use strict";
  const t = globalThis.BngLocale?.text || (s => s);
  const sections = {
    gallery:{cap:8,limit:80,title:t("Galerie"),add:t("Outfit ablegen"),
      edit:t("Galeriebild bearbeiten"),delete:t("Galeriebild löschen"),
      empty:t("Noch kein Outfit gespeichert."),prompt:t("Bildunterschrift (optional)")},
    favorite:{cap:8,limit:120,title:t("Lieblingsduelle"),add:t("Lieblingsduell merken"),
      edit:t("Lieblingsduell bearbeiten"),delete:t("Lieblingsduell löschen"),
      empty:t("Noch kein Lieblingsduell gespeichert."),prompt:t("Warum dieses Duell? (optional)")},
    report:{cap:100,limit:750,title:t("Spielberichte"),add:t("Spielbericht schreiben"),
      edit:t("Spielbericht bearbeiten"),delete:t("Spielbericht löschen"),
      empty:t("Noch kein Spielbericht gespeichert."),prompt:t("Dein Spielbericht")}
  };
  const keys = Object.keys(sections);
  const textOK = (kind,s) => typeof s==="string" && s.length<=sections[kind].limit*2 &&
    [...s].length<=sections[kind].limit && (kind!=="report" || !!s.trim()) &&
    !/[\x00-\x08\x0b-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069\ud800-\udfff]/u.test(s);
  const time = n => Number.isSafeInteger(n) && n>0 && n<=8640000000000000;
  const player = s => typeof s==="string" && /^[!-~]{1,16}$/.test(s) && !/^\.+$/.test(s);
  const ref = s => typeof s==="string" && /^[0-9a-f]{64}$/.test(s);
  function valid(d) {
    if (!d || !player(d.name) || !["bng","roper"].includes(d.mode) || !Number.isSafeInteger(d.page) ||
        d.page<0 || d.page>1000000 || typeof d.more!=="boolean" || !Array.isArray(d.visible) ||
        (d.guarded!==undefined && typeof d.guarded!=="boolean") ||
        !d.visible.every(k=>keys.includes(k)) || new Set(d.visible).size!==d.visible.length ||
        !Array.isArray(d.games) || d.games.length>20 || (d.more && d.games.length!==20) ||
        (d.page && !d.games.length) || !Array.isArray(d.entries) || d.entries.length>116) return false;
    // Do not let duplicated action references authorize a different row or
    // turn a text edit into a removal. Omitted actions stay unavailable.
    const refs = new Set();
    function accept(s) {
      if (!ref(s) || refs.has(s)) return false;
      refs.add(s);
      return true;
    }
    const optional = s => s===undefined || s==="" || accept(s);
    if (!optional(d.galleryRef)) return false;
    for (const g of d.games) {
      if (!g || !player(g.name) || g.name.toLowerCase()===d.name.toLowerCase() || !time(g.at) ||
          !["S","N","U"].includes(g.result) || typeof g.score!=="string" || !/^\d{1,4}:\d{1,4}$/.test(g.score) ||
          typeof g.rated!=="boolean" || !optional(g.favoriteRef) || !optional(g.reportRef)) return false;
    }
    const counts = {gallery:0,favorite:0,report:0};
    const seen = new Set();
    for (const e of d.entries) {
      if (!e || !keys.includes(e.kind) || ++counts[e.kind]>sections[e.kind].cap ||
          !time(e.at) || !textOK(e.kind,e.caption) || e.caption!==e.caption.trim() ||
          typeof e.removed!=="boolean" || !accept(e.deleteRef) ||
          (e.removed ? e.editRef!==undefined : !accept(e.editRef))) return false;
      if (e.kind==="gallery") {
        if (e.removed || e.gameIndex!==undefined || !globalThis.W2Avatar?.valid(e.avatar)) return false;
      } else {
        if (e.avatar!==undefined) return false;
        if (e.gameIndex!==undefined) {
          const i = e.gameIndex, key = e.kind+"-"+i;
          if (e.removed || !Number.isInteger(i) || i<0 || i>=d.games.length ||
              seen.has(key) || d.games[i][e.kind+"Ref"]) return false;
          seen.add(key);
        }
      }
    }
    return true;
  }

  // Only offer manual recovery in this view. A new read can change both
  // the audience and the game order, so it must never inherit the text.
  function conflict({mount,kind,caption,node,block,label}) {
    const card = node("section","league-design-card post-card post-conflict",
      block("post-head",node("h3","subhead",t("Änderung nicht gespeichert."))),
      node("p","",t("Lade die Beiträge neu und prüfe vor dem Bestätigen, wer den Beitrag sehen kann.")));
    card.dataset.kind = kind;
    if (caption) {
      const draft = node("textarea","post-draft");
      draft.readOnly = true;
      draft.autocomplete = "off";
      draft.spellcheck = false;
      draft.rows = kind==="report" ? 4 : 2;
      draft.value = caption;
      card.append(label(t("Entwurf zum Kopieren"),draft),
        node("p","meta",t("Kopiere deinen Text bei Bedarf jetzt. Beim Neuladen oder Verlassen dieser Ansicht wird er verworfen.")));
    }
    mount.replaceChildren(card);
  }

  const subscriptions = new WeakMap();
  function build({data,mount,button,node,block,actions,label,timestamp,note,live,commit,page,directKind,returnToGame}) {
    if (!valid(data)) return;
    mount.dataset.leaguePosts = "";
    mount.classList.add("post-office");
    const mode = data.mode==="roper" ? "Roper" : "BnG";
    const heading = node("h3","subhead",t("Beiträge verwalten"));
    const audience = kind => data.visible.includes(kind) ?
      node("span","badge post-scope",t("Öffentlich")) : node("span","badge post-scope-private",t("Privat"));
    const displayed = block("post-columns");
    let locked = false;
    const active = element => !locked && live() && mount.contains(element);
    const gameTitle = g => data.name+" "+g.score+" "+g.name;
    const match = g => block("post-target",node("strong","",gameTitle(g)),
      node("span","meta",mode," · ",timestamp(g.at)," · ",t(g.rated?"Gewertet":"Ohne Wertung")));
    function entryBody(entry) {
      const details = block("");
      const row = block("post-entry");
      if (entry.kind==="gallery") {
        const img = node("img");
        img.alt = t("Gespeichertes Outfit");
        img.width = img.height = 96;
        img.src = "data:image/svg+xml;base64," + btoa(globalThis.W2Avatar.render(entry.avatar));
        row.append(img);
      } else if (entry.gameIndex!==undefined) {
        const g = data.games[entry.gameIndex];
        details.append(node("strong","",gameTitle(g)),node("span","meta",mode," · ",timestamp(g.at)));
      } else details.append(node("strong","",t(entry.removed?"Ergebnis aufgehoben":"Partie außerhalb dieser Verlaufsseite")));
      if (entry.caption) details.append(node("p","post-caption",entry.caption));
      details.append(timestamp(entry.at,"meta"));
      row.append(details);
      return row;
    }
    const intro = block("post-identity",heading,node("strong","",data.name," · ",t("Deine Beiträge aus beiden Ligen")));
    const nav = block("post-games",node("strong","",t("Begegnungen für neue Beiträge")," · ",mode),
      node("span","meta",t("Seite")," ",String(data.page+1)));
    const controls = actions();
    function jump(n,title) {
      const link = button(title,()=>{
        if (!active(link)) return;
        page(n);
      });
      controls.append(link);
    }
    if (data.page>0) jump(data.page-1,t("Neuere Partien"));
    if (data.more && data.page<1000000) jump(data.page+1,t("Frühere Partien"));
    if (controls.childElementCount) nav.append(controls);
    nav.classList.add("league-threshold");
    const info = node("p","meta",t("Öffentliche Beiträge sehen alle Profilbesucher. Die Sichtbarkeit änderst du über „Profil bearbeiten“."));
    function overview() { mount.replaceChildren(intro,nav,displayed,info); }

    function editor(source,action,kind,entry,options) {
      if (!active(source)) return;
      const meta = sections[kind];
      const remove = action==="delete";
      const addGame = !entry && kind!=="gallery";
      const title = node("h4","subhead",meta[action]);
      const card = node("section","league-design-card post-card post-editor",
        block("post-head",title,entry?.removed ? node("span","badge post-scope-private",t("Privat")) : audience(kind)),node("strong","",data.name," · ",meta.title));
      card.dataset.kind = kind;
      let picker;
      if (returnToGame) {
        card.append(match(data.games[data.targetIndex]));
      } else if (entry) {
        card.append(block("post-target",entryBody(entry)));
      } else if (addGame) {
        picker = node("select");
        picker.setAttribute("aria-label",t("Bestätigte Partie"));
        const preview = block("");
        for (const [i,g] of options.entries()) {
          picker.add(new Option(gameTitle(g)+" · "+timestamp(g.at).textContent+" · "+
            t(g.rated?"Gewertet":"Ohne Wertung"),String(i)));
        }
        const update = () => {
          const g = options[picker.selectedIndex];
          preview.replaceChildren(...(g ? [match(g)] : []));
        };
        update();
        picker.addEventListener("change",update);
        card.append(label(t("Bestätigte Partie"),picker),preview);
      } else card.append(node("p","",t("Dein aktuelles Portal-Outfit wird beim Speichern als Bild abgelegt. Spätere Wechsel ändern dieses Bild nicht.")));
      // An approval covers the exact text and the selected match. The ref
      // stays in the closure, never in markup or in a browser form.
      const reference = () => entry ? entry[action+"Ref"] : returnToGame ? data.games[data.targetIndex][kind+"Ref"] :
        addGame ? options[picker.selectedIndex]?.[kind+"Ref"] : data.galleryRef;
      const input = node("textarea");
      input.setAttribute("aria-label",t("Beitragstext"));
      input.rows = kind==="report" ? 5 : 2;
      input.autocomplete = "off";
      input.spellcheck = false;
      if (entry && !remove) input.value = entry.caption;
      const counter = node("span","meta");
      const problem = note(t("Prüfe Text und Zeichenlänge."));
      if (!remove) {
        const field = label(meta.prompt,input);
        field.firstChild.append(counter);
        card.append(field,problem);
      }
      const confirm = node("input");
      confirm.type = "checkbox";
      confirm.setAttribute("aria-label",t(remove?"Löschen bestätigen":"Beitrag bestätigen"));
      const message = remove ? t("Ich möchte diesen Beitrag unwiderruflich löschen.") : data.visible.includes(kind) ?
        t("Dieser Beitrag ist auf meinem Profil öffentlich.") :
        t("Dieser Beitrag bleibt privat, bis ich den Bereich in meinem Profil einblende.");
      card.append(node("label","league-guest-consent",confirm,node("span","",message)));
      if (data.guarded) {
        card.append(node("p","meta post-guard",t("Das Portal prüft die Sichtbarkeit vor der Änderung erneut.")));
      } else {
        card.append(node("p","post-warning",t("Diese Portalversion prüft die Sichtbarkeit beim Speichern nicht.")," ",
          t("Ändere die Sichtbarkeit während des Speicherns nicht in einem anderen Fenster.")));
      }
      let approved;
      const ready = () => ref(reference()) && (remove ||
        (textOK(kind,input.value) && (!entry || entry.caption!==input.value.trim())));
      const cancel = button(t("Abbrechen"),()=>{
        if (!active(cancel)) return;
        if (returnToGame) return returnToGame();
        overview();
        source.focus();
      });
      const submit = button(t(remove?"Endgültig löschen":"Beitrag speichern"),()=>{
        if (!active(submit) || !confirm.checked || !approved || !ready() ||
            approved.value!==input.value || approved.ref!==reference()) return;
        locked = submit.disabled = true;
        confirm.checked = false;
        commit("league-"+action+"-"+kind,approved.ref,remove?"":approved.value.trim());
      },remove?"danger":"");
      card.append(actions(cancel,submit));
      function reset() {
        approved = undefined;
        confirm.checked = false;
        submit.disabled = true;
        confirm.disabled = !ready();
        counter.textContent = (input.value.length>meta.limit*2 ? meta.limit+"+" : [...input.value].length)+" / "+meta.limit;
        const invalid = !remove && !!input.value && !textOK(kind,input.value);
        problem.hidden = !invalid;
        input.setAttribute("aria-invalid",String(invalid));
      }
      reset();
      input.addEventListener("input",reset);
      picker?.addEventListener("change",reset);
      confirm.addEventListener("change",()=>{
        if (!active(confirm) || !confirm.checked || !ready()) return reset();
        approved = {value:input.value,ref:reference()};
        submit.disabled = false;
      });
      card.addEventListener("keydown",event=>{
        if (event.key==="Escape" && !event.isComposing && !event.defaultPrevented) {
          event.preventDefault();
          cancel.click();
        }
      });
      mount.replaceChildren(card);
      (remove ? confirm : picker || input).focus();
    }

    // The controller located one exact game, possibly outside the source
    // profile's league or page. Never construct the general picker here.
    if (returnToGame) {
      const i = data.targetIndex;
      if (!["report","favorite"].includes(directKind) || !Number.isInteger(i) || !data.games[i]) return;
      const entries = data.entries.filter(e=>e.kind===directKind);
      const entry = entries.find(e=>e.gameIndex===i);
      const full = entries.length===sections[directKind].cap;
      if (!entry && (full || !data.games[i][directKind+"Ref"])) {
        mount.replaceChildren(note(t(full ?
          "Der Bereich ist voll. Lösche zuerst einen älteren Beitrag." : "Deine Beiträge haben sich geändert. Lade sie erneut.")));
        return;
      }
      mount.addEventListener("dismiss",()=>{
        if (!locked || mount.querySelector(".post-conflict"))
          mount.replaceChildren(note(t("Deine Beiträge haben sich geändert. Lade sie erneut.")));
      });
      editor(mount,entry?"edit":"add",directKind,entry);
      return;
    }
    for (const kind of keys) {
      const meta = sections[kind], entries = data.entries.filter(e=>e.kind===kind);
      const choices = data.games.filter(g=>g[kind+"Ref"]);
      const group = node("section","league-design-card post-card",block("post-head",
        node("h4","subhead",meta.title),audience(kind)),
        block("post-identity",node("span","meta",entries.length+" / "+meta.cap)));
      group.dataset.kind = kind;
      if (entries.length===meta.cap) group.append(node("p","meta",t("Der Bereich ist voll. Lösche zuerst einen älteren Beitrag.")));
      else if (kind==="gallery" ? data.galleryRef : choices.length) {
        const add = button(meta.add,()=>editor(add,"add",kind,null,choices),"");
        group.append(add);
      } else if (kind!=="gallery") group.append(node("p","meta",t(data.games.length ?
        "Keine weitere Partie auf dieser Seite." : "Noch keine Begegnungen in diesem Modus.")));
      if (!entries.length) group.append(node("p","meta",meta.empty));
      else {
        const list = block("post-list");
        const more = button(t("Mehr Beiträge"),()=> {
          if (!active(more)) return;
          appendEntries();
        });
        let offset=0;
        function appendEntries() {
          const start = offset;
          for (const item of entries.slice(offset,offset+8)) {
            const controls = actions();
            function allow(action) {
              const link = button(t(action==="edit" ? "Bearbeiten" : "Löschen"),()=>editor(link,action,kind,item));
              link.setAttribute("aria-label",meta[action]);
              controls.append(link);
            }
            if (item.editRef) allow("edit");
            allow("delete");
            const article = node("article","post-item",entryBody(item),controls);
            article.tabIndex = -1;
            list.append(article);
            offset++;
          }
          more.hidden = offset===entries.length;
          if (start) list.children[start].focus();
        }
        appendEntries();
        group.append(list,more);
      }
      displayed.append(group);
    }
    // An old listener must not rebuild an obsolete view after a new response.
    const previous = subscriptions.get(mount);
    if (previous) mount.removeEventListener("dismiss",previous);
    const dismiss = () => {
      if (mount.querySelector(".post-conflict")) mount.replaceChildren(note(t("Deine Beiträge haben sich geändert. Lade sie erneut.")));
      if (!locked && mount.querySelector(".post-editor")) overview();
    };
    subscriptions.set(mount,dismiss);
    mount.addEventListener("dismiss",dismiss);
    overview();
  }
  window.BngLeaguePosts = Object.freeze({valid,build,conflict});
})();
